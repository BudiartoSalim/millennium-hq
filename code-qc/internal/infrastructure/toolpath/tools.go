// Package toolpath finds the programs the engine runs. Trusted tools, the
// programs that read or check code (git, go, gofmt, node, the analyzer
// helper's Python, bash, shellcheck), are found and started through Tools,
// which uses none that an agent could have written: a virtualenv of the
// repository, npm run and npx all put the repository's own folders first on
// PATH, and hooks run outside the agent's sandbox. Project tools, which run
// the project's own code by purpose (the test suites, mypy, npm), are found
// on PATH as the user set it and get the engine's environment unchanged.
package toolpath

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/starter"
)

// Walker follows paths as the OS opens them. gitrepo.Resolver implements
// it; it is a parameter because gitrepo finds git through this package.
// Tools calls Trail from several goroutines at once (see environ).
type Walker interface {
	// Trail follows abs, an absolute path that need not be clean, one name
	// at a time and through every link, and calls enter with each directory
	// it goes through, the volume's root and those on the way of a link's
	// target included, and with what os.SameFile tells it by. It ends with
	// enter's first error. The part of abs
	// that does not exist is not followed; a part or a link that cannot be
	// is an error.
	Trail(abs string, enter func(dir string, info fs.FileInfo) error) error
}

// Tools finds and starts the trusted tools of one run of the engine. It
// uses no program an agent-writable folder (see Refuse) holds or leads to,
// and starts each by its absolute path with a PATH of the folders that are
// left, so what a tool starts through PATH is found there as well. It is
// not safe for concurrent use.
type Tools struct {
	walker  Walker
	folders []agentFolder
	// found is where each tool is, and kept the PATH entries left for them,
	// nil before they are first needed. They hold until Refuse adds a
	// folder: the guard calls git several times before each write, and
	// looking at a folder of a Windows drive from WSL takes milliseconds.
	found map[string]string
	kept  []string
}

// New returns the trusted tools on PATH, with the folders agents can write.
func New(walker Walker, agentFolders ...string) *Tools {
	t := &Tools{walker: walker, found: map[string]string{}}
	t.Refuse(agentFolders...)
	return t
}

// Find is the absolute path of the trusted tool name: the first on PATH
// that Check accepts. The error of a tool only an ignored copy of which
// exists is an *IgnoredError, which says where that is; any other wraps
// exec.ErrNotFound.
func (t *Tools) Find(name string) (string, error) {
	if path, ok := t.found[name]; ok {
		return path, nil
	}
	var ignored error
	for _, entry := range pathEntries() {
		path, err := exec.LookPath(inFolder(entry, name))
		if err != nil {
			continue
		}
		reason := t.checkEntry(entry, path)
		if reason == nil {
			t.found[name] = path
			return path, nil
		}
		if ignored == nil {
			ignored = &IgnoredError{Name: name, Path: path, Reason: reason}
		}
	}
	if ignored != nil {
		return "", ignored
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

// Program is the command that runs the trusted tool name with args in
// dir, "" for the engine's own directory, through the starter (see
// starter.Command): until its Limit or its context's deadline. Its
// environment is the engine's with a PATH of the folders Check accepts
// (see environ), and PWD naming dir, as exec sets it when the environment
// is left to it; a caller may add to cmd.Env, where the last value of a
// variable wins.
func (t *Tools) Program(ctx context.Context, dir, name string, args ...string) (*starter.Cmd, error) {
	path, err := t.Find(name)
	if err != nil {
		return nil, err
	}
	cmd := starter.Command(ctx, path, args...)
	cmd.Dir, cmd.Env = dir, t.environIn(dir)
	return cmd, nil
}

// Command is Program as a plain *exec.Cmd, which runs with no deadline
// but its context's and whose outcome no runner decides. It is gitrepo's
// gitCall's alone, until F9 moves gitCall to Program; nothing else may
// call it.
func (t *Tools) Command(ctx context.Context, dir, name string, args ...string) (*exec.Cmd, error) {
	path, err := t.Find(name)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir, cmd.Env = dir, t.environIn(dir)
	return cmd, nil
}

// environIn is environ for a tool run in dir: with PWD naming dir, as
// exec sets it when the environment is left to it.
func (t *Tools) environIn(dir string) []string {
	env := t.environ()
	if dir != "" && runtime.GOOS != "windows" {
		env = append(env, "PWD="+dir)
	}
	return env
}

// pythonNames are the names Python 3 is found under, in preference order:
// python3 on Linux and macOS, python or the py launcher on native Windows.
var pythonNames = []string{"python3", "python", "py"}

// Python is the command of the trusted Python 3: the name to give Command,
// and the arguments that come before any others.
func (t *Tools) Python() ([]string, error) {
	name, err := t.findAny(pythonNames)
	if err != nil {
		return nil, err
	}
	return pythonCommand(name, name), nil
}

// pythonCommand runs path, which is the Python found under name, as Python 3.
func pythonCommand(name, path string) []string {
	if name == "py" {
		return []string{path, "-3"}
	}
	return []string{path}
}

// findAny is the first of names that can be found. Its error is that of an
// ignored copy, if there is one, since that says what to do.
func (t *Tools) findAny(names []string) (string, error) {
	var ignored *IgnoredError
	for _, name := range names {
		_, err := t.Find(name)
		if err == nil {
			return name, nil
		}
		if ignored == nil {
			_ = errors.As(err, &ignored) // left nil by any other error
		}
	}
	if ignored != nil {
		return "", ignored
	}
	return "", fmt.Errorf("%s: %w", domain.ToolRequirement{Names: names}.Describe(), exec.ErrNotFound)
}

// Locate returns an error when no name of tool can be found: for a trusted
// tool as Find finds it, for a project tool on the user's PATH.
func (t *Tools) Locate(tool domain.ToolRequirement) error {
	if tool.Kind == domain.ProjectTool {
		_, _, err := findOnUserPath(tool.Names)
		return err
	}
	_, err := t.findAny(tool.Names)
	return err
}

// ProjectPython is the command that runs the project's own code with
// Python 3, found on the user's PATH, an active virtualenv's included, or
// nil when there is none.
func ProjectPython() []string {
	name, path, err := findOnUserPath(pythonNames)
	if err != nil {
		return nil
	}
	return pythonCommand(name, path)
}

// findOnUserPath is the first of names exec.LookPath finds, which refuses a
// result relative to the current directory, and its path; its error is that
// of the last name.
func findOnUserPath(names []string) (name, path string, err error) {
	for _, name = range names {
		if path, err = exec.LookPath(name); err == nil {
			return name, path, nil
		}
	}
	return "", "", err
}

// environ is the engine's environment for a trusted tool: PATH holds only
// the folders Check accepts, and on Windows
// NoDefaultCurrentDirectoryInExePath keeps a tool from looking in its
// current directory before PATH. The folder of a tool Find found is always
// left, so PATH is never empty, which would name the current directory.
func (t *Tools) environ() []string {
	if t.kept == nil {
		t.kept = t.trustedEntries(pathEntries())
	}
	return trustedEnviron(os.Environ(), t.kept, runtime.GOOS)
}

// trustedEntries are the entries Check accepts, in their order. They are
// checked several at a time (see EachInParallel): WSL appends the Windows
// PATH, often a dozen folders or more on a Windows drive, where following
// each name takes milliseconds.
func (t *Tools) trustedEntries(entries []string) []string {
	refused := make([]error, len(entries))
	EachInParallel(len(entries), func(i int) { refused[i] = t.checkEntry(entries[i], entries[i]) })
	var kept []string
	for i, entry := range entries {
		if refused[i] == nil {
			kept = append(kept, entry)
		}
	}
	return kept
}

// trustedEnviron is environ with the PATH entries kept, as goos reads
// them: Windows reads an entry that holds the separator in quotes.
func trustedEnviron(environ, kept []string, goos string) []string {
	env := WithoutVariables(environ, goos, func(name string) bool { return name == "PATH" })
	if goos != "windows" {
		return append(env, "PATH="+strings.Join(kept, ":"))
	}
	quoted := make([]string, len(kept))
	for i, entry := range kept {
		quoted[i] = entry
		if strings.Contains(entry, ";") {
			quoted[i] = `"` + entry + `"`
		}
	}
	return append(env, "PATH="+strings.Join(quoted, ";"), "NoDefaultCurrentDirectoryInExePath=1")
}

// WithoutVariables is environ, entries `NAME=value` as os.Environ gives
// them, without those whose name drop reports. drop is given each name as
// goos reads it: on Windows, which reads names without regard to case,
// upper-cased, so drop names variables in upper case (`PATH`, not `Path`);
// elsewhere as it is. environ is not changed.
func WithoutVariables(environ []string, goos string, drop func(name string) bool) []string {
	return slices.DeleteFunc(slices.Clone(environ), func(kv string) bool { return drop(variableName(kv, goos)) })
}

// variableName is the name of the variable kv sets, as goos reads it (see
// WithoutVariables). On Windows a name may start with `=`, as those of the
// current directory of each drive do (`=C:=C:\x`).
func variableName(kv, goos string) string {
	if goos != "windows" {
		name, _, _ := strings.Cut(kv, "=")
		return name
	}
	first := min(len(kv), 1)
	name, _, _ := strings.Cut(kv[first:], "=")
	return strings.ToUpper(kv[:first] + name)
}

// pathEntries are the entries of PATH as the user set it.
func pathEntries() []string { return filepath.SplitList(os.Getenv("PATH")) }

// inFolder is the path of name in the folder a PATH entry names, "" for
// the current directory. It is not cleaned, so a `..` after a link leads
// where the OS takes it.
func inFolder(entry, name string) string {
	if entry == "" {
		entry = "."
	}
	return entry + string(filepath.Separator) + name
}

// Package buildtools runs each language's own formatter, compiler and type
// checker, and turns their output into issues on repository-relative files.
// go, gofmt and node are trusted tools, never one from the repository (see
// toolpath), and tsc is the engine's own copy of the project's TypeScript,
// a listed release (see tsrelease); mypy and npm run the project's own code
// and are the user's. A tool that fails without output it can read is an
// error, never a pass.
package buildtools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/goenv"
	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/toolpath"
	"millennium-code-qc/internal/infrastructure/tsrelease"
)

var (
	// goIssue is "file.go:12:3: message" or "file.go:12: message"; go vet
	// prefixes compile errors with "vet: ".
	goIssue = regexp.MustCompile(`^(?:vet:\s*)?(\S+\.go):(\d+)(?::\d+)?:\s*(.*)$`)
	// tscIssue is "src/a.ts(3,5): error TS2322: message".
	tscIssue = regexp.MustCompile(`^(.+?)\((\d+),\d+\): error (TS\d+): (.*)$`)
	// mypyIssue is "pkg/a.py:7: error: message  [code]".
	mypyIssue = regexp.MustCompile(`^(.+?\.pyi?):(\d+):(?:\d+:)?\s*error:\s*(.*?)(?:\s+\[([a-z-]+)\])?$`)
)

// Tools runs the build tools of the repository at root.
type Tools struct {
	root      string
	trusted   *toolpath.Tools
	compilers *tsrelease.Compilers
	// toolchains gives the Go toolchain go vet runs from in each module.
	toolchains goenv.Pinner
}

// New returns the tools for the repository at root; trusted finds the
// trusted ones, compilers the TypeScript compilers, and toolchains the Go
// toolchain go vet runs from in each module (see goenv.Toolchains).
func New(root string, trusted *toolpath.Tools, compilers *tsrelease.Compilers, toolchains goenv.Pinner) *Tools {
	return &Tools{root: root, trusted: trusted, compilers: compilers, toolchains: toolchains}
}

type output struct {
	stdout, stderr string
	exitCode       int
}

// runTrusted runs the trusted tool name from dir, with the PATH of one (see
// toolpath.Tools.Program) and every other variable, the Go ones included,
// as the user set it. Options the engine needs go on the command line.
func (t *Tools) runTrusted(ctx context.Context, dir, name string, args ...string) (output, error) {
	cmd, err := t.trusted.Program(ctx, t.abs(dir), name, args...)
	if err != nil {
		return output{}, err
	}
	return t.run(cmd)
}

// runPinned runs toolchain's go with args in dir, as a trusted tool, with
// GOTOOLCHAIN=local and its GOROOT (see goenv.TrustedCommand).
func (t *Tools) runPinned(ctx context.Context, dir string, toolchain domain.GoToolchain, args ...string) (output, error) {
	cmd, err := goenv.TrustedCommand(ctx, t.trusted, t.abs(dir), toolchain, args...)
	if err != nil {
		return output{}, err
	}
	return t.run(cmd)
}

// runProject runs a project tool from dir, found on the user's PATH, with
// the engine's environment, unchanged (a nil cmd.Env is the process's own):
// the engine never sets, overrides or appends a variable. skip is the
// tool's rule for the folders below dir (see loadingItsFolder).
func (t *Tools) runProject(ctx context.Context, dir string, skip starter.TreeSkip, name string, args ...string) (output, error) {
	cmd := starter.Command(ctx, name, args...)
	cmd.Dir = t.abs(dir)
	return t.run(loadingItsFolder(cmd, skip))
}

// loadingItsFolder is cmd, a tool that loads the folder it runs in whole,
// with the folders below it (tsc -p ., mypy following imports, npm reading
// the packages), with that tree among its Inputs, and skip, the tool's
// own rule for the folders below it: a timeout's message names a special
// file found there, such as a named pipe left as a source file in a
// folder the tool loads, `_internal` included for tsc and mypy (SR-22g,
// CR-3). The tree is looked at only on a timeout. The go command gets its
// module's tree, and its rule, from goenv.
func loadingItsFolder(cmd *starter.Cmd, skip starter.TreeSkip) *starter.Cmd {
	cmd.Inputs.Trees = []string{cmd.Dir}
	cmd.Inputs.Skip = skip
	return cmd
}

// run runs cmd, a program of the repository's: the exit status of a
// program that exited by itself is part of the output, not an error. One
// that reached its deadline, was stopped or was ended by a signal gave no
// answer, and its error is the starter's (see starter.Cmd.Wait), whatever
// its status: mypy's status 1, findings, is never read from a killed one.
func (t *Tools) run(cmd *starter.Cmd) (output, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.Inputs.Root = t.root
	err := cmd.Run()
	out := output{stdout: stdout.String(), stderr: stderr.String()}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		out.exitCode = exitErr.ExitCode()
		return out, nil
	}
	return out, err
}

// Gofmt lists the files gofmt would change.
func (t *Tools) Gofmt(ctx context.Context, files []string) ([]string, error) {
	args := []string{"-l"}
	for _, f := range files {
		args = append(args, t.abs(f))
	}
	out, err := t.runTrusted(ctx, "", "gofmt", args...)
	if err != nil || out.exitCode != 0 {
		return nil, toolFailure("gofmt", out, err)
	}
	var unformatted []string
	for _, line := range lines(out.stdout) {
		unformatted = append(unformatted, t.rel(line))
	}
	return unformatted, nil
}

// goVetArgs run go vet on every package. A flag on the command line takes
// precedence over GOFLAGS, so these hold whatever GOFLAGS says, while the
// user's other GOFLAGS (build tags, for one) still apply: -mod=readonly
// keeps go vet from changing go.mod, and the others keep it printing its
// issues as lines the engine reads. With -json it prints them as JSON and
// exits 0, with -n it prints the commands it would run and runs none, and
// with -fix (Go 1.26) it applies their fixes and prints nothing.
var goVetArgs = []string{"vet", "-mod=readonly", "-json=false", "-n=false", "-fix=false", "./..."}

// fixUndefined starts what a go vet older than Go 1.26, which has no -fix,
// prints for -fix=false, before it reads any package. Such a go vet cannot
// take -fix from GOFLAGS either, since GOFLAGS sets only the flags the
// command defines, so it runs again without -fix=false.
const fixUndefined = "flag provided but not defined: -fix\n"

// GoVet runs go vet on the module in dir, with the go command of the
// toolchain pinned there for run (see goenv.Toolchains), as a trusted
// tool. Compile errors come back the same way and are issues too.
func (t *Tools) GoVet(ctx context.Context, dir string, run domain.GoRun) ([]domain.LintIssue, error) {
	if t.toolchains == nil {
		return nil, errors.New("go vet could not run: no Go toolchain was pinned for it (an engine bug)")
	}
	toolchain, err := t.toolchains.Pin(ctx, t.abs(dir), run)
	if err != nil {
		return nil, err
	}
	out, err := t.runPinned(ctx, dir, toolchain, goVetArgs...)
	if err == nil && out.exitCode != 0 && strings.HasPrefix(out.stderr, fixUndefined) {
		out, err = t.runPinned(ctx, dir, toolchain, slices.DeleteFunc(slices.Clone(goVetArgs), func(arg string) bool { return arg == "-fix=false" })...)
	}
	if err != nil {
		return nil, toolFailure("go vet", out, err)
	}
	issues := t.parse(dir, out.stderr+out.stdout, goIssue, func(m []string) domain.LintIssue {
		return domain.LintIssue{File: m[1], Line: atoi(m[2]), Code: "vet", Message: m[3]}
	})
	if out.exitCode != 0 && len(issues) == 0 {
		return nil, toolFailure("go vet", out, nil)
	}
	return issues, nil
}

// TypeCheck runs tsc --noEmit on the project in dir. tsc writes no file at
// a place tsconfig.json names, reads no build-info file of the repository
// and nothing an earlier run left: its build-info file is the engine's, new
// for this run in the private place of the copy and removed after it (see
// tsrelease.Compiler.BuildInfoFile), and --generateTrace is off. An error
// in a declaration of the standard library is reported under the project's
// node_modules/typescript.
func (t *Tools) TypeCheck(ctx context.Context, dir string) ([]domain.LintIssue, error) {
	compiler, err := t.tsc(dir)
	if err != nil {
		return nil, err
	}
	buildInfo, remove, err := compiler.BuildInfoFile()
	if err != nil {
		return nil, fmt.Errorf("tsc could not run: %w", err)
	}
	issues, err := t.typeCheck(ctx, compiler, dir, buildInfo)
	if err = errors.Join(err, remove()); err != nil {
		return nil, err
	}
	return issues, nil
}

// typeCheck runs tsc --noEmit on the project in dir with the build-info
// file buildInfo, and reads its issues.
func (t *Tools) typeCheck(ctx context.Context, compiler *tsrelease.Compiler, dir, buildInfo string) ([]domain.LintIssue, error) {
	args := []string{"--noEmit", "--pretty", "false", "-p", ".", "--incremental", "--tsBuildInfoFile", buildInfo}
	if compiler.KnowsTrace() {
		args = append(args, "--generateTrace", "null")
	}
	out, err := t.runTsc(ctx, compiler, dir, args...)
	if err != nil {
		return nil, toolFailure("tsc", out, err)
	}
	issues := t.parse(dir, out.stdout, tscIssue, func(m []string) domain.LintIssue {
		file := m[1]
		if original, ok := compiler.Original(t.abs(dir), file); ok {
			file = original
		}
		return domain.LintIssue{File: file, Line: atoi(m[2]), Code: m[3], Message: m[4]}
	})
	if out.exitCode != 0 && len(issues) == 0 {
		return nil, toolFailure("tsc", out, nil)
	}
	return issues, nil
}

// TSConfig prints the effective configuration with tsc --showConfig.
func (t *Tools) TSConfig(ctx context.Context, dir string) ([]byte, error) {
	compiler, err := t.tsc(dir)
	if err != nil {
		return nil, err
	}
	out, err := t.runTsc(ctx, compiler, dir, "--showConfig", "-p", ".")
	if err != nil || out.exitCode != 0 {
		return nil, toolFailure("tsc --showConfig", out, err)
	}
	return []byte(out.stdout), nil
}

// runTsc runs the compiler's tsc with args in dir.
func (t *Tools) runTsc(ctx context.Context, compiler *tsrelease.Compiler, dir string, args ...string) (output, error) {
	cmd, err := compiler.Command(ctx, t.abs(dir), args...)
	if err != nil {
		return output{}, err
	}
	return t.run(loadingItsFolder(cmd, starter.SkipTypeScript))
}

// Mypy type-checks files from dir.
func (t *Tools) Mypy(ctx context.Context, dir string, files []string) ([]domain.LintIssue, error) {
	args := []string{"--no-color-output", "--no-error-summary", "--show-error-codes"}
	for _, f := range files {
		args = append(args, filepath.FromSlash(domain.Relative(f, dir)))
	}
	out, err := t.runProject(ctx, dir, starter.SkipMypy, "mypy", args...)
	if err != nil || out.exitCode > 1 {
		return nil, toolFailure("mypy", out, err)
	}
	issues := t.parse(dir, out.stdout, mypyIssue, func(m []string) domain.LintIssue {
		return domain.LintIssue{File: m[1], Line: atoi(m[2]), Code: m[4], Message: m[3]}
	})
	if out.exitCode == 1 && len(issues) == 0 {
		return nil, toolFailure("mypy", out, nil)
	}
	return issues, nil
}

// tsc is the project's TypeScript compiler: the one in the project's own
// node_modules or, for a workspace that hoists it, in a parent's, never
// outside the repository, when it is a listed release (see tsrelease).
func (t *Tools) tsc(dir string) (*tsrelease.Compiler, error) {
	if _, err := t.trusted.Find("node"); err != nil {
		return nil, fmt.Errorf("TypeScript cannot be type-checked: %w", err)
	}
	compiler, err := t.compilers.Find(t.abs(dir))
	if err != nil {
		return nil, fmt.Errorf("TypeScript cannot be type-checked in %s: %w", displayDir(dir), err)
	}
	return compiler, nil
}

func (t *Tools) parse(dir, text string, pattern *regexp.Regexp, build func([]string) domain.LintIssue) []domain.LintIssue {
	var issues []domain.LintIssue
	for _, line := range lines(text) {
		if m := pattern.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			issue := build(m)
			issue.File = t.fromDir(dir, issue.File)
			issues = append(issues, issue)
		}
	}
	return issues
}

// fromDir turns a path a tool printed, relative to dir or absolute, into a
// repository-relative one.
func (t *Tools) fromDir(dir, p string) string {
	if filepath.IsAbs(p) {
		return t.rel(p)
	}
	return path.Join(dir, filepath.ToSlash(p))
}

func (t *Tools) rel(abs string) string {
	rel, err := filepath.Rel(t.root, abs)
	if err != nil {
		return filepath.ToSlash(abs)
	}
	return filepath.ToSlash(rel)
}

func (t *Tools) abs(p string) string { return filepath.Join(t.root, filepath.FromSlash(p)) }

func displayDir(dir string) string {
	if dir == "" {
		return "the repository root"
	}
	return dir
}

func toolFailure(tool string, out output, err error) error {
	detail := strings.TrimSpace(out.stderr + "\n" + out.stdout)
	if len(detail) > 2000 {
		detail = detail[:2000] + "..."
	}
	if err != nil {
		return fmt.Errorf("%s could not run: %w %s", tool, err, detail)
	}
	return fmt.Errorf("%s failed (exit status %d): %s", tool, out.exitCode, detail)
}

func lines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// goEnvNames are the settings that decide how the go command fetches and
// verifies modules.
var goEnvNames = []string{"GOSUMDB", "GONOSUMDB", "GONOSUMCHECK", "GOINSECURE", "GOFLAGS"}

// GoEnv returns the settings that decide how the go command fetches and
// verifies modules, for the module in dir, read with goenv.Read: by the
// trusted go with GOTOOLCHAIN=local, so it starts and downloads no
// toolchain go.mod asks for, and a name missing from go env's output is an
// error, not an empty setting.
func (t *Tools) GoEnv(ctx context.Context, dir string) (map[string]string, error) {
	return goenv.Read(ctx, t.trusted, t.abs(dir), goEnvNames...)
}

// NpmAuditSignatures verifies the registry signatures and provenance of the
// installed packages of the project in dir. A project with nothing installed
// has nothing to verify yet; npm ci checks the lockfile's integrity hashes
// when it installs.
func (t *Tools) NpmAuditSignatures(ctx context.Context, dir string) error {
	if info, err := os.Stat(filepath.Join(t.abs(dir), "node_modules")); err != nil || !info.IsDir() {
		return nil
	}
	out, err := t.runProject(ctx, dir, starter.SkipUnloaded, "npm", "audit", "signatures")
	if err != nil || out.exitCode != 0 {
		return toolFailure("npm audit signatures", out, err)
	}
	return nil
}

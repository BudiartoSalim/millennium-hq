// Package goenv reads the go command's settings with `go env`, the one
// reader the engine has, probes whether a directory can be written, and
// picks and pins the Go toolchain of each folder go vet and go test run in
// (see Toolchains). The go command is a trusted tool (see toolpath): it
// runs with the PATH of one, and with every other variable, the Go ones
// included, as the user set it, so a `go env -w` setting in the GOENV file
// counts as well, but GOTOOLCHAIN: every go env runs with
// GOTOOLCHAIN=local, so go.mod's toolchain line starts no other go and
// downloads none. The one exception reads that file's GOFLAGS, which a set
// GOFLAGS variable hides: that go env runs with GOFLAGS unset.
// GoEnvFile reads the GOENV file's settings that choose programs beside
// their defaults, with a C compiler that cannot exist, so go env starts
// none.
// Its subpackage fakego lets the tests stand a test binary in for go.
package goenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/boundedio"
	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/toolpath"
)

// maxOutput bounds what `go env` may print: a few paths and settings.
const maxOutput = 64 << 10

// Environment is the go command's environment, as seen from the
// repository at root.
type Environment struct {
	tools *toolpath.Tools
	root  string
}

// New returns the environment of the go command of tools, run in root.
func New(root string, tools *toolpath.Tools) *Environment {
	return &Environment{tools: tools, root: root}
}

// GoSettings is GOCACHE, GOMODCACHE, GOPATH, GOVERSION, GOSUMDB and
// GOPROXY as `go env` reports them in the repository, and GOFLAGS in each
// place it is set. go env reports only the GOFLAGS the go command uses, the
// environment's when it is set, so the GOENV file's is then read by a
// second go env, run with GOFLAGS unset. With an error, the GOFLAGS read
// before it are still set: a GOFLAGS that made go env fail (-changed, -u
// or -w) is named, not only its error.
func (e *Environment) GoSettings(ctx context.Context) (domain.GoSettings, error) {
	flags := domain.GoFlags{Environment: os.Getenv("GOFLAGS")}
	if flags.Environment != "" {
		file, err := read(ctx, e.tools, e.root, goFlagsUnset, "GOFLAGS")
		if err != nil {
			return domain.GoSettings{Flags: flags}, fmt.Errorf("asked for the GOENV file's GOFLAGS, with the environment's unset: %w", err)
		}
		flags.File = file["GOFLAGS"]
	}
	env, err := Read(ctx, e.tools, e.root, "GOCACHE", "GOMODCACHE", "GOPATH", "GOFLAGS", "GOVERSION", "GOSUMDB", "GOPROXY")
	if err != nil {
		return domain.GoSettings{Flags: flags}, err
	}
	if flags.Environment == "" {
		flags.File = env["GOFLAGS"]
	}
	return domain.GoSettings{
		Caches:  domain.GoCaches{Build: env["GOCACHE"], Modules: env["GOMODCACHE"], Path: env["GOPATH"]},
		Flags:   flags,
		Trusted: domain.GoTrusted{Version: env["GOVERSION"], SumDB: env["GOSUMDB"], Proxy: env["GOPROXY"]},
	}, nil
}

// GoEnvFileToolchain is GOTOOLCHAIN as the go command reads it with the
// GOENV file: the file's value, or $GOROOT/go.env's where the file sets
// none. go env would switch to the toolchain the value names before it
// prints it, so it runs as the toolchain it is, trusted, the trusted go's
// GOVERSION, which the go command checks:
// GOTOOLCHAIN_INTERNAL_SWITCH_VERSION, which a go sets for the toolchain it
// switches to, tells it not to switch again. GOPROXY=off keeps a go that
// switched all the same from downloading anything.
func (e *Environment) GoEnvFileToolchain(ctx context.Context, trusted string) (string, error) {
	env, err := read(ctx, e.tools, e.root, []string{"GOTOOLCHAIN=", "GOTOOLCHAIN_INTERNAL_SWITCH_VERSION=" + trusted, "GOPROXY=off"}, "GOTOOLCHAIN")
	if err != nil {
		return "", err
	}
	return env["GOTOOLCHAIN"], nil
}

// GoModCacheOrigin is where GOMODCACHE was set, from the environment's
// values and the GOENV file's.
func (e *Environment) GoModCacheOrigin(ctx context.Context) (domain.GoModCacheOrigin, error) {
	settings, err := e.GoEnvFile(ctx, []string{"GOMODCACHE", "GOPATH"})
	if err != nil {
		return "", err
	}
	return domain.GoModCacheOriginOf(os.Getenv("GOMODCACHE"), os.Getenv("GOPATH"), settings[0], settings[1]), nil
}

// CheckOutsideAgentFolders is the trusted tools' check of path (see
// toolpath.Tools.Check).
func (e *Environment) CheckOutsideAgentFolders(path string) error { return e.tools.Check(path) }

// GoEnvFile is each of names as the GOENV file sets it and as its default
// (see port.GoEnvironment). Two go env calls read them, each with
// GOTOOLCHAIN=local and every name unset: one with GOENV=off, which gives
// the defaults, and one with the GOENV file, so a value that differs comes
// from the file. go env works out the cgo settings (domain.GoCgoSettings)
// by running the C compiler, so unless CC is among names, both calls name
// one that cannot exist (see noCompiler): go env then runs none, and still
// reports the settings. CC is asked for apart from the cgo settings.
func (e *Environment) GoEnvFile(ctx context.Context, names []string) ([]domain.GoEnvSetting, error) {
	env := namesUnset(names)
	if !slices.Contains(names, "CC") {
		cc, err := e.noCompiler()
		if err != nil {
			return nil, err
		}
		env = append(env, cc)
	}
	defaults, err := read(ctx, e.tools, e.root, append(env, "GOENV=off"), names...)
	if err != nil {
		return nil, fmt.Errorf("with GOENV=off, for the defaults: %w", err)
	}
	// The caller says what it asked for; go's own error says why the file
	// could not be read.
	file, refused, err := e.fileValues(ctx, names, env, defaults["GOROOT"])
	if err != nil {
		return nil, err
	}
	settings := make([]domain.GoEnvSetting, len(names))
	for i, name := range names {
		settings[i] = domain.GoEnvSetting{Name: name, File: file[name], Default: defaults[name]}
		if name == "GOROOT" {
			settings[i].Refused = refused
		}
	}
	return settings, nil
}

// fileValues reads names with the GOENV file and env. The go command does
// not run while the file names a GOROOT that does not exist, so when GOROOT
// is among names and go env fails, it reads them again with GOROOT set to
// its default, goroot: if that runs, the file's GOROOT kept go from
// running, and refused is go's error.
func (e *Environment) fileValues(ctx context.Context, names, env []string, goroot string) (values map[string]string, refused string, err error) {
	values, err = read(ctx, e.tools, e.root, env, names...)
	if err == nil || !slices.Contains(names, "GOROOT") {
		return values, "", err
	}
	values, retryErr := read(ctx, e.tools, e.root, append(env, "GOROOT="+goroot), names...)
	if retryErr != nil {
		return nil, "", err
	}
	return values, err.Error(), nil
}

// noCompiler is the CC setting that names a C compiler no file can ever
// be: a path below the trusted go command's own file. Only whoever can
// replace that go could change it, and that go is already trusted. It is
// double-quoted, as the go command splits CC into words at spaces
// (cmd/internal/quoted); a go path holding a double quote, which no
// Windows path can, cannot be quoted so, and is an error.
func (e *Environment) noCompiler() (string, error) {
	goPath, err := e.tools.Find("go")
	if err != nil {
		return "", fmt.Errorf("go env could not run: %w", err)
	}
	if strings.Contains(goPath, `"`) {
		return "", fmt.Errorf("the go command's path %q holds a double quote, so the engine cannot name a C compiler below it for go env to not find", goPath)
	}
	return `CC="` + filepath.Join(goPath, "cc") + `"`, nil
}

// namesUnset is what GoEnvFile adds to go's environment: GOTOOLCHAIN=local
// and each of names empty, which the go command reads as unset, falling
// back to the GOENV file. exec uses the last of duplicate names, so these
// win over the engine's.
func namesUnset(names []string) []string {
	env := []string{"GOTOOLCHAIN=local"}
	for _, name := range names {
		env = append(env, name+"=")
	}
	return slices.Clip(env)
}

// goFlagsUnset, added to go's environment, leaves GOFLAGS empty, which the
// go command reads as unset, falling back to the GOENV file. exec uses the
// last of duplicate names (on Windows, compared without case), so it wins
// over the engine's.
var goFlagsUnset = []string{"GOFLAGS="}

// Read runs `go env -json` of tools' go for names in dir, with the
// environment of a trusted tool: every Go variable as the user set it, but
// GOTOOLCHAIN=local, so it runs that go and no toolchain go.mod asks for.
// -json is always on the command line: GOFLAGS applies go env's own flags
// too, and -json makes the go command refuse -u and -w, which would change
// the GOENV file. go env prints every name it is asked for, unset ones as
// "", unless GOFLAGS holds -changed, which leaves out each one at its
// default: a name missing from its output is an error, not an empty
// setting. Output past maxOutput is an error, never a truncated parse.
func Read(ctx context.Context, tools *toolpath.Tools, dir string, names ...string) (map[string]string, error) {
	return read(ctx, tools, dir, nil, names...)
}

// read is Read with extra added to go env's environment, after
// GOTOOLCHAIN=local, so extra may set it otherwise.
func read(ctx context.Context, tools *toolpath.Tools, dir string, extra []string, names ...string) (map[string]string, error) {
	cmd, err := tools.Program(ctx, dir, "go", append([]string{"env", "-json"}, names...)...)
	if err != nil {
		return nil, fmt.Errorf("go env could not run: %w", err)
	}
	cmd.Env = append(append(cmd.Env, "GOTOOLCHAIN=local"), extra...)
	out, err := runEnv(cmd)
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	if err := json.Unmarshal(out, &env); err != nil {
		return nil, fmt.Errorf("read go env's output: %w", err)
	}
	for _, name := range names {
		if _, ok := env[name]; !ok {
			return nil, fmt.Errorf("go env left %s out of its output, as it does with -changed in GOFLAGS; remove -changed from GOFLAGS (go env -w GOFLAGS=... or the environment)", name)
		}
	}
	return env, nil
}

// runEnv runs the go env cmd and returns what it printed on stdout, at
// most maxOutput bytes: more is an error, never a truncated parse. An exit
// status other than 0 is an error holding what it printed on stderr; a run
// that did not end by itself (see starter.Cmd.Wait) is its own error, with
// nothing go env printed.
func runEnv(cmd *starter.Cmd) ([]byte, error) {
	stdout := boundedio.New(maxOutput, boundedio.Refuse)
	stderr := boundedio.New(maxOutput, boundedio.KeepHead)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.Inputs = starter.Inputs{Paths: []string{cmd.Dir}}
	err := cmd.Run()
	out, overflow := stdout.Bytes()
	if overflow != nil {
		// The engine refused the output, which can end go env by SIGPIPE.
		return nil, fmt.Errorf("go env %w", overflow)
	}
	if err != nil && !exitedByItself(err) {
		return nil, fmt.Errorf("go env could not run: %w", err)
	}
	if err != nil {
		return nil, fmt.Errorf("go env could not run: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// exitedByItself reports whether err is the exit status of a program that
// ended by itself, which the starter gives only for such a program: not
// one that reached its deadline, was stopped or was ended by a signal.
func exitedByItself(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr)
}

// ProbeWritable decides whether dir can be written by writing it: it
// creates a file with os.CreateTemp (O_EXCL, a random name, a fresh one
// while a name exists), in dir or, as the go command creates the
// directories it needs, in dir's nearest ancestor that exists, and removes
// it. Mode bits cannot decide it: a sandbox policy (macOS's Seatbelt) can
// deny a write that they allow, and a drvfs mount shows every file as
// writable.
func (e *Environment) ProbeWritable(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("it is not an absolute path")
	}
	existing, err := nearestExisting(filepath.Clean(dir))
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(existing, ".millennium-probe-*")
	if err != nil {
		return fmt.Errorf("cannot create a file in %s: %w", existing, err)
	}
	name := f.Name()
	closeErr := f.Close()
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("created %s to test it, but cannot remove it: %w", name, err)
	}
	if closeErr != nil {
		return fmt.Errorf("cannot write a file in %s: %w", existing, closeErr)
	}
	return nil
}

// nearestExisting is dir, or its nearest ancestor that exists, which must
// be a directory: the go command creates the rest.
func nearestExisting(dir string) (string, error) {
	for {
		info, err := os.Stat(dir)
		switch {
		case err == nil && info.IsDir():
			return dir, nil
		case err == nil:
			return "", fmt.Errorf("%s is not a directory", dir)
		case !errors.Is(err, fs.ErrNotExist):
			return "", fmt.Errorf("cannot inspect %s: %w", dir, err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no part of the path exists, %s included", dir)
		}
		dir = parent
	}
}

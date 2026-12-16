// Package goenv reads the go command's settings with `go env`, the one
// reader the engine has, and probes whether a directory can be written. The
// go command is a trusted tool (see toolpath): it runs with the PATH of one,
// since go.mod can name a toolchain go looks for there, and with every other
// variable, the Go ones included, as the user set it, so a `go env -w`
// setting in the GOENV file counts as well. The one exception reads that
// file's GOFLAGS, which a set GOFLAGS variable hides: that go env runs with
// GOFLAGS unset.
// Its subpackage fakego lets the tests stand a test binary in for go.
package goenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/boundedio"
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

// GoSettings is GOCACHE, GOMODCACHE and GOPATH as `go env` reports them in
// the repository, and GOFLAGS in each place it is set. go env reports only
// the GOFLAGS the go command uses, the environment's when it is set, so the
// GOENV file's is then read by a second go env, run with GOFLAGS unset.
// With an error, the GOFLAGS read before it are still set: a GOFLAGS that
// made go env fail (-changed, -u or -w) is named, not only its error.
func (e *Environment) GoSettings(ctx context.Context) (domain.GoSettings, error) {
	flags := domain.GoFlags{Environment: os.Getenv("GOFLAGS")}
	if flags.Environment != "" {
		file, err := read(ctx, e.tools, e.root, goFlagsUnset, "GOFLAGS")
		if err != nil {
			return domain.GoSettings{Flags: flags}, fmt.Errorf("asked for the GOENV file's GOFLAGS, with the environment's unset: %w", err)
		}
		flags.File = file["GOFLAGS"]
	}
	env, err := Read(ctx, e.tools, e.root, "GOCACHE", "GOMODCACHE", "GOPATH", "GOFLAGS")
	if err != nil {
		return domain.GoSettings{Flags: flags}, err
	}
	if flags.Environment == "" {
		flags.File = env["GOFLAGS"]
	}
	return domain.GoSettings{
		Caches: domain.GoCaches{Build: env["GOCACHE"], Modules: env["GOMODCACHE"], Path: env["GOPATH"]},
		Flags:  flags,
	}, nil
}

// goFlagsUnset, added to go's environment, leaves GOFLAGS empty, which the
// go command reads as unset, falling back to the GOENV file. exec uses the
// last of duplicate names (on Windows, compared without case), so it wins
// over the engine's.
var goFlagsUnset = []string{"GOFLAGS="}

// Read runs `go env -json` of tools' go for names in dir, with the
// environment of a trusted tool: every Go variable as the user set it.
// -json is always on the command line: GOFLAGS applies go env's own flags
// too, and -json makes the go command refuse -u and -w, which would change
// the GOENV file. go env prints every name it is asked for, unset ones as
// "", unless GOFLAGS holds -changed, which leaves out each one at its
// default: a name missing from its output is an error, not an empty
// setting. Output past maxOutput is an error, never a truncated parse.
func Read(ctx context.Context, tools *toolpath.Tools, dir string, names ...string) (map[string]string, error) {
	return read(ctx, tools, dir, nil, names...)
}

// read is Read with extra added to go env's environment.
func read(ctx context.Context, tools *toolpath.Tools, dir string, extra []string, names ...string) (map[string]string, error) {
	cmd, err := tools.Command(ctx, dir, "go", append([]string{"env", "-json"}, names...)...)
	if err != nil {
		return nil, fmt.Errorf("go env could not run: %w", err)
	}
	cmd.Env = append(cmd.Env, extra...)
	stdout := boundedio.New(maxOutput, boundedio.Refuse)
	stderr := boundedio.New(maxOutput, boundedio.KeepHead)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err = cmd.Run()
	out, overflow := stdout.Bytes()
	if overflow != nil {
		return nil, fmt.Errorf("go env %w", overflow)
	}
	if err != nil {
		return nil, fmt.Errorf("go env could not run: %w %s", err, strings.TrimSpace(stderr.String()))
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

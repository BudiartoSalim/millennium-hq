// Package goenv reads the go command's settings with `go env`, the one
// reader the engine has, and probes whether a directory can be written. It
// reads the engine's environment and never changes it: the go command runs
// with exactly the variables the user set, so a `go env -w` setting in the
// GOENV file counts as well.
package goenv

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/boundedio"
)

// maxOutput bounds what `go env` may print: a few paths and settings.
const maxOutput = 64 << 10

// Environment is the go command's environment, as seen from the
// repository at root.
type Environment struct {
	root string
}

// New returns the environment of the go command run in root.
func New(root string) *Environment { return &Environment{root: root} }

// GoCaches is GOCACHE, GOMODCACHE and GOPATH as `go env` reports them, with
// GOFLAGS as the environment holds it and as `go env` reports it, from one
// go env call in the repository. With an error, the environment's GOFLAGS
// is still set.
func (e *Environment) GoCaches(ctx context.Context) (domain.GoCaches, error) {
	environment := os.Getenv("GOFLAGS")
	env, err := Read(ctx, e.root, "GOCACHE", "GOMODCACHE", "GOPATH", "GOFLAGS")
	if err != nil {
		// The environment's GOFLAGS is known without go env: a GOFLAGS that
		// made go env fail (-changed, -u or -w) is named, not only its error.
		return domain.GoCaches{Flags: domain.GoFlags{Environment: environment}}, err
	}
	return domain.GoCaches{
		Build: env["GOCACHE"], Modules: env["GOMODCACHE"], Path: env["GOPATH"],
		Flags: domain.GoFlags{Environment: environment, GoEnv: env["GOFLAGS"]},
	}, nil
}

// Read runs `go env -json` for names in dir, with the engine's environment,
// unchanged: cmd.Env is left nil, which exec reads as the process's own.
// -json is always on the command line: GOFLAGS applies go env's own flags
// too, and -json makes the go command refuse -u and -w, which would change
// the GOENV file. go env prints every name it is asked for, unset ones as
// "", unless GOFLAGS holds -changed, which leaves out each one at its
// default: a name missing from its output is an error, not an empty
// setting. Output past maxOutput is an error, never a truncated parse.
func Read(ctx context.Context, dir string, names ...string) (map[string]string, error) {
	cmd := exec.CommandContext(ctx, "go", append([]string{"env", "-json"}, names...)...)
	cmd.Dir = dir
	stdout := boundedio.New(maxOutput, boundedio.Refuse)
	stderr := boundedio.New(maxOutput, boundedio.KeepHead)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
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
// creates a file with O_EXCL, under a name no one can guess, in dir or, as
// the go command creates the directories it needs, in dir's nearest
// ancestor that exists, and removes it. Mode bits cannot decide it: a
// sandbox policy (macOS's Seatbelt) can deny a write that they allow, and
// a drvfs mount shows every file as writable.
func (e *Environment) ProbeWritable(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("it is not an absolute path")
	}
	existing, err := nearestExisting(filepath.Clean(dir))
	if err != nil {
		return err
	}
	name := filepath.Join(existing, ".millennium-probe-"+randomName())
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("cannot create a file in %s: %w", existing, err)
	}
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

// randomName is 128 random bits, in hex: a name no other process can
// predict and plant first.
func randomName() string {
	b := make([]byte, 16)
	// crypto/rand.Read never returns an error; it crashes the program
	// instead, since Go 1.24.
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

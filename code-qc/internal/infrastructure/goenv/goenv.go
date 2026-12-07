// Package goenv asks the go command where its caches are, and probes
// whether a directory can be written. It reads the engine's environment and
// never changes it: the go command runs with exactly the variables the
// user set, so a `go env -w` setting in the GOENV file counts as well.
package goenv

import (
	"bytes"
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
)

// maxOutput bounds what `go env` may print: three paths.
const maxOutput = 64 << 10

// Environment is the go command's environment, as seen from the
// repository at root.
type Environment struct {
	root string
}

// New returns the environment of the go command run in root.
func New(root string) *Environment { return &Environment{root: root} }

// GoCaches is GOCACHE, GOMODCACHE and GOPATH as `go env` reports them. The
// go command runs in the repository with the engine's environment,
// unchanged: cmd.Env is left nil, which exec reads as the process's own.
func (e *Environment) GoCaches(ctx context.Context) (domain.GoCaches, error) {
	cmd := exec.CommandContext(ctx, "go", append([]string{"env", "-json"}, cacheNames...)...)
	cmd.Dir = e.root
	stdout := &limitedBuffer{limit: maxOutput}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	err := cmd.Run()
	if stdout.exceeded {
		return domain.GoCaches{}, fmt.Errorf("go env printed more than %d bytes", maxOutput)
	}
	if err != nil {
		return domain.GoCaches{}, fmt.Errorf("go env could not run: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	env := map[string]string{}
	if err := json.Unmarshal(stdout.buf.Bytes(), &env); err != nil {
		return domain.GoCaches{}, fmt.Errorf("read go env's output: %w", err)
	}
	for _, name := range cacheNames {
		if _, ok := env[name]; !ok {
			return domain.GoCaches{}, fmt.Errorf("go env left %s out of its output, as it does with -changed in GOFLAGS; remove -changed from GOFLAGS (go env -w GOFLAGS=... or the environment)", name)
		}
	}
	return domain.GoCaches{Build: env["GOCACHE"], Modules: env["GOMODCACHE"], Path: env["GOPATH"]}, nil
}

// cacheNames are the settings GoCaches asks for. go env prints each, unset
// ones as "", unless GOFLAGS holds -changed, which leaves out each one at
// its default: a name missing from its output is an error, not a location.
var cacheNames = []string{"GOCACHE", "GOMODCACHE", "GOPATH"}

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

// limitedBuffer keeps up to limit bytes and fails the write that would pass
// it, which closes the pipe, so the command stops instead of filling memory.
type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		b.exceeded = true
		return 0, errors.New("output limit exceeded")
	}
	return b.buf.Write(p)
}

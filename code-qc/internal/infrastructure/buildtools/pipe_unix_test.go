//go:build unix

package buildtools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// pipeIn makes a named pipe at name in the repository at root.
func pipeIn(t *testing.T, root, name string) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := syscall.Mkfifo(p, 0o644); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	return p
}

// assertNamesThePipe fails unless err is a timeout whose message names
// pipe as a named pipe.
func assertNamesThePipe(t *testing.T, err error, pipe string) {
	t.Helper()
	want := domain.QuoteUntrusted(pipe, 200) + " is a named pipe"
	if !errors.As(err, new(*starter.TimeoutError)) || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v\nwant a timeout saying %s", err, want)
	}
}

// go vet loads every package of the module, so it waits on a named pipe
// left as a .go file in any of them, one no program was given; its
// timeout names the pipe, found among the module's folders (SR-22g).
func TestGoVetTimeoutNamesAPipeInAPackageItLoads(t *testing.T) {
	root := repoWith(t, map[string]string{
		"svc/go.mod":   "module svc\n\ngo 1.25\n",
		"svc/a.go":     "package svc\n\nfunc A() int { return 1 }\n",
		"svc/sub/c.go": "package sub\n",
	})
	pipe := pipeIn(t, root, "svc/sub/b.go")
	trusted := toolpathtest.Trusted()
	run := trustedRun(t, root, trusted)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err := newTools(t, root, trusted).GoVet(ctx, "svc", run)
	assertNamesThePipe(t, err, pipe)
}

// mypy, a project tool, follows the imports of the files it is given
// through the folder it runs in; its timeout names a named pipe there
// (SR-22g).
func TestMypyTimeoutNamesAPipeInItsFolder(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "mypy"), []byte("#!/bin/sh\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	toolpathtest.FirstOnPath(t, bin)
	root := repoWith(t, map[string]string{"pkg/a.py": "from lib import b\n", "pkg/lib/__init__.py": ""})
	pipe := pipeIn(t, root, "pkg/lib/b.py")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err := newTools(t, root, toolpathtest.Trusted()).Mypy(ctx, "pkg", []string{"pkg/a.py"})
	assertNamesThePipe(t, err, pipe)
}

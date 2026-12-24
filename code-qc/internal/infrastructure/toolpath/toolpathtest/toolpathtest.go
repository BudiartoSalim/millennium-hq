// Package toolpathtest helps test the adapters that run trusted tools:
// Trusted finds them on the test's PATH, and Plant puts a program of an
// agent's there. Only test code may import it: it imports testing, which no
// engine binary may link.
package toolpathtest

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"millennium-code-qc/internal/infrastructure/gitrepo"
	"millennium-code-qc/internal/infrastructure/toolpath"
)

// Trusted is the trusted tools on the test's PATH, with the folders agents
// can write.
func Trusted(agentFolders ...string) *toolpath.Tools {
	return toolpath.New(gitrepo.NewResolver(), agentFolders...)
}

// Planted is a program standing in for a tool that an agent wrote.
type Planted struct {
	path, marker string
}

// Plant writes the program name in dir, which it creates, and puts dir
// first on PATH. It records that it ran and fails. The shell script it is
// needs a Unix, so the test is skipped on Windows.
func Plant(t testing.TB, dir, name string) Planted {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the planted tool is a shell script")
	}
	p := Planted{path: filepath.Join(dir, name), marker: filepath.Join(t.TempDir(), "ran")}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.path, []byte("#!/bin/sh\n: > '"+p.marker+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	FirstOnPath(t, dir)
	return p
}

// Path is where the program lies.
func (p Planted) Path() string { return p.path }

// AssertNotRun fails the test if the program ran.
func (p Planted) AssertNotRun(t testing.TB) {
	t.Helper()
	if _, err := os.Lstat(p.marker); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the planted %s ran (%v)", p.path, err)
	}
}

// FirstOnPath puts dir before the rest of PATH.
func FirstOnPath(t testing.TB, dir string) {
	t.Helper()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

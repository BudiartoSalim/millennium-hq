//go:build unix

package goanalyzer

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A FIFO named like a Go file, or a link to one, would block the read, so
// it is refused at once rather than read (H-4, SR-20a).
func TestGoForeignCoverageRefusesAFIFO(t *testing.T) {
	for _, name := range []string{"fifo.go", "link.go"} {
		t.Run(name, func(t *testing.T) {
			root := treeWith(t, map[string]string{"p/a.go": "package p\n"})
			fifo := filepath.Join(root, "p", "fifo.go")
			if name == "link.go" {
				fifo = filepath.Join(root, "fifo")
				symlink(t, fifo, filepath.Join(root, "p", name))
			}
			if err := syscall.Mkfifo(fifo, 0o644); err != nil {
				t.Fatalf("make a FIFO: %v", err)
			}
			start := time.Now()
			if _, err := NewSources(root).GoForeignCoverage("p"); err == nil || !strings.Contains(err.Error(), name+" must be a regular file, found a named pipe") {
				t.Fatalf("GoForeignCoverage = %v, want the FIFO refused", err)
			}
			if took := time.Since(start); took > time.Second {
				t.Fatalf("refusing the FIFO took %v", took)
			}
		})
	}
}

// A go.mod that is a FIFO, or a link, is refused at once: the module it
// names is unknown, and a FIFO would hold the read (H-4, SR-20a).
func TestModuleRefusesAGoModThatIsNoRegularFile(t *testing.T) {
	for _, kind := range []string{"a named pipe", "a symlink"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			goMod := filepath.Join(root, "go.mod")
			var err error
			if kind == "a named pipe" {
				err = syscall.Mkfifo(goMod, 0o644)
			} else {
				err = os.Symlink(filepath.Join(root, "elsewhere.mod"), goMod)
			}
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			_, err = New(root).Analyze(t.Context(), "a.go", []byte("package a\n"))
			if err == nil || !strings.Contains(err.Error(), "go.mod must be a regular file, found "+kind) {
				t.Fatalf("Analyze = %v, want go.mod refused as %s", err, kind)
			}
			if took := time.Since(start); took > time.Second {
				t.Fatalf("refusing go.mod took %v", took)
			}
		})
	}
}

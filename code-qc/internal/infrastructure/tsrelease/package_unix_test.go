//go:build unix

package tsrelease

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func makeFIFO(t *testing.T, path string) {
	t.Helper()
	remove(t, path)
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Fatal(err)
	}
}

// SR-4, AC-1: a listed file, or package.json, that is a named pipe is
// refused at once, without waiting for a writer.
func TestReadRefusesANamedPipeAtOnce(t *testing.T) {
	_, p := testPackage(t, "6.0.3")
	makeFIFO(t, filepath.Join(p.path, "lib", "lib.es5.d.ts"))
	start := time.Now()
	if _, err := p.read(testRelease("6.0.3")); err == nil || !strings.Contains(err.Error(), "it is a named pipe, not a regular file") {
		t.Fatalf("err = %v", err)
	}
	makeFIFO(t, filepath.Join(p.path, "package.json"))
	if _, err := p.version(); err == nil || !strings.Contains(err.Error(), "node_modules/typescript/package.json cannot be read") {
		t.Fatalf("err = %v", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("refusing the pipes took %v", took)
	}
}

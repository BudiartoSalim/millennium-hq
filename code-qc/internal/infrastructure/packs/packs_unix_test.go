//go:build unix

package packs

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"millennium-code-qc/internal/domain"
)

// A named pipe in place of the conventions folder is refused at once: it
// is never waited on (H-7, SR-20a).
func TestReadDirNeverWaitsOnAPipe(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "conventions")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := ReadDir(fifo, domain.PackProject); err == nil || !strings.Contains(err.Error(), "must be a directory, found a named pipe") {
		t.Fatalf("ReadDir(a pipe) = %v; want it refused", err)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("refusing a pipe took %v", took)
	}
}

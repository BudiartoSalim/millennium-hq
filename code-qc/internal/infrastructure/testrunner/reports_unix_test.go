//go:build unix

package testrunner

import (
	"syscall"
	"testing"
)

// makeFIFO leaves a named pipe as the report: opening it to read would
// block until a writer came, and none does.
func makeFIFO(path string) error { return syscall.Mkfifo(path, 0o600) }

// A FIFO or a link where the report goes blocks the suite, at once, and
// the run's directory is still removed (SR-31).
func TestReportsAreNeverReadThroughAFIFOOrALink(t *testing.T) {
	tests := []struct{ report, want string }{
		{"fifo", "must be a regular file, found a named pipe"},
		{"link", "must be a regular file, found a symlink"},
	}
	for _, tt := range tests {
		for _, suite := range []string{"go", "python"} {
			t.Run(suite+" "+tt.report, func(t *testing.T) {
				assertRefused(t, suite, tt.report, tt.want)
			})
		}
	}
}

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
		{"fifo", "is a named pipe, not a regular file"},
		{"link", "is a symlink, not a regular file"},
	}
	for _, tt := range tests {
		for _, suite := range []string{"go", "python"} {
			t.Run(suite+" "+tt.report, func(t *testing.T) {
				assertRefused(t, suite, tt.report, tt.want)
			})
		}
	}
}

// A report swapped for a FIFO or a link after it was inspected is still
// never read through: the open does not follow a link and does not wait
// for a writer, and the file opened must be the one inspected.
func TestReadReportRefusesWhatTheOpenFinds(t *testing.T) {
	dir := t.TempDir()
	fifo := dir + "/fifo"
	if err := makeFIFO(fifo); err != nil {
		t.Fatal(err)
	}
	f, err := openReport(fifo)
	if err != nil {
		t.Fatalf("open of a FIFO with no writer: %v, want it to return at once", err)
	}
	_ = f.Close()
	if err := linkToForgedReport(dir + "/link"); err != nil {
		t.Fatal(err)
	}
	if f, err := openReport(dir + "/link"); err == nil {
		_ = f.Close()
		t.Fatal("the open followed a link")
	}
}

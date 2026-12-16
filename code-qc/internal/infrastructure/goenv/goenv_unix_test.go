//go:build unix

package goenv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// A location the OS will not let the engine write is not writable, whether
// it exists or only its nearest existing ancestor does. Mode bits decide
// here only because the test sets them; the probe writes, so a sandbox
// policy that denies a write the bits allow is caught the same way.
func TestProbeWritableRefusesAReadOnlyLocation(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a 0555 directory")
	}
	tests := []struct {
		name  string
		probe func(readOnly string) string
	}{
		{"the location itself", func(readOnly string) string { return readOnly }},
		{"a location below it that does not exist", func(readOnly string) string { return filepath.Join(readOnly, ".cache", "go-build") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			readOnly := t.TempDir()
			if err := os.Chmod(readOnly, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(readOnly, 0o755) })
			err := New("", toolpathtest.Trusted()).ProbeWritable(tt.probe(readOnly))
			if err == nil || !strings.Contains(err.Error(), "cannot create a file in "+readOnly) {
				t.Fatalf("ProbeWritable = %v, want an error naming %s", err, readOnly)
			}
			if left := dirEntries(t, readOnly); len(left) != 0 {
				t.Fatalf("left %q in %s", left, readOnly)
			}
		})
	}
}

// End to end: GOCACHE set to a read-only directory is the location go env
// reports, and the probe refuses it.
func TestGoCachesInAReadOnlyLocationAreNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a 0555 directory")
	}
	readOnly := t.TempDir()
	if err := os.Chmod(readOnly, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(readOnly, 0o755) })
	t.Setenv("GOCACHE", filepath.Join(readOnly, "go-build"))
	env := New(t.TempDir(), toolpathtest.Trusted())
	settings, err := env.GoSettings(t.Context())
	caches := settings.Caches
	if err != nil {
		t.Fatalf("GoSettings: %v", err)
	}
	if err := env.ProbeWritable(caches.Build); err == nil {
		t.Fatalf("ProbeWritable(%s) passed, want it refused", caches.Build)
	}
}

//go:build unix

package tsrelease

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// CR-4: a stale folder that cannot be removed is no error for the run that
// finds it; it stays, and a later run removes it once it can.
func TestAStaleFolderThatCannotBeRemovedIsTriedAgain(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root removes what its mode protects")
	}
	c, base := placedCompiler(t)
	stuck := makeAged(t, base, "run-stuck", time.Hour)
	if err := os.Chmod(stuck, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) })
	_, remove := buildInfoFile(t, c)
	if err := remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(stuck, "tsbuildinfo")); err != nil {
		t.Fatalf("the folder that could not be removed: %v", err)
	}
	if err := os.Chmod(stuck, 0o700); err != nil {
		t.Fatal(err)
	}
	setAge(t, stuck, time.Hour)
	_, remove = buildInfoFile(t, c)
	defer func() { _ = remove() }()
	if _, err := os.Lstat(stuck); !os.IsNotExist(err) {
		t.Fatalf("the next run kept the stale folder: %v", err)
	}
}

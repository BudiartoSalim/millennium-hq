package statestore

import (
	"os"
	"path/filepath"
	"testing"

	"millennium-code-qc/internal/domain"
)

// On Windows the fallback in the shared temporary directory always blocks
// with the MILLENNIUM_STATE_DIR message, and is never created (SR-28).
func TestSharedFolderAlwaysBlocksOnWindows(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "millennium-state")
	assertUntrusted(t, New(dir, domain.StateFolderSharedTemp), "cannot check who owns it")
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("the fallback folder was created: %v", err)
	}
}

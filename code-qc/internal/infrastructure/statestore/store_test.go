package statestore

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

// counting increments and resets keys in s, failing the test on any error.
func counting(t *testing.T, s *Store) {
	t.Helper()
	for want := 1; want <= 3; want++ {
		if got, err := s.Increment("session/agent"); err != nil || got != want {
			t.Fatalf("Increment = %d, %v; want %d", got, err, want)
		}
	}
	if got, err := s.Increment("../../etc/passwd"); err != nil || got != 1 {
		t.Fatalf("keys are independent and safe as file names: %d, %v", got, err)
	}
	if err := s.Reset("session/agent"); err != nil {
		t.Fatal(err)
	}
	if err := s.Reset("never-set"); err != nil {
		t.Fatalf("resetting an unknown key is fine: %v", err)
	}
	if got, err := s.Increment("session/agent"); err != nil || got != 1 {
		t.Fatalf("after Reset the count restarts, got %d, %v", got, err)
	}
}

// A chosen folder is created, parents too, and counts.
func TestStore(t *testing.T) {
	counting(t, New(filepath.Join(t.TempDir(), "a", "state"), domain.StateFolderChosen))
}

func TestStoreRejectsCorruptCounters(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, domain.StateFolderChosen)
	for _, content := range []string{"not a number", "", strings.Repeat("1", maxCounterBytes+1)} {
		if err := os.WriteFile(filepath.Join(dir, counterName("k")), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Increment("k"); err == nil {
			t.Fatalf("a counter of %q must be an error, not a silent reset", content)
		}
	}
	blocked := New(filepath.Join(dir, "file-not-dir"), domain.StateFolderChosen)
	if err := os.WriteFile(filepath.Join(dir, "file-not-dir"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := blocked.Increment("k"); err == nil {
		t.Fatal("an unusable state directory must be an error")
	}
	if err := blocked.Reset("k"); err == nil {
		t.Fatal("an unusable state directory must be an error")
	}
}

// Where the OS reports no owner the engine checks (Windows), the fallback
// in the shared temporary directory blocks with the MILLENNIUM_STATE_DIR
// message, whatever the folder is, and nothing is created (SR-28; the
// Windows default is in store_windows_test.go).
func TestSharedFolderBlocksWhereOwnersAreNotChecked(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "millennium-state")
	s := New(dir, domain.StateFolderSharedTemp)
	s.checks.ownersChecked = false
	assertUntrusted(t, s, "cannot check who owns it")
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("the fallback folder was created: %v", err)
	}
}

// assertUntrusted fails unless both of s's operations block with the
// message naming its folder, why (want), and the fix. The message quotes
// the folder as Go does, so a Windows path's backslashes appear doubled.
func assertUntrusted(t *testing.T, s *Store, want string) {
	t.Helper()
	_, incErr := s.Increment("k")
	for _, err := range []error{incErr, s.Reset("k")} {
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "set MILLENNIUM_STATE_DIR") || !strings.Contains(err.Error(), strconv.Quote(s.dir)) {
			t.Fatalf("err = %v, want the folder, %q and the MILLENNIUM_STATE_DIR fix", err, want)
		}
	}
}

// SR-22f2, U-12: a Reset with no count to forget writes nothing and
// creates no folder, chosen or the shared fallback, so a Stop that passes
// leaves the disk as it was. Where the OS reports no owner the engine
// checks (Windows), Reset in the fallback refuses, as every use of it does
// (SR-28), and creates no folder either.
func TestResetCreatesNoFolder(t *testing.T) {
	tests := []struct {
		place domain.StateFolderPlace
		// refusal is what Reset's error says; empty, Reset succeeds.
		refusal string
	}{
		{domain.StateFolderChosen, ""},
		{domain.StateFolderSharedTemp, sharedFallbackRefusal},
	}
	for _, tt := range tests {
		dir := filepath.Join(t.TempDir(), "a", "state")
		err := New(dir, tt.place).Reset("k")
		if (err != nil) != (tt.refusal != "") || err != nil && !strings.Contains(err.Error(), tt.refusal) {
			t.Fatalf("place %v: Reset = %v, want the refusal %q (none: nothing to forget)", tt.place, err, tt.refusal)
		}
		if _, err := os.Lstat(filepath.Dir(dir)); !os.IsNotExist(err) {
			t.Fatalf("place %v: Reset created a folder: %v", tt.place, err)
		}
	}
}

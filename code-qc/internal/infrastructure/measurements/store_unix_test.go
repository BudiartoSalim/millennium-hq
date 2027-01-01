//go:build unix

package measurements

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"millennium-code-qc/internal/domain"
)

// SEC-1: a named pipe planted at the day file cannot hold the append: it
// is refused at once, the record drops, and nothing hangs. Without the
// regular-file check the open would wait for a writer forever — a gate
// run hung in such an open ignores SIGTERM and SIGINT — so the test
// bounds the append at two seconds and fails it if it waits.
func TestAppendRefusesAPlantedNamedPipe(t *testing.T) {
	dir := t.TempDir()
	name := time.Now().UTC().Format(dayFormat) + ".jsonl"
	path := filepath.Join(dir, name)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	store := New(dir, domain.StateFolderChosen)
	done := make(chan error, 1)
	go func() { done <- store.Append(rec("Bash", 1)) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("Append = %v, want a fast refusal naming the file", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Append waited on the planted pipe")
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&fs.ModeNamedPipe == 0 {
		t.Fatalf("the pipe was touched: %v %v", info.Mode(), err)
	}
}

// CR-2: the fallback in the shared temporary directory is trusted by the
// same rules as the state folder (SR-4): a fallback the engine cannot
// trust fails the append and degrades Records to nothing, whatever it
// holds — a folder others can write, a link, a regular file. Mirrors
// statestore's TestSharedFolderBlocksWhatItCannotTrust; a regression of
// the trust-rule wiring fails here.
func TestSharedFolderBlocksWhatItCannotTrust(t *testing.T) {
	tests := []struct {
		name string
		make func(t *testing.T, dir string)
	}{
		{"0777", dirWithMode(0o777)},
		{"0720", dirWithMode(0o720)},
		{"a link", linkToPrivateDir},
		{"a regular file", regularFile},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "millennium-measurements")
			tt.make(t, dir)
			store := New(dir, domain.StateFolderSharedTemp)
			if err := store.Append(rec("Bash", 1)); err == nil || !strings.Contains(err.Error(), "measurements") {
				t.Fatalf("Append = %v, want the untrusted folder refused", err)
			}
			visits := 0
			store.Records(30, func(domain.Measurement) { visits++ })
			if visits != 0 {
				t.Fatalf("Records visited %d, want nothing", visits)
			}
		})
	}
}

// CR-2: the fallback folder the engine creates is owner-only, checked,
// and holds the records (mirrors statestore's
// TestSharedFolderOfTheUsersOwnCounts).
func TestSharedFallbackFolderIsMadeOwnerOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "millennium-measurements")
	store := New(dir, domain.StateFolderSharedTemp)
	if err := store.Append(rec("Bash", 1)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("the fallback folder is %v, %v; want a 0700 directory", info.Mode(), err)
	}
	visits := 0
	store.Records(30, func(domain.Measurement) { visits++ })
	if visits != 1 {
		t.Fatalf("Records visited %d, want 1", visits)
	}
}

// dirWithMode makes a directory, then sets its mode.
func dirWithMode(mode fs.FileMode) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		privateDir(t, dir)
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
	}
}

// linkToPrivateDir makes dir a link to a private directory of the user's.
func linkToPrivateDir(t *testing.T, dir string) {
	t.Helper()
	target := t.TempDir()
	if err := os.Chmod(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
}

// regularFile makes dir a regular file.
func regularFile(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(dir, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// privateDir makes dir a private directory of the user's.
func privateDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}

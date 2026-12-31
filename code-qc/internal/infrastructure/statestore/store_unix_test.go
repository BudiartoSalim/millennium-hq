//go:build unix

package statestore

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

// sharedFallbackRefusal is empty: on Unix the shared temporary directory's
// fallback is checked, not refused outright (SR-27).
const sharedFallbackRefusal = ""

// The fallback folder is made owner-only, checked, and counts (SR-27).
func TestSharedFolderOfTheUsersOwnCounts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "millennium-state")
	counting(t, New(dir, domain.StateFolderSharedTemp))
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("the fallback folder is %v, %v; want a 0700 directory", info.Mode(), err)
	}
}

// A fallback folder made first, by another user or another process, is
// never used: one another user owns (through the owner seam, which says
// the engine runs as someone else), one group or others can write, a link
// even to the user's own private directory, and a regular file (SR-27).
func TestSharedFolderBlocksWhatItCannotTrust(t *testing.T) {
	tests := []struct {
		name, want string
		make       func(t *testing.T, dir string)
		euid       func() int
	}{
		{"another user's", "another user owns it", privateDir, someoneElse},
		{"0777", "group or others can write it", dirWithMode(0o777), os.Geteuid},
		{"0720", "group or others can write it", dirWithMode(0o720), os.Geteuid},
		{"a link to the user's own directory", "it is a link", linkToPrivateDir, os.Geteuid},
		{"a regular file", "it is not a directory", regularFile, os.Geteuid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "millennium-state")
			tt.make(t, dir)
			s := New(dir, domain.StateFolderSharedTemp)
			s.euid = tt.euid
			assertUntrusted(t, s, tt.want)
		})
	}
}

// On a file system that shows every file as 0777 and the user's (drvfs),
// the fallback blocks: through a fake stat of what drvfs reports (SR-29).
func TestSharedFolderBlocksOnAFileSystemShowingEveryFileAs0777(t *testing.T) {
	s := New("/tmp/millennium-state", domain.StateFolderSharedTemp)
	c := checks{s.ownersChecked, s.owner, s.euid}
	drvfs := fakeInfo{mode: fs.ModeDir | 0o777, uid: uint32(os.Geteuid())}
	if problem := folderFacts(drvfs, c).Problem(); problem == "" {
		t.Fatal("a 0777 folder of the user's is trusted")
	}
	private := fakeInfo{mode: fs.ModeDir | 0o700, uid: uint32(os.Geteuid())}
	if problem := folderFacts(private, c).Problem(); problem != "" {
		t.Fatalf("a 0700 folder of the user's is refused: %s", problem)
	}
}

// fakeInfo is what stat reports of a file: its mode and owner.
type fakeInfo struct {
	mode fs.FileMode
	uid  uint32
}

func (f fakeInfo) Name() string       { return "millennium-state" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return &syscall.Stat_t{Uid: f.uid} }

// someoneElse is a user id other than the engine's: the folder's owner, as
// seen by an engine that runs as another user.
func someoneElse() int { return os.Geteuid() + 1 }

// dirWithMode makes a directory, then sets its mode.
func dirWithMode(mode fs.FileMode) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		privateDir(t, dir)
		chmod(t, dir, mode)
	}
}

// linkToPrivateDir makes dir a link to a private directory of the user's.
func linkToPrivateDir(t *testing.T, dir string) {
	target := t.TempDir()
	chmod(t, target, 0o700)
	if err := os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
}

func regularFile(t *testing.T, dir string) {
	if err := os.WriteFile(dir, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func privateDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}

func chmod(t *testing.T, dir string, mode fs.FileMode) {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
}

// SR-22f3: a counter is read without following a final link and without
// waiting: a named pipe in its place is refused at once, and so is a link,
// whatever it points to.
func TestACounterThatIsNoRegularFileIsRefusedAtOnce(t *testing.T) {
	tests := []struct {
		name  string
		place func(t *testing.T, path string)
	}{
		{"a named pipe", func(t *testing.T, path string) {
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Skipf("cannot create a named pipe here: %v", err)
			}
		}},
		{"a link to a counter", func(t *testing.T, path string) {
			target := filepath.Join(t.TempDir(), "count")
			if err := os.WriteFile(target, []byte("1"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			tt.place(t, filepath.Join(dir, counterName("k")))
			if err := incrementWithin(t, dir, time.Second); err == nil || !strings.Contains(err.Error(), "remove that file") {
				t.Fatalf("Increment = %v, want the counter refused, saying to remove it", err)
			}
		})
	}
}

// incrementWithin is the error of incrementing a count in dir, failing the
// test when the increment waits past within.
func incrementWithin(t *testing.T, dir string, within time.Duration) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { _, err := New(dir, domain.StateFolderChosen).Increment("k"); done <- err }()
	select {
	case err := <-done:
		return err
	case <-time.After(within):
		t.Fatal("Increment waited on the counter")
		return nil
	}
}

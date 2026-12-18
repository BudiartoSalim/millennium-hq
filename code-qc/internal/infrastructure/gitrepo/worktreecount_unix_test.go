//go:build unix

package gitrepo

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

// skipAsRoot skips a test of what a file's mode keeps from being read,
// which root reads all the same.
func skipAsRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
}

// A linked worktree whose `.git` may not be read, or names a path that may
// not be looked at, counts: what it names cannot be told (SR-17).
func TestAWorktreeWithAnUnreadableGitfileCounts(t *testing.T) {
	skipAsRoot(t)
	elsewhere(t)
	main, common, _, _ := worktreeRepoIn(t, dotGit)
	w, record := farWorktree(t, main, common)
	locked := resolvedTempDir(t)
	for name, unreadable := range map[string]func(t *testing.T){
		"mode 000": func(t *testing.T) {
			setGitfile(t, w, "gitdir: "+record+"\n")
			chmod(t, filepath.Join(w, ".git"), 0)
		},
		"naming a path that may not be looked at": func(t *testing.T) {
			setGitfile(t, w, "gitdir: "+filepath.Join(locked, "record")+"\n")
			chmod(t, locked, 0)
		},
	} {
		t.Run(name, func(t *testing.T) {
			unreadable(t)
			assertCounts(t, main, w, true)
		})
	}
}

// A gitfile path the walk will not follow, such as one through
// /proc/self, is followed by the OS, which tells whether it names the
// record (SR-17).
func TestNamesRecordWhereTheWalkStops(t *testing.T) {
	if _, err := os.Stat("/proc/self/cwd"); err != nil {
		t.Skipf("no /proc/self here: %v", err)
	}
	record := resolvedTempDir(t)
	t.Chdir(filepath.Dir(record))
	through := "gitdir: /proc/self/cwd/" + filepath.Base(record)
	if !namesRecord(newOSFiles(), record, "/", through, hostSyntax) {
		t.Errorf("%q does not name %s", through, record)
	}
	if namesRecord(newOSFiles(), record, "/", through+"x", hostSyntax) {
		t.Errorf("%q names %s", through+"x", record)
	}
}

// chmod sets the mode of p, and gives it back its owner's rights when the
// test ends, so that the test's folders can be removed.
func chmod(t *testing.T, p string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o700) }) // the test's folders are removed after, which reports what is left
}

// A linked worktree whose `.git` is a named pipe counts, and the pipe is
// never waited on, nor one swapped in for a gitfile while it is read
// (SR-17).
func TestAWorktreeWithAPipeForGitfileCounts(t *testing.T) {
	elsewhere(t)
	main, common, _, _ := worktreeRepoIn(t, dotGit)
	w, record := farWorktree(t, main, common)
	removeAll(t, filepath.Join(w, ".git"))
	if err := syscall.Mkfifo(filepath.Join(w, ".git"), 0o644); err != nil {
		t.Fatal(err)
	}
	var folders *agentFolders
	var err error
	assertPrompt(t, func() { folders, err = sessionFolders(newOSFiles(), main) })
	if err != nil || !slices.Contains(folders.known(), w) {
		t.Fatalf("with a pipe for %s, the folders are %v, %v; want it among them", filepath.Join(w, ".git"), folders, err)
	}
	swapping(t, filepath.Join(w, ".git"), "gitdir: "+record+"\n")
	assertNeverWaits(t, func() { _, _ = sessionFolders(newOSFiles(), main) }) // only the wait is under test
}

//go:build unix

package gitrepo

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// swapping puts a named pipe in the place of the regular file at p and back,
// over and over, until the test ends: a read that looks at the file and then
// opens it plainly soon opens the pipe, and waits for a writer that never
// comes.
func swapping(t *testing.T, p, content string) {
	t.Helper()
	dir := t.TempDir()
	fifo, file := filepath.Join(dir, "fifo"), filepath.Join(dir, "file")
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
			}
			// A failed step leaves what is at p, and the next one goes on.
			_ = syscall.Mkfifo(fifo, 0o644)
			_ = os.Rename(fifo, p)
			_ = os.WriteFile(file, []byte(content), 0o644)
			_ = os.Rename(file, p)
		}
	}()
	t.Cleanup(func() { close(stop); <-stopped })
}

// assertNeverWaits fails the test when one of many reads waits, whether a
// read succeeds or is refused.
func assertNeverWaits(t *testing.T, read func()) {
	t.Helper()
	for range 2000 {
		assertPrompt(t, read)
	}
}

// assertPrompt runs read and fails the test when it takes long, as one that
// waits on a named pipe does.
func assertPrompt(t *testing.T, read func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); read() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the read waits on a named pipe")
	}
}

// A working-tree file swapped for a named pipe after it was inspected is
// refused at once (AC-13, F2-1).
func TestReadWorkingNeverWaitsOnAPipeSwappedIn(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.go", "package a\n")
	repo := open(t, dir)
	swapping(t, filepath.Join(dir, "a.go"), "package a\n")
	assertNeverWaits(t, func() { _, _ = repo.ReadWorking("a.go") })
}

// So is a worktree record's gitdir, where git lists the worktrees (AC-13,
// F2-1).
func TestListedRecordsNeverWaitOnAPipeSwappedIn(t *testing.T) {
	records := t.TempDir()
	mkdir(t, filepath.Join(records, "agent"))
	gitdir := filepath.Join(records, "agent", "gitdir")
	writeFile(t, gitdir, "/w/.git\n")
	entries, err := os.ReadDir(records)
	if err != nil {
		t.Fatal(err)
	}
	swapping(t, gitdir, "/w/.git\n")
	assertNeverWaits(t, func() { _, _ = listedRecords(records, entries) })
}

// Where git lists the worktrees, a record's gitdir that is no regular file is
// refused before git reads it, which would wait on a pipe (AC-13).
func TestOtherWorktreesRefusesAnIrregularGitdirWhereGitLists(t *testing.T) {
	for name, tt := range map[string]struct {
		replace func(t *testing.T, p string)
		want    string
	}{
		"a link":       {linkToAGitdir, "found a symlink"},
		"a named pipe": {makeFifo, "found a named pipe"},
		"a directory":  {func(t *testing.T, p string) { mkdir(t, p) }, "found a directory"},
	} {
		t.Run(name, func(t *testing.T) {
			main, common, _, _ := worktreeRepoIn(t, separateGitDir)
			repo := open(t, main)
			p := recordFile(common, "agent", "gitdir")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			tt.replace(t, p)
			var err error
			assertPrompt(t, func() { _, err = repo.OtherWorktrees(t.Context()) })
			assertErrorSays(t, err, p, tt.want)
		})
	}
}

//go:build !windows

package gitrepo

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A gitdir that is a named pipe, a directory, a device or a link is never
// opened, and the listing blocks, naming the record's file and the way
// out (SR-9). A pipe would hold git, and so the hook, until a writer came:
// the call must return at once.
func TestOtherWorktreesRefusesAGitdirThatIsNoRegularFile(t *testing.T) {
	for name, tt := range map[string]struct {
		make func(t *testing.T, p string)
		want string
	}{
		"a named pipe":             {makeFifo, "is a named pipe"},
		"a directory":              {func(t *testing.T, p string) { mkdir(t, p) }, "is a directory"},
		"a link to a device":       {func(t *testing.T, p string) { makeLink(t, os.DevNull, p) }, "is a symlink"},
		"a link to a regular file": {linkToAGitdir, "is a symlink"},
	} {
		t.Run(name, func(t *testing.T) {
			main, common, _, _ := worktreeRepoIn(t, dotGit)
			p := recordFile(common, "agent", "gitdir")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			tt.make(t, p)
			start := time.Now()
			_, err := open(t, main).OtherWorktrees(t.Context())
			if took := time.Since(start); took > time.Second {
				t.Fatalf("took %v", took)
			}
			assertErrorSays(t, err, p, tt.want, "git worktree prune", "git worktree remove --force")
		})
	}
}

func makeFifo(t *testing.T, p string) {
	t.Helper()
	if err := syscall.Mkfifo(p, 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// linkToAGitdir makes p a link to a regular file that reads as a gitdir.
func linkToAGitdir(t *testing.T, p string) {
	t.Helper()
	target := filepath.Join(t.TempDir(), "gitdir")
	writeFile(t, target, "/elsewhere/.git\n")
	makeLink(t, target, p)
}

// A device in place of a gitdir is refused before it is opened.
func TestReadGitdirRefusesADevice(t *testing.T) {
	if _, err := readGitdir(os.DevNull); !errorMatches(err, "is a device") {
		t.Fatalf("err = %v", err)
	}
}

// Should a pipe or a link take the place of the regular file readGitdir
// looked at, opening it neither blocks nor follows the link, and the
// opened file is refused for not being the one looked at.
func TestGitdirSwappedAfterItWasLookedAt(t *testing.T) {
	dir := t.TempDir()
	regular := filepath.Join(dir, "regular")
	writeFile(t, regular, "/x/.git\n")
	info, err := os.Lstat(regular)
	if err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(dir, "pipe")
	makeFifo(t, pipe)
	start := time.Now()
	f, err := openGitdir(pipe)
	if err != nil {
		t.Fatalf("open a pipe: %v", err)
	}
	defer f.Close()
	if took := time.Since(start); took > time.Second {
		t.Fatalf("opening a pipe took %v", took)
	}
	if _, err := readOpenedGitdir(pipe, f, info); !errorMatches(err, "changed while it was being read") {
		t.Fatalf("a pipe swapped in: err = %v", err)
	}
	link := filepath.Join(dir, "link")
	makeLink(t, regular, link)
	if f, err := openGitdir(link); err == nil {
		f.Close()
		t.Fatal("a link swapped in: opened")
	}
	other := filepath.Join(dir, "other")
	writeFile(t, other, "/y/.git\n")
	f2, err := openGitdir(other)
	if err != nil {
		t.Fatal(err)
	}
	defer f2.Close()
	if _, err := readOpenedGitdir(other, f2, info); !errorMatches(err, "changed while it was being read") {
		t.Fatalf("another file swapped in: err = %v", err)
	}
}

// A record directory that may not be searched is skipped, as git skips
// it; a gitdir that may not be opened likewise.
func TestOtherWorktreesSkipsRecordsGitCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	main, common, _, _ := worktreeRepoIn(t, dotGit)
	record := filepath.Join(common, "worktrees", "agent")
	if err := os.Chmod(record, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(record, 0o755) })
	got, err := open(t, main).OtherWorktrees(t.Context())
	if err != nil {
		t.Fatalf("OtherWorktrees: %v", err)
	}
	assertSameSet(t, append(got, main), gitListed(t, main))
}

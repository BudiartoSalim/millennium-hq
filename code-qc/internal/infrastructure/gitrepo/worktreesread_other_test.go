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
		"a named pipe":             {makeFifo, "found a named pipe"},
		"a directory":              {func(t *testing.T, p string) { mkdir(t, p) }, "found a directory"},
		"a link to a device":       {func(t *testing.T, p string) { makeLink(t, os.DevNull, p) }, "found a symlink"},
		"a link to a regular file": {linkToAGitdir, "found a symlink"},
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
	if _, err := readGitdir(os.DevNull); !errorMatches(err, "found a device") {
		t.Fatalf("err = %v", err)
	}
}

// A record that is a named pipe holds no gitdir: git skips it, and so
// does the engine, at once, without opening the pipe.
func TestOtherWorktreesSkipsARecordThatIsANamedPipe(t *testing.T) {
	main, common, _, _ := worktreeRepoIn(t, dotGit)
	makeFifo(t, filepath.Join(common, "worktrees", "pipe"))
	start := time.Now()
	got, err := open(t, main).OtherWorktrees(t.Context())
	if took := time.Since(start); took > time.Second {
		t.Fatalf("took %v", took)
	}
	if err != nil {
		t.Fatalf("OtherWorktrees: %v", err)
	}
	assertSameSet(t, append(got, main), gitListed(t, main))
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

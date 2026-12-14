//go:build unix

package gitrepo

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"millennium-code-qc/internal/domain"
)

// SR-19: no git process runs inside a nested repository: its own
// core.fsmonitor program, which git would run for a status in it, never
// leaves its marker, whether the change set or the whole tree is listed.
func TestNestedRepositoryRunsNothingInside(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "main.go", "package main")
	commitAll(t, dir, "base")
	inner := nestedRepo(t, dir, "nested")
	m := newMarkers(t)
	script := filepath.Join(t.TempDir(), "monitor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+m.command("fsmonitor", "exit 1")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, inner, "config", "core.fsmonitor", script)
	write(t, inner, "inner.go", "package changed")
	repo := open(t, dir)

	set, err := repo.Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	assertLeftOut(t, set.LeftOut, domain.LeftOut{Path: "nested", Reason: domain.LeftOutNestedRepository})
	if _, err := repo.Files(t.Context()); err != nil {
		t.Fatalf("Files: %v", err)
	}
	m.assertNone(t)
}

// SR-19: what git lists with a trailing slash is left out only when it is
// a directory whose .git is a directory or a regular file, looked at
// without following a link. Git itself lists a directory whose .git is a
// link to a repository; a link to a nested repository, a .git that is a
// named pipe, a directory without .git and a file can stand there once
// git has listed the path.
func TestNestedRepositoryBlocksWhatIsNotOne(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "main.go", "package main")
	commitAll(t, dir, "base")
	target := nestedRepo(t, t.TempDir(), "target")
	if err := os.MkdirAll(filepath.Join(dir, "linked"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkT(t, filepath.Join(target, ".git"), filepath.Join(dir, "linked", ".git"))
	repo := open(t, dir)
	const linkedGit = `"linked/.git" is a symbolic link, where a nested repository has a directory or a gitfile: remove it, or add it to .gitignore at the repository's root as the line ` +
		"`/linked/`"
	if _, err := repo.Changes(t.Context(), ""); err == nil || !strings.Contains(err.Error(), linkedGit) {
		t.Fatalf("Changes: err = %v, want %q", err, linkedGit)
	}
	if _, err := repo.Files(t.Context()); err == nil || !strings.Contains(err.Error(), linkedGit) {
		t.Fatalf("Files: err = %v, want %q", err, linkedGit)
	}

	symlinkT(t, target, filepath.Join(dir, "link"))
	if err := os.MkdirAll(filepath.Join(dir, "pipe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe", ".git"), 0o600); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	write(t, dir, "plain/a.go", "package plain")
	write(t, dir, "file", "a file")
	tests := []struct{ dir, want string }{
		{"link", `git lists "link" as a nested repository, but it is a symbolic link, not a directory`},
		{"pipe", `"pipe/.git" is a named pipe, where a nested repository has a directory or a gitfile`},
		{"plain", `inspect nested repository "plain"`},
		{"plain", ": remove it, or add it to .gitignore at the repository's root as the line `/plain/`"},
		{"file", `but it is a regular file, not a directory`},
		{"gone", `inspect nested repository "gone"`},
		{"gone", ": remove it, or add it to .gitignore at the repository's root as the line `/gone/`"},
		{"../outside", "outside the repository"},
	}
	for _, tt := range tests {
		if err := repo.nestedRepository(tt.dir); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("nestedRepository(%q): err = %v, want %q", tt.dir, err, tt.want)
		}
	}
}

// SR-21: a nested repository's name is kept as git wrote it, newline and
// escape sequence included; the report quotes it.
func TestLeftOutKeepsNamesAsGitWritesThem(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "main.go", "package main")
	commitAll(t, dir, "base")
	name := "a\nb\x1b[31mc"
	nestedRepo(t, dir, name)

	set, err := open(t, dir).Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	assertLeftOut(t, set.LeftOut, domain.LeftOut{Path: name, Reason: domain.LeftOutNestedRepository})
}

// SR-22: only a gitlink-mode entry that is a directory on disk is left
// out; one that is a file, a link to a directory or gone, a deletion, and
// a directory without the gitlink mode stay to be checked.
func TestSplitGitlinks(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "file", "a file")
	write(t, dir, "dir/a.go", "package dir")
	symlinkT(t, filepath.Join(dir, "dir"), filepath.Join(dir, "link"))
	repo := open(t, dir)
	entry := func(p string, kind domain.ChangeKind, mode string) listedEntry {
		return listedEntry{file: domain.ChangedFile{Path: p, Kind: kind}, mode: mode}
	}
	files, gitlinks, err := repo.splitGitlinks([]listedEntry{
		entry("dir", domain.ChangeModified, gitlinkMode),
		entry("file", domain.ChangeModified, gitlinkMode),
		entry("link", domain.ChangeModified, gitlinkMode),
		entry("gone", domain.ChangeModified, gitlinkMode),
		entry("dir", domain.ChangeDeleted, gitlinkMode),
		entry("dir", domain.ChangeModified, "040000"),
	})
	if err != nil {
		t.Fatalf("splitGitlinks: %v", err)
	}
	assertLeftOut(t, gitlinks, domain.LeftOut{Path: "dir", Reason: domain.LeftOutGitlink})
	assertChanges(t, files,
		domain.ChangedFile{Path: "file", Kind: domain.ChangeModified},
		domain.ChangedFile{Path: "link", Kind: domain.ChangeModified},
		domain.ChangedFile{Path: "gone", Kind: domain.ChangeModified},
		domain.ChangedFile{Path: "dir", Kind: domain.ChangeDeleted},
		domain.ChangedFile{Path: "dir", Kind: domain.ChangeModified})

	write(t, dir, "blocked/x", "x")
	if err := os.Chmod(filepath.Join(dir, "blocked"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "blocked"), 0o755) })
	if _, err := os.Lstat(filepath.Join(dir, "blocked", "x")); err == nil {
		t.Skip("running with permissions that ignore a directory's mode")
	}
	if _, _, err := repo.splitGitlinks([]listedEntry{entry("blocked/x", domain.ChangeModified, gitlinkMode)}); err == nil || !strings.Contains(err.Error(), `inspect gitlink "blocked/x"`) {
		t.Fatalf("splitGitlinks: err = %v, want an inspection failure", err)
	}
}

func symlinkT(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

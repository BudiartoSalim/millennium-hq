//go:build unix

package gitrepo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"millennium-code-qc/internal/domain"
)

// lockedT makes dir unreadable to its owner until the test ends.
func lockedT(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("this user reads folders of mode 000 (root?)")
	}
}

// SR-24a, on the real file system: a named pipe, a file, a missing path
// and a folder below one of mode 000 are refused, without waiting on the
// pipe; a link to a folder is followed and accepted.
func TestCheckProjectDirOnTheFileSystem(t *testing.T) {
	dir := resolvedTempDir(t)
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	file := filepath.Join(dir, "file")
	writeFile(t, file, "x")
	locked := filepath.Join(dir, "locked")
	mkdir(t, filepath.Join(locked, "inside"))
	link := filepath.Join(dir, "link")
	symlinkT(t, locked, link)
	if got, err := checkProjectDir(link, hostSyntax, os.Stat); err != nil || got != link {
		t.Fatalf("a link to a folder: %q, %v; want it accepted as named", got, err)
	}
	lockedT(t, locked)
	for _, value := range []string{pipe, file, filepath.Join(dir, "missing"), filepath.Join(locked, "inside")} {
		assertPrompt(t, func() {
			if _, err := checkProjectDir(value, hostSyntax, os.Stat); err == nil {
				t.Errorf("%s: accepted", value)
			}
		})
	}
}

// SR-24a: for a hook, a CLAUDE_PROJECT_DIR that cannot be the project's is
// the session's problem, which blocks every hook; an empty one counts as
// unset.
func TestASessionRefusesAProjectDirThatIsNoFolder(t *testing.T) {
	isolateGit(t)
	dir := elsewhere(t)
	t.Setenv(projectDirVariable, "relative/path")
	if err := findSession(t, dir).Problem(); err == nil || !strings.Contains(err.Error(), "CLAUDE_PROJECT_DIR is \"relative/path\", which is not an absolute path") {
		t.Fatalf("Problem() = %v, want the relative value refused", err)
	}
	t.Setenv(projectDirVariable, "")
	if s := findSession(t, dir); s.Problem() != nil || len(s.ProjectRoots()) != 0 {
		t.Fatalf("an empty CLAUDE_PROJECT_DIR: problem %v, project %q; want it unset", s.Problem(), s.ProjectRoots())
	}
}

// SR-24b: a `.git` of mode 000 above the project's folder, as Claude Code's
// sandbox mounts one above the temporary directory, with no config beside
// it, is nothing: no project, no problem. With the config beside it, it is
// a repository that may be opted in, and is checked.
func TestAnUnreadableGitAboveCountsOnlyWithTheConfig(t *testing.T) {
	isolateGit(t)
	top := resolvedTempDir(t)
	assertInNoRepository(t, top)
	session := filepath.Join(top, "session")
	mkdir(t, session)
	placeholder := filepath.Join(top, ".git")
	mkdir(t, placeholder)
	lockedT(t, placeholder)
	t.Setenv(projectDirVariable, session)
	if s := findSession(t, session); s.Problem() != nil || len(s.ProjectRoots()) != 0 {
		t.Fatalf("a mode-000 .git with no config: problem %v, project %q; want nothing", s.Problem(), s.ProjectRoots())
	}
	write(t, top, domain.ConfigPath, "{}")
	if s := findSession(t, session); s.Problem() != nil || !slices.Equal(s.ProjectRoots(), []string{top}) {
		t.Fatalf("a mode-000 .git beside the config: problem %v, project %q; want %s checked", s.Problem(), s.ProjectRoots(), top)
	}
}

// SR-24b: the same above an enclosing repository's place: an unreadable
// enclosing `.git` counts only when its folder holds the config.
func TestAnUnreadableEnclosingGitCountsOnlyWithTheConfig(t *testing.T) {
	isolateGit(t)
	top := resolvedTempDir(t)
	assertInNoRepository(t, top)
	project := filepath.Join(top, "p")
	mkdir(t, project)
	gitT(t, project, "init", "-q", "-b", "main")
	placeholder := filepath.Join(top, ".git")
	mkdir(t, placeholder)
	lockedT(t, placeholder)
	t.Setenv(projectDirVariable, project)
	if roots := findSession(t, project).ProjectRoots(); !slices.Equal(roots, []string{project}) {
		t.Fatalf("project %q, want %s alone", roots, project)
	}
	write(t, top, domain.ConfigPath, "{}")
	if roots := findSession(t, project).ProjectRoots(); !slices.Equal(roots, []string{project, top}) {
		t.Fatalf("project %q, want %s then %s", roots, project, top)
	}
}

// SR-24c: unlike SR-17, a record that cannot be read never lets a
// worktree take the project's place: a `gitdir` of mode 000, a record that
// is a link to the real one, and a records folder that cannot be listed.
func TestAnUnreadableRecordNeverMakesAWorktreeSwappable(t *testing.T) {
	project, linked, _ := worktreeRepo(t)
	t.Setenv(projectDirVariable, project)
	records := filepath.Join(project, ".git", "worktrees")
	gitdir := filepath.Join(records, "agent", "gitdir")
	if err := os.Chmod(gitdir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(gitdir, 0o644) })
	if findSession(t, linked).Swappable() {
		t.Fatalf("a record whose gitdir has mode 000 is swappable")
	}
	if err := os.Chmod(gitdir, 0o644); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(resolvedTempDir(t), "agent")
	if err := os.Rename(filepath.Join(records, "agent"), moved); err != nil {
		t.Fatal(err)
	}
	symlinkT(t, moved, filepath.Join(records, "agent"))
	if findSession(t, linked).Swappable() {
		t.Fatalf("a record that is a link is swappable")
	}
}

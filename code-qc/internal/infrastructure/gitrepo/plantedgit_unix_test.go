//go:build unix

package gitrepo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"millennium-code-qc/internal/application/port"
)

// plantGit writes a git in dir that leaves a marker, puts dir first on PATH
// and returns the markers.
func plantGit(t *testing.T, dir string) markers {
	t.Helper()
	m := newMarkers(t)
	mkdir(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\n"+m.command("planted-git", "exit 1")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return m
}

// A git planted in the repository and first on PATH, as a virtualenv or npx
// puts it, is never run, not even by the first call, which finds the
// repository: the next git on PATH is (AC-7, SR-1). This holds from every
// cwd, one outside the repository included.
func TestOpenNeverRunsAPlantedGit(t *testing.T) {
	outside := elsewhere(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(outside))
	main, linked, _ := worktreeRepo(t)
	far := filepath.Join(resolvedTempDir(t), "far")
	gitT(t, main, "worktree", "add", "-q", "-b", "far", far)
	tests := []struct {
		name, planted, cwd, projectDir string
		want                           error
	}{
		{name: "in the main checkout", planted: main, cwd: main},
		{name: "in the main checkout, from a worktree below it", planted: main, cwd: linked},
		{name: "in the main checkout, from a worktree elsewhere", planted: main, cwd: far},
		{name: "in another worktree", planted: far, cwd: main},
		{name: "with the cwd outside the repository", planted: main, cwd: outside, projectDir: main, want: ErrNotRepository},
		{name: "with the session started in /", planted: main, cwd: main, projectDir: "/"},
		{name: "with the session started in /, from a worktree", planted: main, cwd: linked, projectDir: "/"},
		{name: "in a session's folder that is no repository", planted: outside, cwd: main, projectDir: outside},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(projectDirVariable, tt.projectDir)
			m := plantGit(t, filepath.Join(tt.planted, ".venv", "bin"))
			if err := openAndDiff(t, tt.cwd); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want the real git's answer, %v", err, tt.want)
			}
			m.assertNone(t)
		})
	}
}

// A session started in the root of the file system, as in many containers,
// blocks nothing: git is found and answers, in a repository and outside any
// (SR-1).
func TestOpenWithTheSessionStartedInTheRoot(t *testing.T) {
	outside := elsewhere(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(outside))
	main, _, _ := worktreeRepo(t)
	t.Setenv(projectDirVariable, "/")
	if err := openAndDiff(t, outside); !errors.Is(err, ErrNotRepository) {
		t.Errorf("outside any repository: err = %v, want ErrNotRepository", err)
	}
	if err := openAndDiff(t, main); err != nil {
		t.Errorf("in a repository: %v", err)
	}
}

// Nor does a root that is git's own answer count, while the repository's
// main checkout still does (SR-1). Git's answer is never the root: with no
// `.git` around the cwd, the root is where git ran, and the repository is
// one git takes from the environment (SR-23d, U-26).
func TestOpenDoesNotCountARootGitAnswers(t *testing.T) {
	outside := elsewhere(t)
	main, _, _ := worktreeRepo(t)
	t.Setenv("GIT_DIR", filepath.Join(main, ".git"))
	t.Setenv("GIT_WORK_TREE", "/")
	repo := open(t, outside)
	if repo.Root() != outside || !errors.Is(repo.Supported(), port.ErrMovedRepository) {
		t.Fatalf("git answered /: Root() = %s, Supported() = %v; want %s, and the repository reported as taken from elsewhere", repo.Root(), repo.Supported(), outside)
	}
	if err := repo.Tools().Check(outside); err != nil {
		t.Errorf("Check(%s) = %v", outside, err)
	}
	if err := repo.Tools().Check(main); !errorMatches(err, "where agents can write") {
		t.Errorf("Check(%s) = %v; want it refused", main, err)
	}
}

// With a session started in the home folder and the only git below it, as
// Homebrew and Nix install it, or with no git at all, a directory outside
// any repository is reported as that, so its hooks pass. One in a
// repository, or of which that cannot be told, still blocks (SR-1).
func TestOpenWithNoGitToTrust(t *testing.T) {
	home := elsewhere(t)
	plain, repo, closed := filepath.Join(home, "plain"), filepath.Join(home, "code", "repo"), filepath.Join(home, "closed")
	mkdir(t, plain)
	mkdir(t, filepath.Join(repo, "sub"))
	gitT(t, repo, "init", "-q")
	mkdir(t, filepath.Join(closed, "sub"))
	bin := filepath.Join(home, ".linuxbrew", "bin")
	m := plantGit(t, bin)
	t.Setenv(projectDirVariable, home)
	for _, path := range []string{bin, t.TempDir()} {
		t.Setenv("PATH", path)
		for _, dir := range []string{plain, filepath.Join(plain, "gone"), home} {
			if _, err := Open(t.Context(), dir); !errors.Is(err, ErrNotRepository) {
				t.Errorf("PATH=%s, outside any repository: Open(%s) = %v, want ErrNotRepository", path, dir, err)
			}
		}
		for _, dir := range []string{repo, filepath.Join(repo, "sub")} {
			_, err := Open(t.Context(), dir)
			assertErrorSays(t, err, "git, which the engine needs to find the repository, cannot be run")
		}
	}
	m.assertNone(t)
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	if _, err := os.Lstat(filepath.Join(closed, "sub")); err == nil {
		t.Skip("this user may look into any folder")
	}
	_, err := Open(t.Context(), filepath.Join(closed, "sub"))
	assertErrorSays(t, err, "git, which the engine needs to find the repository, cannot be run")
}

// With GIT_DIR or GIT_WORK_TREE set, git would find a repository though no
// `.git` entry lies around the cwd: without a git to trust, that cannot be
// told apart from outside any repository, so the hook blocks.
func TestOpenWithNoGitToTrustAndARepositoryNamedInTheEnvironment(t *testing.T) {
	outside := elsewhere(t)
	main, _, _ := worktreeRepo(t)
	mkdir(t, filepath.Join(main, ".millennium"))
	writeFile(t, filepath.Join(main, ".millennium", "config.json"), `{"version": 1, "languages": ["shell"]}`)
	t.Setenv("PATH", t.TempDir())
	for _, variable := range []struct{ name, value string }{
		{"GIT_DIR", filepath.Join(main, ".git")},
		{"GIT_WORK_TREE", main},
	} {
		t.Run(variable.name, func(t *testing.T) {
			t.Setenv(variable.name, variable.value)
			_, err := Open(t.Context(), outside)
			assertErrorSays(t, err, "git, which the engine needs to find the repository, cannot be run")
			if errors.Is(err, ErrNotRepository) {
				t.Fatalf("err = %v passes for a directory outside any repository", err)
			}
		})
	}
}

// openAndDiff opens the repository around cwd and lists its changes.
func openAndDiff(t *testing.T, cwd string) error {
	t.Helper()
	repo, err := Open(t.Context(), cwd)
	if err != nil {
		return err
	}
	_, err = repo.Changes(t.Context(), "")
	return err
}

// With the engine's own working directory in the repository, and nothing
// else to go by, a planted git is known for one too.
func TestOpenKnowsAPlantedGitByItsOwnDirectory(t *testing.T) {
	outside := elsewhere(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(outside))
	main, _, _ := worktreeRepo(t)
	m := plantGit(t, filepath.Join(main, ".venv", "bin"))
	t.Chdir(main)
	if _, err := Open(t.Context(), outside); !errors.Is(err, ErrNotRepository) {
		t.Fatalf("Open = %v, want the real git's answer, ErrNotRepository", err)
	}
	m.assertNone(t)
}

// When the repository holds the only git on PATH, the engine runs none: the
// error, which blocks every hook, says where that one is, why it is not
// used and what to do (AC-8). It never passes for "not a repository".
func TestOpenExplainsTheOnlyGitItMayNotRun(t *testing.T) {
	elsewhere(t)
	main, _, _ := worktreeRepo(t)
	bin := filepath.Join(main, ".venv", "bin")
	m := plantGit(t, bin)
	t.Setenv("PATH", bin)
	_, err := Open(t.Context(), main)
	assertErrorSays(t, err, filepath.Join(bin, "git"), strconv.Quote(main)+", where agents can write", "install git outside the repository")
	if errors.Is(err, ErrNotRepository) || errors.Is(err, ErrNoDirectory) {
		t.Fatalf("err = %v passes for a directory without a repository", err)
	}
	m.assertNone(t)
	t.Setenv("PATH", t.TempDir())
	if _, err := Open(t.Context(), main); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("no git at all: err = %v", err)
	}
}

// Git is started by its absolute path, with a PATH of the folders agents
// cannot write, where it finds the programs it starts (SR-3).
func TestGitGetsOnlyTrustedFolders(t *testing.T) {
	elsewhere(t)
	main, _, _ := worktreeRepo(t)
	bin := filepath.Join(main, ".venv", "bin")
	plantGit(t, bin)
	cmd, err := open(t, main).pinned().command(t.Context(), []string{"version"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, kv := range cmd.Env {
		if path, ok := strings.CutPrefix(kv, "PATH="); ok {
			found = true
			if strings.Contains(path, bin) {
				t.Errorf("git's PATH holds %s: %s", bin, path)
			}
		}
	}
	if !found || !filepath.IsAbs(cmd.Path) {
		t.Fatalf("git is %q with PATH set: %v", cmd.Path, found)
	}
}

// A named pipe in place of one of the files that lead to the repository
// holds nothing up, and the folder it lies in still counts (SR-1).
func TestSessionFoldersNeverWaitOnAPipe(t *testing.T) {
	elsewhere(t)
	main, common, linked, gone := worktreeRepoIn(t, dotGit)
	replace := func(p string) {
		t.Helper()
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		makeFifo(t, p)
	}
	check := func(cwd string, want ...string) {
		t.Helper()
		var paths []string
		assertPrompt(t, func() { paths = sessionPaths(t, cwd) })
		assertSameSet(t, paths, want)
	}
	replace(recordFile(common, "gone", "gitdir"))
	check(main, main, linked)
	writeGone := filepath.Join(gone, ".git") + "\n"
	if err := os.Remove(recordFile(common, "gone", "gitdir")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, recordFile(common, "gone", "gitdir"), writeGone)
	replace(recordFile(common, "agent", "commondir"))
	check(linked, linked)
	replace(filepath.Join(linked, ".git"))
	check(linked, linked)
}

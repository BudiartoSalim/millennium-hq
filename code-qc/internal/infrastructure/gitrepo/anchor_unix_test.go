//go:build unix

package gitrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitShim is what a recording git does besides recording: run the real
// git, or first refuse --path-format and claim 2.30, as a git older than
// 2.31 does.
type gitShim string

const (
	currentGit gitShim = ""
	olderGit   gitShim = "for a; do case \"$a\" in --path-format=*) echo \"error: unknown option '${a#--}'\" >&2; exit 129;; version) echo 'git version 2.30.9'; exit 0;; esac; done\n"
)

// recordingGit puts a git first on PATH that writes where it runs, its
// arguments and GIT_WORK_TREE to a log, one call a line, then does as shim
// says. It returns the log.
func recordingGit(t *testing.T, shim gitShim) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := resolvedTempDir(t)
	log := filepath.Join(resolvedTempDir(t), "calls")
	script := "#!/bin/sh\necho \"cwd=$PWD work=$GIT_WORK_TREE args=$*\" >> '" + log + "'\n" + string(shim) + "exec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// recordedCalls is what the recording git wrote to log.
func recordedCalls(t *testing.T, log string) string {
	t.Helper()
	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return string(calls)
}

// H-6, SR-23, SR-23d: core.worktree naming a system folder, here one that
// holds a tool, neither refuses that tool, as git's answer would make the
// folder one agents can write, nor makes any git call run there, on both
// git paths: the root is the folder the engine found, given as the working
// tree on every call after the first.
func TestNoGitCallRunsWhereCoreWorktreePoints(t *testing.T) {
	for name, shim := range map[string]gitShim{"git 2.31 or later": currentGit, "an older git": olderGit} {
		t.Run(name, func(t *testing.T) {
			real, system := committedRepo(t), resolvedTempDir(t)
			tool := filepath.Join(system, "tool")
			writeFile(t, tool, "#!/bin/sh\n")
			gitT(t, real, "config", "core.worktree", system)
			log := recordingGit(t, shim)
			repo := open(t, real)
			if _, err := repo.Tracked(t.Context(), "HEAD", "a.txt"); err != nil {
				t.Fatal(err)
			}
			assertMoved(t, repo, "core.worktree", quote(system))
			if err := repo.Tools().Check(tool); err != nil {
				t.Errorf("a tool in the folder core.worktree names is refused: %v", err)
			}
			assertNoCallIn(t, recordedCalls(t, log), system)
			if calls := recordedCalls(t, log); shim == olderGit && !strings.Contains(calls, "work="+real+" args=") {
				t.Fatalf("the older git's second call did not name %s as the working tree:\n%s", real, calls)
			}
		})
	}
}

// assertNoCallIn fails if any of the recorded git calls ran in dir, was
// pointed there with -C, or had it as the working tree.
func assertNoCallIn(t *testing.T, calls, dir string) {
	t.Helper()
	for _, ranThere := range []string{"cwd=" + dir, "-C " + dir, "work=" + dir} {
		if strings.Contains(calls, ranThere) {
			t.Fatalf("a git call ran in %s:\n%s", dir, calls)
		}
	}
}

// SR-23f: setups where git finds the same folder by another spelling
// pass: `.git` a link to the git directory, a working directory reached
// through a link to the checkout, and core.worktree naming the checkout
// through a link.
func TestOpenPassesTheSameFolderSpelledOtherwise(t *testing.T) {
	isolateGit(t)
	linkedGit := resolvedTempDir(t)
	gitDir := filepath.Join(resolvedTempDir(t), "real.git")
	gitT(t, linkedGit, "init", "-q", "-b", "main", "--separate-git-dir", gitDir)
	if err := os.Remove(filepath.Join(linkedGit, ".git")); err != nil {
		t.Fatal(err)
	}
	symlinkT(t, gitDir, filepath.Join(linkedGit, ".git"))
	write(t, linkedGit, "a.txt", "a")
	commitAll(t, linkedGit, "base")

	checkout := committedRepo(t)
	through := filepath.Join(resolvedTempDir(t), "through")
	symlinkT(t, checkout, through)
	viaLink := committedRepo(t)
	alias := filepath.Join(resolvedTempDir(t), "alias")
	symlinkT(t, viaLink, alias)
	gitT(t, viaLink, "config", "core.worktree", alias)

	for dir, root := range map[string]string{linkedGit: linkedGit, through: checkout, viaLink: viaLink} {
		repo := open(t, dir)
		if err := repo.Supported(); err != nil || repo.Root() != root {
			t.Errorf("Open(%s): root %s, Supported() = %v; want %s", dir, repo.Root(), err, root)
		}
	}
}

// SR-24: a link inside the project to a repository elsewhere does not lead
// out of the project: from there, the project's repository is checked.
func TestOpenAnchorsOnTheProjectThroughALink(t *testing.T) {
	project, other := committedRepo(t), committedRepo(t)
	symlinkT(t, other, filepath.Join(project, "elsewhere"))
	t.Setenv(projectDirVariable, project)
	if root := open(t, filepath.Join(project, "elsewhere")).Root(); root != project {
		t.Fatalf("Root() = %s, want the project's, %s", root, project)
	}
}

// SR-23f: on a file system that ignores letter case (macOS, Windows), a
// working directory spelled in another case is the same folder.
func TestOpenPassesAWorkingDirectoryInAnotherCase(t *testing.T) {
	isolateGit(t)
	root := filepath.Join(resolvedTempDir(t), "Checkout")
	mkdir(t, root)
	gitT(t, root, "init", "-q", "-b", "main")
	other := filepath.Join(filepath.Dir(root), "CHECKOUT")
	if _, err := os.Stat(other); err != nil {
		t.Skipf("this file system tells letter case apart (%v); CI on macOS and Windows runs this", err)
	}
	if err := open(t, other).Supported(); err != nil {
		t.Fatalf("Open(%s): %v; want it passed", other, err)
	}
}

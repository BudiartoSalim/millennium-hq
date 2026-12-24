package gitrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// A worktree record whose path goes through a per-process path, such as
// /proc/self/root, makes no folder count: the engine would follow it in its
// own process, where /proc/self/root/<sys> is <sys>, so git there would be
// refused and every hook blocked; so does one through a link to it (SR-20,
// CR-4r2).
func TestAForgedRecordThroughProcSelfRootMakesNoFolderCount(t *testing.T) {
	elsewhere(t)
	main, common, linked, gone := worktreeRepoIn(t, dotGit)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	sys := resolvedTempDir(t)
	symlinkOrSkip(t, git, filepath.Join(sys, "git"))
	via := filepath.Join(resolvedTempDir(t), "via")
	symlinkOrSkip(t, "/proc/self/root", via)
	for _, through := range []string{"/proc/self/root", "/proc/thread-self/root", "/proc/" + strconv.Itoa(os.Getpid()) + "/root", via} {
		t.Run(through, func(t *testing.T) {
			if _, err := os.Stat(filepath.Join(through, sys)); err != nil {
				t.Skipf("%s does not lead to %s here: %v", through, sys, err)
			}
			mkdir(t, filepath.Join(common, "worktrees", "forged"))
			t.Cleanup(func() { removeAll(t, filepath.Join(common, "worktrees", "forged")) })
			writeFile(t, recordFile(common, "forged", "gitdir"), through+filepath.Join(sys, ".git")+"\n")
			t.Setenv("PATH", sys)
			repo, err := Open(t.Context(), main)
			if err != nil {
				t.Fatalf("Open with the only git in %s: %v", sys, err)
			}
			if got, err := repo.Tools().Find("git"); err != nil || got != filepath.Join(sys, "git") {
				t.Fatalf("Find(git) = %q, %v; want the one in %s", got, err, sys)
			}
			assertSameSet(t, sessionPaths(t, main), []string{main, linked, gone})
		})
	}
}

// A gitfile whose path goes through a per-process path names no record,
// though the engine's own process would follow it there, nor does a
// worktree count whose `.git` is reached through one (SR-20).
func TestAGitfileThroughProcSelfNamesNothing(t *testing.T) {
	if _, err := os.Stat("/proc/self/cwd"); err != nil {
		t.Skipf("no /proc/self here: %v", err)
	}
	elsewhere(t)
	main, common, _, _ := worktreeRepoIn(t, dotGit)
	w, record := farWorktree(t, main, common)
	t.Chdir(filepath.Dir(record))
	through := "/proc/self/cwd/" + filepath.Base(record)
	if namesRecord(newOSFiles(), through, record) {
		t.Errorf("%s names %s", through, record)
	}
	for name, gitfile := range map[string]func(t *testing.T){
		"naming its record through /proc/self": func(t *testing.T) { setGitfile(t, w, "gitdir: "+through+"\n") },
		"a link through /proc/self": func(t *testing.T) {
			target := filepath.Join(resolvedTempDir(t), "gitfile")
			writeFile(t, target, "gitdir: "+record+"\n")
			relink(t, "/proc/self/root"+target, filepath.Join(w, ".git"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			gitfile(t)
			assertCounts(t, main, w, false)
		})
	}
}

// A `commondir` whose path goes through a per-process path makes no folder
// count but the worktree it lies in, though it names a repository (SR-20).
func TestACommondirThroughProcSelfMakesNoFolderCount(t *testing.T) {
	elsewhere(t)
	_, common, _, _ := worktreeRepoIn(t, dotGit)
	if _, err := os.Stat("/proc/self/root" + common); err != nil {
		t.Skipf("/proc/self/root does not lead to %s here: %v", common, err)
	}
	wt := resolvedTempDir(t)
	gitDir := filepath.Join(wt, "gd")
	mkdir(t, gitDir)
	writeFile(t, filepath.Join(wt, ".git"), "gitdir: "+gitDir+"\n")
	writeFile(t, filepath.Join(gitDir, "commondir"), "/proc/self/root"+common+"\n")
	assertSameSet(t, sessionPaths(t, wt), []string{wt})
}

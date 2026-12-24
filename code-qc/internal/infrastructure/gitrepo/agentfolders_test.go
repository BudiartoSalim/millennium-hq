package gitrepo

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath"
)

// elsewhere is a directory in no repository, resolved, with the engine's
// own working directory moved there and no project directory set, so a test
// decides alone what the session's folders are.
func elsewhere(t *testing.T) string {
	t.Helper()
	dir := resolvedTempDir(t)
	assertInNoRepository(t, dir)
	t.Chdir(dir)
	t.Setenv(projectDirVariable, "")
	return dir
}

// assertInNoRepository fails, saying why, when a folder above dir, outside
// the test's own folders, has a `.git` entry of any kind: the engine counts
// that folder as one agents can write, rightly, and the tests that need a
// directory in no repository cannot show anything there. A sandbox can
// put such an entry, a device, in the temporary directory's parents while
// other commands run.
func assertInNoRepository(t *testing.T, dir string) {
	t.Helper()
	for p := filepath.Dir(dir); ; p = filepath.Dir(p) {
		if info, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
			t.Fatalf("%s has a .git entry (%s), so %s is in a repository the environment made, not in none as this test needs; run the tests where no parent of the temporary directory has one", p, info.Mode().Type(), dir)
		}
		if filepath.Dir(p) == p {
			return
		}
	}
}

// sessionFolders are the folders agents can write in a session in dir, as
// a command finds them.
func sessionFolders(files *osFiles, dir string) (*agentFolders, error) {
	s, err := newSession(files, dir, forCommand)
	if err != nil {
		return nil, err
	}
	return s.folders, nil
}

// sessionPaths are the folders agents can write around dir, each once.
func sessionPaths(t *testing.T, dir string) []string {
	t.Helper()
	folders, err := sessionFolders(newOSFiles(), dir)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	seen := map[string]bool{}
	for _, p := range folders.known() {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	return paths
}

// Without running a program, the engine knows every working tree of the
// repository around the event's cwd, wherever in it that is: the main
// checkout, worktrees below it and elsewhere, ones whose directory is gone
// included (SR-1).
func TestSessionFoldersAreEveryWorktreeAroundTheCwd(t *testing.T) {
	outside := elsewhere(t)
	main, linked, gone := worktreeRepo(t)
	far := filepath.Join(resolvedTempDir(t), "far")
	gitT(t, main, "worktree", "add", "-q", "-b", "far", far)
	mkdir(t, filepath.Join(main, "sub", "deeper"))
	want := []string{main, linked, gone, far}
	for name, cwd := range map[string]string{
		"the main checkout":           main,
		"a directory below it":        filepath.Join(main, "sub", "deeper"),
		"the git directory":           filepath.Join(main, ".git", "hooks"),
		"a worktree below it":         linked,
		"a linked worktree elsewhere": far,
		"a worktree that was removed": filepath.Join(gone, "sub"),
	} {
		t.Run(name, func(t *testing.T) { assertSameSet(t, sessionPaths(t, cwd), want) })
	}
	through := filepath.Join(outside, "through")
	symlinkOrSkip(t, filepath.Join(main, "sub"), through)
	assertSameSet(t, sessionPaths(t, filepath.Join(through, "deeper")), want)
}

// The engine's own working directory and CLAUDE_PROJECT_DIR tell where the
// agent writes when the event's cwd does not; the project directory counts
// itself, in a repository or not, and only when it is absolute (SR-1).
func TestSessionFoldersWithTheCwdOutsideTheRepository(t *testing.T) {
	outside := elsewhere(t)
	main, linked, gone := worktreeRepo(t)
	sub, plain := filepath.Join(main, "sub"), resolvedTempDir(t)
	mkdir(t, sub)
	assertSameSet(t, sessionPaths(t, outside), nil)

	t.Setenv(projectDirVariable, sub)
	assertSameSet(t, sessionPaths(t, outside), []string{sub, main, linked, gone})
	t.Setenv(projectDirVariable, plain)
	assertSameSet(t, sessionPaths(t, outside), []string{plain})
	t.Setenv(projectDirVariable, "relative")
	assertSameSet(t, sessionPaths(t, outside), nil)

	t.Chdir(sub)
	assertSameSet(t, sessionPaths(t, outside), []string{main, linked, gone})
}

// A `.git` file an agent points at another repository hides nothing: the
// worktree it lies in counts all the same, and so does the repository the
// session started in. Nor does one that leads nowhere.
func TestSessionFoldersWithARepointedGitFile(t *testing.T) {
	elsewhere(t)
	main, linked, gone := worktreeRepo(t)
	decoy, decoyLinked, decoyGone := worktreeRepo(t)
	t.Setenv(projectDirVariable, main)
	for name, content := range map[string]string{
		"another repository": "gitdir: " + filepath.Join(decoy, ".git") + "\n",
		"nowhere":            "gitdir: ../nowhere\n",
		"not a git file":     "x",
	} {
		t.Run(name, func(t *testing.T) {
			writeFile(t, filepath.Join(linked, ".git"), content)
			want := []string{main, linked, gone}
			if name == "another repository" {
				want = append(want, decoy, decoyLinked, decoyGone)
			}
			assertSameSet(t, sessionPaths(t, linked), want)
		})
	}
}

// With the git directory kept elsewhere, git names no main checkout for it:
// the checkout counts as the folder around the cwd, its worktrees as
// records. From a linked worktree the main checkout is not known, so a
// removed worktree there, whose gitfile went with it, does not count
// (SR-17); it holds no tool either.
func TestSessionFoldersWithASeparateGitDirectory(t *testing.T) {
	elsewhere(t)
	main, _, linked, gone := worktreeRepoIn(t, separateGitDir)
	assertSameSet(t, sessionPaths(t, main), []string{main, linked, gone})
	assertSameSet(t, sessionPaths(t, linked), []string{linked})
}

// Git writes relative paths into a linked worktree's `.git` file and record
// with worktree.useRelativePaths (git 2.48); they are read from where they
// lie.
func TestSessionFoldersWithRelativeGitFiles(t *testing.T) {
	elsewhere(t)
	main, common, linked, gone := worktreeRepoIn(t, dotGit)
	writeFile(t, filepath.Join(linked, ".git"), "gitdir: ../../../.git/worktrees/agent\n")
	writeFile(t, recordFile(common, "agent", "gitdir"), "../../../.claude/worktrees/agent/.git\n")
	assertSameSet(t, sessionPaths(t, linked), []string{main, linked, gone})
}

// A worktree record that cannot be read is skipped, not the others; the
// guard's own listing still refuses it (SR-1).
func TestSessionFoldersSkipAnUnreadableRecord(t *testing.T) {
	elsewhere(t)
	main, common, linked, gone := worktreeRepoIn(t, dotGit)
	writeFile(t, recordFile(common, "gone", "gitdir"), "/x\x00/y/.git\n")
	assertSameSet(t, sessionPaths(t, main), []string{main, linked})
	writeFile(t, recordFile(common, "gone", "gitdir"), filepath.Join(gone, ".git")+"\n")
	if err := os.RemoveAll(filepath.Join(common, "worktrees")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(common, "worktrees"), "not a directory")
	assertSameSet(t, sessionPaths(t, main), []string{main})
}

// Git's answer adds what the files did not tell, such as a repository that
// GIT_DIR and GIT_WORK_TREE name, before any other tool is looked up
// (SR-1).
func TestOpenAddsTheRepositoryGitFinds(t *testing.T) {
	outside := elsewhere(t)
	main, linked, _ := worktreeRepo(t)
	t.Setenv("GIT_DIR", filepath.Join(main, ".git"))
	t.Setenv("GIT_WORK_TREE", main)
	tools := open(t, outside).Tools()
	for _, dir := range []string{main, linked, filepath.Join(main, ".venv", "bin")} {
		if err := tools.Check(dir); !errorMatches(err, "where agents can write") {
			t.Errorf("Check(%s) = %v; want it refused", dir, err)
		}
	}
	if err := tools.Check(outside); err != nil {
		t.Errorf("Check(%s) = %v", outside, err)
	}
}

// Trail names each directory a path goes through, a link's own folder and
// those of its target included, and ends with enter's error.
func TestTrailNamesEachDirectoryOnTheWay(t *testing.T) {
	root := resolvedTempDir(t)
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	mkdir(t, a)
	mkdir(t, filepath.Join(b, "sub"))
	writeFile(t, filepath.Join(b, "file"), "")
	symlinkOrSkip(t, filepath.Join("..", "b", "sub"), filepath.Join(a, "link"))
	entered := map[string]bool{}
	note := func(dir string, _ fs.FileInfo) error { entered[dir] = true; return nil }
	if err := NewResolver().Trail(filepath.Join(a, "link")+string(filepath.Separator)+filepath.Join("..", "file"), note); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.VolumeName(root) + string(filepath.Separator), root, a, b, filepath.Join(b, "sub")} {
		if !entered[dir] {
			t.Errorf("Trail did not name %s", dir)
		}
	}
	if entered[filepath.Join(b, "file")] {
		t.Error("Trail named a file as a directory")
	}
	if err := NewResolver().Trail(filepath.Join(root, "missing", "x"), note); err != nil {
		t.Errorf("a path that does not exist: %v", err)
	}
	if err := NewResolver().Trail("relative", note); !errorMatches(err, "not an absolute path") {
		t.Errorf("a relative path: %v", err)
	}
	if err := NewResolver().Trail(a, func(dir string, _ fs.FileInfo) error {
		if dir == root {
			return os.ErrPermission
		}
		return nil
	}); err != os.ErrPermission {
		t.Errorf("enter's error: %v", err)
	}
}

// One Resolver follows paths from several goroutines at once, as toolpath
// checks PATH folders, as it does them one at a time.
func TestTrailFromSeveralGoroutines(t *testing.T) {
	root := resolvedTempDir(t)
	var paths []string
	for i := range 3 * toolpath.MaxInFlight {
		dir := filepath.Join(root, fmt.Sprintf("d%d", i%4), fmt.Sprintf("e%d", i))
		mkdir(t, dir)
		paths = append(paths, dir)
	}
	symlinkOrSkip(t, filepath.Join(root, "d0"), filepath.Join(root, "link"))
	paths = append(paths, filepath.Join(root, "link", "e0"))
	trail := func(r *Resolver, p string) []string {
		var dirs []string
		if err := r.Trail(p, func(dir string, _ fs.FileInfo) error { dirs = append(dirs, dir); return nil }); err != nil {
			t.Errorf("Trail(%s): %v", p, err)
		}
		return dirs
	}
	shared := NewResolver()
	got := make([][]string, len(paths))
	toolpath.EachInParallel(len(paths), func(i int) { got[i] = trail(shared, paths[i]) })
	for i, p := range paths {
		if want := trail(NewResolver(), p); !slices.Equal(got[i], want) {
			t.Errorf("Trail(%s) at once with others named %q; alone %q", p, got[i], want)
		}
	}
}

// With more worktrees than are read at once, every one of them, the main
// checkout and CLAUDE_PROJECT_DIR stay folders agents can write, whichever
// worktree the hook starts in, and a folder outside does not (SR-1, SR-2).
// An unreadable record drops only itself.
func TestOpenRefusesEveryWorktreeOfMany(t *testing.T) {
	outside := elsewhere(t)
	main, common, linked, _ := worktreeRepoIn(t, dotGit)
	far := resolvedTempDir(t)
	worktrees := []string{linked}
	for i := range 2*toolpath.MaxInFlight + 3 {
		w := filepath.Join(main, ".claude", "worktrees", fmt.Sprintf("w%d", i))
		if i%2 == 1 {
			w = filepath.Join(far, fmt.Sprintf("w%d", i))
		}
		gitT(t, main, "worktree", "add", "-q", "--detach", w)
		worktrees = append(worktrees, w)
	}
	writeFile(t, recordFile(common, "w0", "gitdir"), "/x\x00/y/.git\n")
	project := resolvedTempDir(t)
	t.Setenv(projectDirVariable, project)
	refused := append([]string{main, project, linked}, worktrees[2:]...)
	for _, from := range []string{main, worktrees[len(worktrees)-1]} {
		tools := open(t, from).Tools()
		for _, dir := range refused {
			if err := tools.Check(filepath.Join(dir, "bin")); !errorMatches(err, "where agents can write") {
				t.Errorf("from %s, Check(%s) = %v; want it refused", from, filepath.Join(dir, "bin"), err)
			}
		}
		if err := tools.Check(outside); err != nil {
			t.Errorf("from %s, Check(%s) = %v", from, outside, err)
		}
	}
}

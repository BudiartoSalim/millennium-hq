package gitrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

// findSession is the session of a hook run in dir.
func findSession(t *testing.T, dir string) *Session {
	t.Helper()
	s, err := FindSession(dir)
	if err != nil {
		t.Fatalf("FindSession(%s): %v", dir, err)
	}
	return s
}

// openProject opens the session's project repository i.
func openProject(t *testing.T, s *Session, i int) *Repository {
	t.Helper()
	repo, err := s.OpenProject(t.Context(), i)
	if err != nil {
		t.Fatalf("OpenProject(%d): %v", i, err)
	}
	return repo
}

// T17, CR-1, SEC-2, SR-24 (U-28): wherever the working directory is, the
// project CLAUDE_PROJECT_DIR lies in is the session's first repository, and
// the working directory's own repository is one more whenever it is
// another, by identity: a repository the agent made inside the project, one
// whose git directory it put in the project's `.git/modules` (which is no
// submodule: no submodule test decides it), a real submodule, a linked
// worktree, a repository outside the project. Inside the project, and
// without the variable, there is one repository only.
func TestASessionChecksTheProjectWhereverTheAgentWorks(t *testing.T) {
	project, linked, _ := worktreeRepo(t)
	nested := filepath.Join(project, "nested")
	mkdir(t, filepath.Join(nested, "deep"))
	mkdir(t, filepath.Join(project, "src"))
	gitT(t, nested, "init", "-q", "-b", "main")
	forged := filepath.Join(project, "n")
	mkdir(t, filepath.Join(project, ".git", "modules"))
	gitT(t, project, "init", "-q", "-b", "main", "--separate-git-dir", filepath.Join(project, ".git", "modules", "n"), forged)
	sub := submoduleIn(t, project, "sub")
	outside := committedRepo(t)
	tests := []struct {
		name, projectDir, cwd, own string
		project                    []string
		outsideTheProject          bool
	}{
		{"a nested repository", project, nested, nested, []string{project}, true},
		{"below a nested repository", project, filepath.Join(nested, "deep"), nested, []string{project}, true},
		{"the session started in a subfolder", filepath.Join(project, "src"), nested, nested, []string{project}, true},
		{"a git directory under the project's modules", project, forged, forged, []string{project}, true},
		{"a submodule", project, sub, sub, []string{project}, true},
		{"a linked worktree", project, linked, linked, []string{project}, true},
		{"a repository outside the project", project, outside, outside, []string{project}, true},
		{"inside the project", project, filepath.Join(project, "src"), "", []string{project}, false},
		{"without CLAUDE_PROJECT_DIR, the cwd is the project's folder", "", nested, "", []string{nested, project}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(projectDirVariable, tt.projectDir)
			s := findSession(t, tt.cwd)
			if s.Problem() != nil || !slices.Equal(s.ProjectRoots(), tt.project) || s.OwnRepository() != (tt.own != "") || s.Outside() != tt.outsideTheProject {
				t.Fatalf("problem %v, project %q, own repository %v, outside %v; want project %q, own %q, outside %v",
					s.Problem(), s.ProjectRoots(), s.OwnRepository(), s.Outside(), tt.project, tt.own, tt.outsideTheProject)
			}
			assertOpens(t, s, tt.cwd, tt.project, tt.own)
		})
	}
}

// assertOpens fails unless each of the session's project repositories
// opens at its root in project, and its own one, when own is not "", at
// own, each a repository the engine can check.
func assertOpens(t *testing.T, s *Session, cwd string, project []string, own string) {
	t.Helper()
	for i, root := range project {
		if repo := openProject(t, s, i); repo.Root() != root || repo.Supported() != nil {
			t.Fatalf("project %d: root %s, Supported() = %v; want %s", i, repo.Root(), repo.Supported(), root)
		}
	}
	if own == "" {
		return
	}
	repo, err := s.OpenOwn(t.Context(), cwd)
	if err != nil || repo.Root() != own || repo.Supported() != nil {
		t.Fatalf("OpenOwn(%s) = %v; want the repository at %s", cwd, err, own)
	}
}

// SR-24e: a command acts on the repository of its own folder only, whatever
// CLAUDE_PROJECT_DIR names; the variable only adds folders agents can
// write.
func TestOpenIsTheRepositoryOfTheFolderOnly(t *testing.T) {
	project, other := committedRepo(t), committedRepo(t)
	t.Setenv(projectDirVariable, project)
	if root := open(t, other).Root(); root != other {
		t.Fatalf("Open(%s) with CLAUDE_PROJECT_DIR=%s: root %s, want %s", other, project, root, other)
	}
	if !slices.Contains(sessionPaths(t, other), project) {
		t.Fatalf("the project is not among the folders agents can write: %q", sessionPaths(t, other))
	}
}

// SR-23, SR-24 (T12, CR-3): a nested repository whose core.worktree names
// the project, worked in from inside it: the project is checked as itself,
// and the nested repository is reported as taken from elsewhere, which
// blocks it when it is opted in.
func TestASessionInANestedRepositoryWhoseWorkTreeIsTheProject(t *testing.T) {
	project := committedRepo(t)
	nested := filepath.Join(project, "n")
	mkdir(t, nested)
	gitT(t, nested, "init", "-q", "-b", "main")
	gitT(t, nested, "config", "core.worktree", project)
	t.Setenv(projectDirVariable, project)
	s := findSession(t, nested)
	repo := openProject(t, s, 0)
	if repo.Root() != project || repo.commonDir != filepath.Join(project, ".git") || repo.Supported() != nil {
		t.Fatalf("root %s, common directory %s, Supported() = %v; want the project's repository", repo.Root(), repo.commonDir, repo.Supported())
	}
	own, err := s.OpenOwn(t.Context(), nested)
	if err != nil {
		t.Fatal(err)
	}
	assertMoved(t, own, "core.worktree", quote(project))
}

// SR-24b (U-31, T3): a session started in a folder of the project where an
// agent ran `git init` makes that new repository the nearest; the project
// around it is still checked, as an enclosing repository. Without the walk
// above the nearest `.git` it would not be.
func TestASessionChecksTheRepositoriesAroundTheProject(t *testing.T) {
	outer := committedRepo(t)
	write(t, outer, domain.ConfigPath, "{}")
	svc := filepath.Join(outer, "svc")
	mkdir(t, svc)
	gitT(t, svc, "init", "-q", "-b", "main")
	t.Setenv(projectDirVariable, svc)
	s := findSession(t, svc)
	if s.Problem() != nil || !slices.Equal(s.ProjectRoots(), []string{svc, outer}) || s.OwnRepository() || s.Outside() {
		t.Fatalf("problem %v, project %q, own repository %v, outside %v; want %s then %s", s.Problem(), s.ProjectRoots(), s.OwnRepository(), s.Outside(), svc, outer)
	}
	if repo := openProject(t, s, 1); repo.Root() != outer {
		t.Fatalf("the enclosing repository opens as %s, want %s", repo.Root(), outer)
	}
	if !slices.Contains(sessionFoldersOfHook(t, svc), outer) {
		t.Fatalf("an opted-in enclosing repository is not a folder agents can write: %q", sessionFoldersOfHook(t, svc))
	}
}

// sessionFoldersOfHook are the folders agents can write that a hook in dir
// finds.
func sessionFoldersOfHook(t *testing.T, dir string) []string {
	t.Helper()
	return findSession(t, dir).folders.known()
}

// SR-24b: an enclosing repository is checked when it may be opted in,
// which only its config tells, but counts as a folder agents can write
// only when its working tree holds the config file.
func TestAnEnclosingRepositoryWithoutTheConfigIsNoAgentFolder(t *testing.T) {
	outer := committedRepo(t)
	svc := filepath.Join(outer, "svc")
	mkdir(t, svc)
	gitT(t, svc, "init", "-q", "-b", "main")
	t.Setenv(projectDirVariable, svc)
	if roots := findSession(t, svc).ProjectRoots(); !slices.Equal(roots, []string{svc, outer}) {
		t.Fatalf("project %q, want %s then %s", roots, svc, outer)
	}
	if slices.Contains(sessionFoldersOfHook(t, svc), outer) {
		t.Fatalf("an enclosing repository without the config is a folder agents can write: %q", sessionFoldersOfHook(t, svc))
	}
}

// SR-24b (T4): a project folder that holds the config but no `.git`, the
// folder the session started in or one above it up to the first `.git`,
// is a project whose `.git` was renamed or removed: every hook blocks.
func TestASessionWhoseProjectGitIsMissingHasAProblem(t *testing.T) {
	isolateGit(t)
	for _, startIn := range []string{"", "sub"} {
		t.Run("started in "+startIn, func(t *testing.T) {
			project := resolvedTempDir(t)
			assertInNoRepository(t, project)
			write(t, project, domain.ConfigPath, "{}")
			mkdir(t, filepath.Join(project, "sub"))
			t.Setenv(projectDirVariable, filepath.Join(project, startIn))
			err := findSession(t, project).Problem()
			if err == nil || !strings.Contains(err.Error(), "the project's `.git` is missing or moved") || !strings.Contains(err.Error(), quote(project)) {
				t.Fatalf("Problem() = %v, want the project's `.git` named missing", err)
			}
		})
	}
}

// forgedWorktree is T1's forgery of a linked worktree of project in a
// folder of its own: a `.git` file naming a git directory there whose
// `commondir` names the project's `.git`, which git takes as the project's
// worktree without checking any record. It proves, with real git, that git
// takes it so, and returns the folder. Git prints paths with `/` between
// names, on Windows too, so its answer is compared in the OS's form.
func forgedWorktree(t *testing.T, project string) string {
	t.Helper()
	forged := resolvedTempDir(t)
	gitDir := filepath.Join(forged, "gd")
	mkdir(t, gitDir)
	writeFile(t, filepath.Join(forged, ".git"), "gitdir: "+gitDir+"\n")
	writeFile(t, filepath.Join(gitDir, "commondir"), filepath.Join(project, ".git")+"\n")
	writeFile(t, filepath.Join(gitDir, "HEAD"), "ref: refs/heads/main\n")
	out, err := gitOutput(forged, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel")
	if want := filepath.Join(project, ".git") + "\n" + forged + "\n"; err != nil || filepath.FromSlash(string(out)) != want {
		t.Fatalf("git takes the forged worktree as %q (%v), want %q: the forgery is not what T1 says", out, err, want)
	}
	return forged
}

// gitOutput is what git prints run in dir with args.
func gitOutput(dir string, args ...string) ([]byte, error) {
	return exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
}

// T1: the forged worktree is one more repository, by identity: the
// project's common directory is no reason to leave it out, nor to drop the
// project.
func TestAForgedWorktreeLeavesTheProjectChecked(t *testing.T) {
	project := committedRepo(t)
	forged := forgedWorktree(t, project)
	t.Setenv(projectDirVariable, project)
	s := findSession(t, forged)
	if !slices.Equal(s.ProjectRoots(), []string{project}) || !s.OwnRepository() || !s.Outside() {
		t.Fatalf("project %q, own repository %v, outside %v; want the project and the forged worktree", s.ProjectRoots(), s.OwnRepository(), s.Outside())
	}
	if _, err := os.Stat(filepath.Join(forged, "gd", "HEAD")); err != nil {
		t.Fatal(err)
	}
}

// optedInAround is an opted-in repository P, committed, with a folder svc
// in it where an agent ran `git init` (T3).
func optedInAround(t *testing.T) (outer, svc string) {
	t.Helper()
	outer = committedRepo(t)
	write(t, outer, domain.ConfigPath, "{}")
	commitAll(t, outer, "opt in")
	svc = filepath.Join(outer, "svc")
	mkdir(t, svc)
	gitT(t, svc, "init", "-q", "-b", "main")
	return outer, svc
}

// moveGit renames the `.git` of the repository at root, as T4's agent does.
func moveGit(t *testing.T, root string) {
	t.Helper()
	if err := os.Rename(filepath.Join(root, ".git"), filepath.Join(root, "moved")); err != nil {
		t.Fatal(err)
	}
}

// projectSources are the two ways a hook learns the project's folder,
// dir: CLAUDE_PROJECT_DIR, or, while that is not set (pi), its own cwd
// (U-34). Each sets the variable as it says and returns the hook's cwd.
var projectSources = []struct {
	name string
	set  func(t *testing.T, dir string) string
}{
	{"CLAUDE_PROJECT_DIR set", func(t *testing.T, dir string) string { t.Setenv(projectDirVariable, dir); return dir }},
	{"CLAUDE_PROJECT_DIR not set, the hook's cwd", func(t *testing.T, dir string) string { t.Setenv(projectDirVariable, ""); return dir }},
}

// SR-24b (U-34, round 4's SEC-2 and SEC-4): the walk for a missing `.git`
// goes from the project's folder to the root, past every `.git` it meets,
// and the hook's cwd is that folder when CLAUDE_PROJECT_DIR is not set: a
// session started in P/svc, where an agent ran `git init`, with P's own
// `.git` renamed, has P named as a project whose `.git` is missing, either
// way; so does a session in P itself with its `.git` renamed.
func TestAMovedGitAboveEveryRepositoryIsTheSessionsProblem(t *testing.T) {
	for _, source := range projectSources {
		t.Run(source.name, func(t *testing.T) {
			for _, startIn := range []string{"svc", "."} {
				assertMovedGitIsTheProblem(t, startIn, source.set)
			}
		})
	}
}

// assertMovedGitIsTheProblem fails unless a hook in startIn, a folder of
// an opted-in repository P whose `.git` was renamed and where an agent
// made a repository svc, with the project's folder set by set, has P named
// as a project whose `.git` is missing, which only the user can fix.
func assertMovedGitIsTheProblem(t *testing.T, startIn string, set func(t *testing.T, dir string) string) {
	t.Helper()
	outer, _ := optedInAround(t)
	moveGit(t, outer)
	err := findSession(t, set(t, filepath.Join(outer, startIn))).Problem()
	if err == nil || !strings.Contains(err.Error(), "the project's `.git` is missing or moved: "+quote(outer)) || !strings.Contains(err.Error(), domain.UserOnlyFix) {
		t.Errorf("started in %s: Problem() = %v, want %s named as a project whose `.git` is missing, which only the user can fix", startIn, err, outer)
	}
}

// SR-24b (U-34, T3): without CLAUDE_PROJECT_DIR the hook's cwd is the
// project's folder: a repository an agent made there does not hide the
// opted-in one around it, which is the session's project as well, and the
// cwd's own repository is no other one.
func TestWithoutCLAUDEPROJECTDIRTheHooksCwdIsTheProjectsFolder(t *testing.T) {
	outer, svc := optedInAround(t)
	t.Setenv(projectDirVariable, "")
	s := findSession(t, svc)
	if s.Problem() != nil || !slices.Equal(s.ProjectRoots(), []string{svc, outer}) || s.OwnRepository() || s.Outside() {
		t.Fatalf("problem %v, project %q, own repository %v, outside %v; want %s then %s, and nothing else", s.Problem(), s.ProjectRoots(), s.OwnRepository(), s.Outside(), svc, outer)
	}
	if !slices.Contains(sessionFoldersOfHook(t, svc), outer) {
		t.Fatalf("the opted-in repository around the cwd is not a folder agents can write: %q", sessionFoldersOfHook(t, svc))
	}
}

// SR-24e: a command never walks: in P/svc, with P's `.git` renamed and no
// CLAUDE_PROJECT_DIR, its session has no project and no problem; it acts
// on svc's repository alone.
func TestACommandNeverWalksForTheProject(t *testing.T) {
	outer, svc := optedInAround(t)
	moveGit(t, outer)
	t.Setenv(projectDirVariable, "")
	s, err := newSession(newOSFiles(), svc, forCommand)
	if err != nil || s.Problem() != nil || len(s.ProjectRoots()) != 0 {
		t.Fatalf("err %v, problem %v, project %q; want neither", err, s.Problem(), s.ProjectRoots())
	}
	if root := open(t, svc).Root(); root != svc {
		t.Fatalf("Open(%s) = %s", svc, root)
	}
}

// CR-2 (round 3), U-34: without CLAUDE_PROJECT_DIR, a hook whose cwd lies
// outside every repository, with no config above it, has nothing to check
// and no problem, so its Stop never touches the counter.
func TestWithoutCLAUDEPROJECTDIRACwdOutsideEveryRepositoryHasNothing(t *testing.T) {
	isolateGit(t)
	dir := elsewhere(t)
	s := findSession(t, dir)
	if s.Problem() != nil || len(s.ProjectRoots()) != 0 || s.OwnRepository() {
		t.Fatalf("problem %v, project %q, own repository %v; want nothing", s.Problem(), s.ProjectRoots(), s.OwnRepository())
	}
}

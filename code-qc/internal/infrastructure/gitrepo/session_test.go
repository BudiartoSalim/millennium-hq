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
		{"without CLAUDE_PROJECT_DIR", "", nested, nested, nil, false},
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

// SR-24c (U-30): a real linked worktree of the project, its record pointing
// back, may take the project's place on a SubagentStop; a forged one (T1),
// one whose record names another folder, or one whose record cannot be
// read never does.
func TestALinkedWorktreeIsSwappableOnlyWhenItsRecordPointsBack(t *testing.T) {
	project, linked, _ := worktreeRepo(t)
	t.Setenv(projectDirVariable, project)
	if s := findSession(t, linked); !s.Swappable() {
		t.Fatalf("a real linked worktree is not swappable")
	}
	if s := findSession(t, project); s.Swappable() {
		t.Fatalf("the project itself is swappable")
	}
	forged := forgedWorktree(t, project)
	if s := findSession(t, forged); s.Swappable() || !s.OwnRepository() {
		t.Fatalf("a forged worktree: swappable %v, own repository %v; want it checked as well, never in the project's place", s.Swappable(), s.OwnRepository())
	}
	gitdir := filepath.Join(project, ".git", "worktrees", "agent", "gitdir")
	writeFile(t, gitdir, filepath.Join(resolvedTempDir(t), ".git")+"\n")
	if findSession(t, linked).Swappable() {
		t.Fatalf("a record whose gitdir names another folder is swappable")
	}
}

// forgedWorktree is T1's forgery of a linked worktree of project in a
// folder of its own: a `.git` file naming a git directory there whose
// `commondir` names the project's `.git`, which git takes as the project's
// worktree without checking any record. It proves, with real git, that git
// takes it so, and returns the folder.
func forgedWorktree(t *testing.T, project string) string {
	t.Helper()
	forged := resolvedTempDir(t)
	gitDir := filepath.Join(forged, "gd")
	mkdir(t, gitDir)
	writeFile(t, filepath.Join(forged, ".git"), "gitdir: "+gitDir+"\n")
	writeFile(t, filepath.Join(gitDir, "commondir"), filepath.Join(project, ".git")+"\n")
	writeFile(t, filepath.Join(gitDir, "HEAD"), "ref: refs/heads/main\n")
	out, err := gitOutput(forged, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel")
	if want := filepath.Join(project, ".git") + "\n" + forged + "\n"; err != nil || string(out) != want {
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

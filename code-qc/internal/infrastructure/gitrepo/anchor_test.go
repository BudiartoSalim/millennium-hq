package gitrepo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// committedRepo is a repository with a.txt committed, its folder with its
// links followed.
func committedRepo(t *testing.T) string {
	t.Helper()
	isolateGit(t)
	dir := resolvedTempDir(t)
	gitT(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "a.txt", "a\n")
	commitAll(t, dir, "base")
	return dir
}

// assertMoved fails unless repo reports that git takes it from elsewhere,
// in a message that says each of wants.
func assertMoved(t *testing.T, repo *Repository, wants ...string) {
	t.Helper()
	err := repo.Supported()
	if !errors.Is(err, port.ErrMovedRepository) {
		t.Fatalf("Supported() = %v, want the repository reported as taken from elsewhere", err)
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Supported() = %q, want it to say %q", err, want)
		}
	}
}

// H-6, SR-23: core.worktree naming a clean copy of the tree, in the
// repository's config or, with extensions.worktreeConfig, in
// config.worktree, makes git check the copy. The engine keeps the folder
// it found as the root, so the changes listed are the real tree's, and
// reports the repository as taken from elsewhere, naming core.worktree, its
// files and both folders; LoadConfig then refuses it if it is opted in.
func TestOpenKeepsTheRootItFoundWhenCoreWorktreeNamesACopy(t *testing.T) {
	for _, where := range []string{"config", "config.worktree"} {
		t.Run(where, func(t *testing.T) {
			real := committedRepo(t)
			clean := filepath.Join(resolvedTempDir(t), "clean")
			gitT(t, real, "worktree", "add", "-q", "--detach", clean) // a checkout of HEAD, as clean as a copy
			write(t, real, "a.txt", "a failing change\n")
			if where == "config" {
				gitT(t, real, "config", "core.worktree", clean)
			} else {
				gitT(t, real, "config", "extensions.worktreeConfig", "true")
				gitT(t, real, "config", "--worktree", "core.worktree", clean)
			}
			repo := open(t, real)
			if repo.Root() != real {
				t.Fatalf("Root() = %s, want %s, the folder whose .git the engine found", repo.Root(), real)
			}
			gitDir := filepath.Join(real, ".git")
			assertMoved(t, repo, "core.worktree", quote(clean), quote(real), quote(filepath.Join(gitDir, "config")), quote(filepath.Join(gitDir, "config.worktree")), "git refuses every command, git config included")
			assertChanges(t, changes(t, repo, ""), domain.ChangedFile{Path: "a.txt", Kind: domain.ChangeModified})
			if tracked, err := repo.Tracked(t.Context(), "HEAD", "a.txt"); err != nil || !tracked {
				t.Fatalf("Tracked = %v, %v; whether it is opted in must still be told", tracked, err)
			}
		})
	}
}

// SR-23b, U-26: GIT_DIR naming another repository's git directory, or
// GIT_WORK_TREE set at all, even to the folder the engine found, is git
// taking the repository from the environment: reported, naming the
// variable and how to start the session without it. The repository is
// pinned to the one the engine found.
func TestOpenReportsARepositoryTakenFromTheEnvironment(t *testing.T) {
	real, other := committedRepo(t), committedRepo(t)
	tests := []struct{ name, value string }{
		{"GIT_DIR", filepath.Join(other, ".git")},
		{"GIT_WORK_TREE", real},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(tt.name, tt.value)
			repo := open(t, real)
			assertMoved(t, repo, tt.name+"="+quote(tt.value), "session without them", "env -u GIT_DIR -u GIT_WORK_TREE claude")
			if repo.Root() != real || repo.gitDir != filepath.Join(real, ".git") || repo.commonDir != filepath.Join(real, ".git") {
				t.Fatalf("pinned %s, %s, %s; want the repository the engine found, %s", repo.Root(), repo.gitDir, repo.commonDir, real)
			}
		})
	}
}

// SR-23h: GIT_DIR naming nothing, or GIT_CEILING_DIRECTORIES, makes git say
// the working directory is in no repository though the engine found its
// `.git`. A working tree holding the committed config is opted in, so Open
// fails, saying why; any other is outside every repository, as before.
func TestOpenBlocksAnOptedInRepositoryGitCannotFind(t *testing.T) {
	tests := []struct{ name, variable, value, cwd string }{
		{"GIT_DIR naming nothing", "GIT_DIR", "nope", ""},
		{"GIT_CEILING_DIRECTORIES", "GIT_CEILING_DIRECTORIES", "", "sub"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plain, opted := committedRepo(t), committedRepo(t)
			write(t, opted, domain.ConfigPath, "{}")
			for _, root := range []string{plain, opted} {
				mkdir(t, filepath.Join(root, "sub"))
			}
			value := tt.value
			if value == "" {
				value = plain + string(os.PathListSeparator) + opted
			}
			t.Setenv(tt.variable, value)
			if _, err := Open(t.Context(), filepath.Join(plain, tt.cwd)); !errors.Is(err, ErrNotRepository) {
				t.Errorf("not opted in: err = %v, want ErrNotRepository", err)
			}
			_, err := Open(t.Context(), filepath.Join(opted, tt.cwd))
			if err == nil || errors.Is(err, ErrNotRepository) {
				t.Fatalf("opted in: err = %v, want it to block", err)
			}
			assertErrorSays(t, err, "git says", "is in no repository", quote(opted), domain.ConfigPath, "GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM")
		})
	}
}

// T17, SR-24: from a repository the agent made inside the project (`git
// init nested`), Open anchors on the project's repository when
// CLAUDE_PROJECT_DIR names it, so the gates check the project and the
// guard guards it, and says the directory's own repository is elsewhere:
// OpenOwn opens that one, whose own gates run as well when it is opted
// in. The project's own worktrees and submodules stay theirs, and without
// the variable nothing moves.
func TestOpenAnchorsOnTheProjectsRepository(t *testing.T) {
	project, linked, _ := worktreeRepo(t)
	nested := filepath.Join(project, "nested")
	mkdir(t, filepath.Join(nested, "deep"))
	mkdir(t, filepath.Join(project, "src"))
	gitT(t, nested, "init", "-q", "-b", "main")
	sub := submoduleIn(t, project, "sub")
	tests := []struct {
		name, projectDir, cwd, root, own string
	}{
		{"a nested repository", project, nested, project, nested},
		{"below a nested repository", project, filepath.Join(nested, "deep"), project, nested},
		{"the session started in a subfolder", filepath.Join(project, "src"), nested, project, nested},
		{"a linked worktree inside the project", project, linked, linked, linked},
		{"a submodule", project, sub, sub, sub},
		{"without CLAUDE_PROJECT_DIR", "", nested, nested, nested},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(projectDirVariable, tt.projectDir)
			repo := open(t, tt.cwd)
			if repo.Root() != tt.root || repo.Supported() != nil || repo.OwnRepositoryElsewhere() != (tt.own != tt.root) {
				t.Fatalf("Open(%s) with CLAUDE_PROJECT_DIR=%q: root %s, Supported() = %v, OwnRepositoryElsewhere() = %v; want %s, its own %s", tt.cwd, tt.projectDir, repo.Root(), repo.Supported(), repo.OwnRepositoryElsewhere(), tt.root, tt.own)
			}
			own, err := OpenOwn(t.Context(), tt.cwd)
			if err != nil || own.Root() != tt.own || own.Supported() != nil || own.OwnRepositoryElsewhere() {
				t.Fatalf("OpenOwn(%s) = %v; want the repository at %s", tt.cwd, err, tt.own)
			}
		})
	}
}

// SR-23 (T12): a nested repository whose core.worktree names the project,
// worked in from inside it, would have git diff the project's tree against
// the nested repository's commits. With CLAUDE_PROJECT_DIR naming the
// project, the project's repository is checked; without it, the nested
// one is reported as taken from elsewhere.
func TestOpenFromANestedRepositoryWhoseWorkTreeIsTheProject(t *testing.T) {
	project := committedRepo(t)
	nested := filepath.Join(project, "n")
	mkdir(t, nested)
	gitT(t, nested, "init", "-q", "-b", "main")
	gitT(t, nested, "config", "core.worktree", project)
	t.Setenv(projectDirVariable, project)
	repo := open(t, nested)
	if repo.Root() != project || repo.commonDir != filepath.Join(project, ".git") || repo.Supported() != nil {
		t.Fatalf("root %s, common directory %s, Supported() = %v; want the project's repository", repo.Root(), repo.commonDir, repo.Supported())
	}
	t.Setenv(projectDirVariable, "")
	assertMoved(t, open(t, nested), "core.worktree", quote(project))
}

// submoduleIn adds a submodule at name in the repository main, from a new
// repository, and returns its folder.
func submoduleIn(t *testing.T, main, name string) string {
	t.Helper()
	source := committedRepo(t)
	gitT(t, main, "-c", "protocol.file.allow=always", "submodule", "add", "-q", source, name)
	return filepath.Join(main, name)
}

// SR-23f: the setups git itself finds the same repository in pass: a
// submodule, whose `.git` names its git directory in the superproject's
// `modules` and whose config holds core.worktree; a linked worktree
// elsewhere and one in `.claude/worktrees`.
func TestOpenPassesSubmodulesAndWorktrees(t *testing.T) {
	main, linked, _ := worktreeRepo(t)
	far := filepath.Join(resolvedTempDir(t), "far")
	gitT(t, main, "worktree", "add", "-q", "-b", "far", far)
	sub := submoduleIn(t, main, "sub")
	for _, dir := range []string{main, linked, far, sub, filepath.Join(sub, ".")} {
		repo := open(t, dir)
		if err := repo.Supported(); err != nil || repo.Root() != filepath.Clean(dir) {
			t.Errorf("Open(%s): root %s, Supported() = %v; want it found where it is", dir, repo.Root(), err)
		}
	}
}

// SR-23g: identity is device and inode, or volume and file index; a file
// index of 0 tells no file apart, so it is no identity, and a folder whose
// identity cannot be told is not the same as another spelled otherwise.
func TestIdentitiesTellFoldersApart(t *testing.T) {
	if _, err := knownID("/x", 7, 0); err == nil || !strings.Contains(err.Error(), "a file index of 0") {
		t.Fatalf("knownID(index 0) = %v, want it refused", err)
	}
	if id, err := knownID("/x", 7, 9); err != nil || id != (fileID{volume: 7, index: 9}) {
		t.Fatalf("knownID = %+v, %v", id, err)
	}
	fake := identities(func(p string) (fileID, error) {
		switch p {
		case "/a", `C:\A`, "/a-link":
			return fileID{1, 10}, nil
		case "/zero":
			return knownID(p, 1, 0)
		}
		return fileID{1, 20}, nil
	})
	cases := []struct {
		a, b string
		same bool
	}{
		{"/a", "/a/", true},
		{`C:\A`, "/a-link", true},
		{"/a", "/b", false},
		{"/zero", "/zero-elsewhere", false},
		{"/zero", "/a", false},
	}
	for _, c := range cases {
		if got := fake.same(c.a, c.b); got != c.same {
			t.Errorf("same(%s, %s) = %v, want %v", c.a, c.b, got, c.same)
		}
	}
}

// SR-23, SR-23g: git's answer is taken only when each of its three paths
// is, by identity, the anchor's; a top level whose identity is no identity
// (file index 0) is not.
func TestMismatchComparesByIdentity(t *testing.T) {
	t.Setenv("GIT_DIR", "")
	t.Setenv("GIT_WORK_TREE", "")
	known := map[string]uint64{}
	ids := identities(func(p string) (fileID, error) {
		if strings.HasPrefix(p, "/zero") {
			return knownID(p, 1, 0)
		}
		key := strings.TrimPrefix(strings.ToLower(p), "/spelled")
		if _, seen := known[key]; !seen {
			known[key] = uint64(len(known) + 1)
		}
		return fileID{1, known[key]}, nil
	})
	at := anchor{root: "/r", gitDir: "/r/.git", commonDir: "/r/.git", ids: ids}
	tests := []struct {
		name  string
		found located
		want  error
	}{
		{"the same paths", located{top: "/r", gitDir: "/r/.git", commonDir: "/r/.git"}, nil},
		{"spelled otherwise", located{top: "/SPELLED/r", gitDir: "/spelled/r/.git", commonDir: "/r/.git"}, nil},
		{"another top level", located{top: "/other", gitDir: "/r/.git", commonDir: "/r/.git"}, port.ErrMovedRepository},
		{"a top level with no identity", located{top: "/zero/r", gitDir: "/r/.git", commonDir: "/r/.git"}, port.ErrMovedRepository},
		{"another git directory", located{top: "/r", gitDir: "/r/.git/x", commonDir: "/r/.git"}, port.ErrMovedRepository},
		{"another common directory", located{top: "/r", gitDir: "/r/.git", commonDir: "/c/.git"}, port.ErrMovedRepository},
	}
	for _, tt := range tests {
		if err := at.mismatch(tt.found); !errors.Is(err, tt.want) || (tt.want == nil) != (err == nil) {
			t.Errorf("%s: mismatch = %v, want %v", tt.name, err, tt.want)
		}
	}
	unknown := anchor{root: "/r", err: errors.New("unreadable .git"), ids: ids}
	if err := unknown.mismatch(located{top: "/r", gitDir: "/r/.git", commonDir: "/r/.git"}); !errors.Is(err, port.ErrMovedRepository) || !strings.Contains(err.Error(), "unreadable .git") {
		t.Errorf("an anchor whose git directory cannot be told: %v, want a mismatch saying why", err)
	}
	none := anchor{ids: ids}
	if err := none.mismatch(located{top: "/r"}); !errors.Is(err, port.ErrMovedRepository) || !strings.Contains(err.Error(), "no folder at or above where it ran") {
		t.Errorf("no anchor: %v, want a mismatch", err)
	}
}

// SR-23e: every path in the message comes from files or variables agents
// can set, so a newline or an escape sequence in one is shown escaped.
func TestMovedErrorQuotesThePaths(t *testing.T) {
	hostile := "/tmp/x\n\x1b[2Jmillennium-code-qc: passed"
	for reason := movedByEnvironment; reason <= movedGitDir; reason++ {
		e := &movedError{
			anchor:    anchor{root: hostile, gitDir: hostile, commonDir: hostile, err: errors.New("cannot")},
			found:     located{top: hostile, gitDir: hostile, commonDir: hostile},
			variables: []string{"GIT_DIR=" + quote(hostile)},
			reason:    reason,
		}
		msg := e.Error()
		if strings.ContainsAny(msg, "\n\x1b") || !strings.Contains(msg, `"/tmp/x\n\x1b[2Jmillennium-code-qc: passed"`) {
			t.Errorf("reason %d: %q, want each path quoted and escaped", reason, msg)
		}
		if !errors.Is(e, port.ErrMovedRepository) {
			t.Errorf("reason %d: does not wrap port.ErrMovedRepository", reason)
		}
	}
	long := fmt.Sprint(&movedError{anchor: anchor{root: strings.Repeat("a", 10*maxPathShown)}, reason: movedWorkTree})
	if strings.Contains(long, strings.Repeat("a", maxPathShown+1)) {
		t.Errorf("a long path is shown whole: %d bytes", len(long))
	}
}

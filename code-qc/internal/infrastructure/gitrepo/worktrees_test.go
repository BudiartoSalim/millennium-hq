package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath"
)

// gitDirLayout is where a test repository keeps its git directory.
type gitDirLayout int

const (
	// dotGit: in the main checkout's `.git`, which the engine reads the
	// worktree records of itself.
	dotGit gitDirLayout = iota
	// separateGitDir: in a directory named `repo.git` beside the checkout
	// (`git init --separate-git-dir`), whose worktrees git lists.
	separateGitDir
)

// worktreeRepo makes a repository with a linked worktree under
// .claude/worktrees and one that was deleted without git's knowledge, as a
// removed agent worktree is. Paths are resolved, as git reports them.
func worktreeRepo(t *testing.T) (main, linked, gone string) {
	t.Helper()
	main, _, linked, gone = worktreeRepoIn(t, dotGit)
	return main, linked, gone
}

// worktreeRepoIn is worktreeRepo with the git directory laid out as
// layout says, and the common git directory.
func worktreeRepoIn(t *testing.T, layout gitDirLayout) (main, common, linked, gone string) {
	t.Helper()
	isolateGit(t)
	main = resolvedTempDir(t)
	common = filepath.Join(main, ".git")
	if layout == separateGitDir {
		common = filepath.Join(resolvedTempDir(t), "repo.git")
		gitT(t, main, "init", "-q", "-b", "main", "--separate-git-dir", common)
	} else {
		gitT(t, main, "init", "-q", "-b", "main")
	}
	write(t, main, "a.txt", "a")
	commitAll(t, main, "base")
	linked = filepath.Join(main, ".claude", "worktrees", "agent")
	gone = filepath.Join(main, ".claude", "worktrees", "gone")
	gitT(t, main, "worktree", "add", "-q", "-b", "agent", linked)
	gitT(t, main, "worktree", "add", "-q", "-b", "gone", gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	return main, common, linked, gone
}

// Every worktree but the one at hand is listed, whichever that is, gone
// ones included: the guard protects the rules of each.
func TestOtherWorktrees(t *testing.T) {
	main, linked, gone := worktreeRepo(t)
	for name, tt := range map[string]struct {
		from string
		want []string
	}{
		"from the main checkout":     {main, []string{linked, gone}},
		"from a linked worktree":     {linked, []string{main, gone}},
		"from a directory below one": {filepath.Join(main, ".claude"), []string{linked, gone}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := open(t, tt.from).OtherWorktrees(t.Context())
			if err != nil {
				t.Fatalf("OtherWorktrees: %v", err)
			}
			assertSameSet(t, got, tt.want)
		})
	}
}

// assertSameSet fails unless got and want hold the same paths.
func assertSameSet(t *testing.T, got, want []string) {
	t.Helper()
	got, want = slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Fatalf("worktrees = %q, want %q", got, want)
	}
}

// A repository decides how much git prints, so the listing is bounded.
func TestWorktreeListIsBounded(t *testing.T) {
	main, _, _ := worktreeRepo(t)
	in := gitCall{tools: toolpath.New(NewResolver()), dir: main}
	_, err := in.output(t.Context(), 16, "worktree", "list", "--porcelain")
	if err == nil || !strings.Contains(err.Error(), "printed more than 16 bytes") {
		t.Fatalf("err = %v, want the output limit", err)
	}
	if out, err := in.output(t.Context(), maxWorktreeList, "rev-parse", "--is-inside-work-tree"); err != nil || trimLine(out) != "true" {
		t.Fatalf("within the limit: %q, %v", out, err)
	}
	if _, err := in.output(t.Context(), maxWorktreeList, "rev-parse", "--verify", "no-such-rev"); err == nil || !strings.Contains(err.Error(), "git rev-parse") {
		t.Fatalf("a failing command: err = %v", err)
	}
}

// Listing the worktrees starts no git process when the common directory
// is named `.git` (R2-PERF-2, AC-8): with a cancelled context, which any
// git process would fail on, the records are still read. Only a common
// directory named otherwise asks git (SR-12), and without records nothing
// is listed at all.
func TestOtherWorktreesStartsNoGit(t *testing.T) {
	single := newRepo(t)
	write(t, single, "a.txt", "a")
	commitAll(t, single, "base")
	main, linked, gone := worktreeRepo(t)
	separate, _, _, _ := worktreeRepoIn(t, separateGitDir)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for name, tt := range map[string]struct {
		dir     string
		want    []string
		wantErr string
	}{
		"no records":                  {dir: single},
		"records under .git":          {dir: main, want: []string{linked, gone}},
		"a common directory repo.git": {dir: separate, wantErr: "list the repository's worktrees"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := open(t, tt.dir)
			if _, err := repo.Identity(); err != nil {
				t.Fatal(err)
			}
			got, err := repo.OtherWorktrees(cancelled)
			if !errorMatches(err, tt.wantErr) {
				t.Fatalf("OtherWorktrees = %q, %v; want error %q", got, err, tt.wantErr)
			}
			assertSameSet(t, got, tt.want)
		})
	}
}

// Records that cannot be read, a config git cannot read where git lists
// the worktrees, and a common directory gone since Open fail the listing
// rather than hide a worktree.
func TestOtherWorktreesFailsClosed(t *testing.T) {
	dir := newRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".git", "worktrees"), []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := open(t, dir).OtherWorktrees(t.Context()); !errorMatches(err, "read the repository's worktree records") {
		t.Fatalf("records in a file: err = %v", err)
	}
	main, common, _, _ := worktreeRepoIn(t, separateGitDir)
	repo := open(t, main)
	writeFile(t, filepath.Join(common, "config"), "[filter \"x\"\n")
	if _, err := repo.OtherWorktrees(t.Context()); !errorMatches(err, "list the repository's worktrees") || !errorMatches(err, "bad config line") {
		t.Fatalf("a config git cannot read: err = %v", err)
	}
	if err := os.Rename(common, filepath.Join(filepath.Dir(common), "moved")); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Identity(); !errorMatches(err, "resolve the git directory") {
		t.Fatalf("no repository: err = %v", err)
	}
}

// A worktree whose path holds a newline is one worktree at that path when
// the engine reads the records; it never reads as other worktrees. Where
// git lists them, its listing is ambiguous and refused.
func TestOtherWorktreesReadsAPathWithANewline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows file names cannot hold a newline")
	}
	forged := "a\nHEAD 0\n\nworktree /elsewhere"
	main, linked, gone := worktreeRepo(t)
	gitT(t, main, "worktree", "add", "-q", "-b", "nl", filepath.Join(main, ".claude", "worktrees", forged))
	got, err := open(t, main).OtherWorktrees(t.Context())
	if err != nil {
		t.Fatalf("records under .git: %v", err)
	}
	assertSameSet(t, got, []string{linked, gone, filepath.Join(main, ".claude", "worktrees", forged)})
	separate, _, _, _ := worktreeRepoIn(t, separateGitDir)
	gitT(t, separate, "worktree", "add", "-q", "-b", "nl", filepath.Join(separate, ".claude", "worktrees", forged))
	if _, err := open(t, separate).OtherWorktrees(t.Context()); !errorMatches(err, "cannot read git's list of worktrees unambiguously") {
		t.Fatalf("git's listing: err = %v", err)
	}
}

// git lists only the worktree records that have a gitdir file to name the
// worktree, so where git lists them, an entry without one, which an agent
// can make under the records, must not make room in the count for a
// record forged by a path with a newline. One whose gitdir is no regular
// file is refused outright (see swappedpipe_unix_test.go).
func TestOtherWorktreesCountsOnlyRecordsGitLists(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows file names cannot hold a newline")
	}
	pads := map[string]func(t *testing.T, dir string){
		"an empty directory": func(t *testing.T, dir string) { mkdir(t, dir) },
		"an empty gitdir file": func(t *testing.T, dir string) {
			mkdir(t, dir)
			writeFile(t, filepath.Join(dir, "gitdir"), "")
		},
		"a file": func(t *testing.T, dir string) { writeFile(t, dir, "x") },
		"a gitdir file that cannot be read": func(t *testing.T, dir string) {
			if os.Geteuid() == 0 {
				t.Skip("root reads a file whatever its mode")
			}
			mkdir(t, dir)
			gitdir := filepath.Join(dir, "gitdir")
			writeFile(t, gitdir, filepath.Join(dir, "nowhere", ".git")+"\n")
			if err := os.Chmod(gitdir, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(gitdir, 0o644) })
		},
	}
	for name, pad := range pads {
		t.Run(name, func(t *testing.T) {
			main, common, _, _ := worktreeRepoIn(t, separateGitDir)
			gitT(t, main, "worktree", "add", "-q", "-b", "nl", filepath.Join(main, ".claude", "worktrees", "a\nHEAD 0\n\nworktree /elsewhere"))
			pad(t, filepath.Join(common, "worktrees", "pad"))
			got, err := open(t, main).OtherWorktrees(t.Context())
			if !errorMatches(err, "it names 5 worktrees, and git records 4") {
				t.Fatalf("OtherWorktrees = %q, %v; want the forged record refused", got, err)
			}
		})
	}
}

// resolvedTempDir is a new temporary directory, its links resolved, as git
// reports paths.
func resolvedTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseWorktrees(t *testing.T) {
	lines := func(s ...string) string { return strings.Join(s, "\n") + "\n" }
	main := filepath.Join(t.TempDir(), "main")
	linked := filepath.Join(main, "w")
	elsewhere := filepath.Join(filepath.Dir(main), "elsewhere") // absolute on every OS, unlike "/elsewhere" on Windows
	tests := []struct {
		name     string
		out      string
		recorded int
		want     []string
		wantErr  string
	}{
		{"main and a linked one", lines("worktree "+main, "HEAD abc", "branch refs/heads/main", "",
			"worktree "+linked, "HEAD def", "detached", `locked "reason\nworktree /elsewhere"`, "prunable gitdir file points to non-existent location", ""), 2, []string{main, linked}, ""},
		{"a bare main checkout", lines("worktree "+main, "bare", "", "worktree "+linked, "HEAD def", "locked", ""), 2, []string{main, linked}, ""},
		{"a detached HEAD without a branch line", lines("worktree "+main, "HEAD abc", "prunable", ""), 1, []string{main}, ""},
		{"a newline in a path", lines("worktree "+main, "HEAD abc", "", "worktree "+linked, "x", "HEAD def", ""), 2, nil, `"x" does not belong after a "worktree" line`},
		{"a path that reads as an attribute", lines("worktree "+linked, "HEAD 0", "HEAD def", "branch refs/heads/w", ""), 2, nil, `"HEAD def" does not belong after a "HEAD" line`},
		{"a path that reads as a whole record", lines("worktree "+main, "HEAD abc", "", "worktree "+linked, "HEAD 0", "", "worktree "+elsewhere, "HEAD def", ""), 2, nil,
			"it names 3 worktrees, and git records 2"},
		{"an unfinished record", lines("worktree "+main, "HEAD abc"), 1, nil, `ends inside a record, after a "HEAD" line`},
		{"no final newline", "worktree " + main, 1, nil, "git listed no worktree"},
		{"a relative path", lines("worktree main", "HEAD abc", ""), 1, nil, "not an absolute path"},
		{"nothing", "", 1, nil, "git listed no worktree"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseWorktrees([]byte(tt.out), tt.recorded)
			if !slices.Equal(got, tt.want) || !errorMatches(err, tt.wantErr) {
				t.Fatalf("parseWorktrees = %q, %v; want %q, error %q", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// errorMatches reports whether err is nil when want is empty, and otherwise
// mentions want.
func errorMatches(err error, want string) bool {
	if want == "" {
		return err == nil
	}
	return err != nil && strings.Contains(err.Error(), want)
}

// The guard lists the worktrees from the records Open read before its first
// git call, so a hook reads them once (PERF-1): a record broken after Open
// changes nothing. A repository whose records Open did not read has them
// read when asked, and a broken one blocks.
func TestOtherWorktreesReadsTheRecordsOnce(t *testing.T) {
	main, common, linked, gone := worktreeRepoIn(t, dotGit)
	repo := open(t, main)
	writeFile(t, recordFile(common, "agent", "gitdir"), "/x\x00/y/.git\n")
	got, err := repo.OtherWorktrees(t.Context())
	if err != nil {
		t.Fatalf("OtherWorktrees after a record broke: %v", err)
	}
	assertSameSet(t, got, []string{linked, gone})
	unread := &Repository{root: repo.root, gitDir: repo.gitDir, commonDir: repo.commonDir}
	if _, err := unread.OtherWorktrees(t.Context()); !errorMatches(err, "holds a NUL byte") {
		t.Fatalf("records Open did not read: err = %v; want the broken record refused", err)
	}
}

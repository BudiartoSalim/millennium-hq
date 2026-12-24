package gitrepo

import (
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"millennium-code-qc/internal/infrastructure/starter"
)

// A git call's inputs name the files git reads in the git directory and
// the common directory, apart where a linked worktree has them, the
// folder git runs in, and the paths the caller names after `--`; the root
// is where git runs when the repository is not known yet (SR-22g).
func TestGitCallInputs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "w")
	gitDir, common := filepath.Join(root, ".git", "worktrees", "w"), filepath.Join(root, ".git")
	inGitDir := func(dir string) []string {
		return []string{filepath.Join(dir, "HEAD"), filepath.Join(dir, "config"), filepath.Join(dir, "commondir"),
			filepath.Join(dir, "index"), filepath.Join(dir, "packed-refs"), filepath.Join(dir, "info", "exclude")}
	}
	// ignoreOn are the ignore files in each folder from root down to each
	// of folders, MR-3: the starter looks only at what Inputs name.
	ignoreOn := func(folders ...string) []string {
		var files []string
		for _, f := range folders {
			files = append(files, filepath.Join(f, ".gitignore"), filepath.Join(f, ".gitattributes"))
		}
		return files
	}
	sub := filepath.Join(root, "sub")
	tests := []struct {
		name      string
		reads     gitReads
		dir       string
		args      []string
		wantRoot  string
		wantPaths []string
		wantTrees []string
	}{
		{"before the repository is known", gitReads{}, root, []string{"rev-parse", "--show-toplevel"}, root,
			slices.Concat(inGitDir(common), []string{root}, ignoreOn(root)), nil},
		{"a linked worktree", gitReads{root: root, gitDir: gitDir, commonDir: common}, root, []string{"ls-files", "-z"}, root,
			slices.Concat(inGitDir(gitDir), inGitDir(common), []string{root}, ignoreOn(root)), nil},
		{"the paths after --", gitReads{root: root, gitDir: common}, sub, []string{"diff", "HEAD", "--", "a/b.go", "c.go"}, root,
			slices.Concat(inGitDir(common), []string{sub, "a/b.go", "c.go"}, ignoreOn(root, sub),
				ignoreOn(root, sub, filepath.Join(sub, "a"), filepath.Join(sub, "a", "b.go")), ignoreOn(root, sub, filepath.Join(sub, "c.go"))), nil},
		{"a path outside the repository", gitReads{root: root, gitDir: common}, root, []string{"ls-tree", "HEAD", "--", "../x"}, root,
			slices.Concat(inGitDir(common), []string{root, "../x"}, ignoreOn(root)), nil},
		{"untracked files, the whole tree", gitReads{root: root, gitDir: common}, root, []string{"ls-files", "--others", "--exclude-standard", "-z"}, root,
			slices.Concat(inGitDir(common), []string{root}, ignoreOn(root)), []string{root}},
		{"a diff of the whole tree", gitReads{root: root, gitDir: common}, root, []string{"diff", "--raw", "-z", "HEAD", "--"}, root,
			slices.Concat(inGitDir(common), []string{root}, ignoreOn(root)), []string{root}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.reads.inputs(tt.dir, tt.args)
			if got.Root != tt.wantRoot || !slices.Equal(got.Paths, tt.wantPaths) || !slices.Equal(got.Trees, tt.wantTrees) || got.Skip != starter.SkipGitDir {
				t.Fatalf("inputs = %q %q %q (skip %d)\nwant %q %q %q, git's rule", got.Root, got.Paths, got.Trees, got.Skip, tt.wantRoot, tt.wantPaths, tt.wantTrees)
			}
		})
	}
}

// CR-5: the calls that read the whole working tree are told apart from
// those that read objects or named paths only, whose timeout needs no walk
// of the tree.
func TestWalksTree(t *testing.T) {
	tests := []struct {
		args []string
		want bool
	}{
		{[]string{"status", "--porcelain"}, true},
		{[]string{"ls-files", "-o", "-z"}, true},
		{[]string{"ls-files", "--others", "--exclude-standard", "-z"}, true},
		{[]string{"ls-files", "--stage", "-z"}, false},
		{[]string{"diff", "--raw", "-z", "HEAD", "--"}, true},
		{[]string{"diff", "--raw", "-z", "HEAD"}, true},
		{[]string{"diff", "-U0", "HEAD", "--", "a.go"}, false},
		{[]string{"diff", "--cached", "HEAD", "--"}, false},
		{[]string{"ls-tree", "-z", "HEAD", "--", "a.go"}, false},
		{[]string{"rev-parse", "--show-toplevel"}, false},
		{nil, false},
	}
	for _, tt := range tests {
		if got := walksTree(tt.args); got != tt.want {
			t.Errorf("walksTree(%q) = %v, want %v", tt.args, got, tt.want)
		}
	}
}

// MR-3: however many paths a call asks about, its Inputs stay bounded.
func TestGitCallInputsAreBounded(t *testing.T) {
	args := []string{"ls-tree", "HEAD", "--"}
	for i := range maxNamedFiles {
		args = append(args, filepath.Join("a", "b", "c", strconv.Itoa(i)))
	}
	if got := (gitReads{root: "/r"}).inputs("/r", args); len(got.Paths) != maxNamedFiles {
		t.Fatalf("%d paths named, want %d", len(got.Paths), maxNamedFiles)
	}
}

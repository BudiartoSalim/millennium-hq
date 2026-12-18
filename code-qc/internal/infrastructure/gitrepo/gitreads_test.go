package gitrepo

import (
	"path/filepath"
	"slices"
	"testing"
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
	tests := []struct {
		name      string
		reads     gitReads
		dir       string
		args      []string
		wantRoot  string
		wantPaths []string
	}{
		{"before the repository is known", gitReads{}, root, []string{"rev-parse", "--show-toplevel"}, root, []string{root}},
		{"a linked worktree", gitReads{root: root, gitDir: gitDir, commonDir: common}, root, []string{"ls-files", "-z"}, root,
			slices.Concat(inGitDir(gitDir), inGitDir(common), []string{root})},
		{"the paths after --", gitReads{root: root, gitDir: common}, filepath.Join(root, "sub"), []string{"diff", "HEAD", "--", "a/b.go", "c.go"}, root,
			slices.Concat(inGitDir(common), []string{filepath.Join(root, "sub"), "a/b.go", "c.go"})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.reads.inputs(tt.dir, tt.args)
			if got.Root != tt.wantRoot || !slices.Equal(got.Paths, tt.wantPaths) {
				t.Fatalf("inputs = %q %q\nwant %q %q", got.Root, got.Paths, tt.wantRoot, tt.wantPaths)
			}
		})
	}
}

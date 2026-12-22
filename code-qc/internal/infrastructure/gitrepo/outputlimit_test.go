package gitrepo

import (
	"fmt"
	"strings"
	"testing"
)

// lower sets *limit to to for the rest of the test.
func lower(t *testing.T, limit *int, to int) {
	t.Helper()
	was := *limit
	*limit = to
	t.Cleanup(func() { *limit = was })
}

// Every git command whose output the engine parses is refused past its
// limit, naming the command and the limit, and nothing of it is used
// (SR-35): for each caller, a limit lowered below what the command prints
// in a small repository is an error.
func TestEveryParsedGitOutputIsBounded(t *testing.T) {
	tests := []struct {
		name    string
		limit   *int
		command string
		call    func(*Repository) error
	}{
		{"Changes: the base", &maxLineOutput, "rev-parse --verify --quiet HEAD^{tree}", func(r *Repository) error {
			_, err := r.Changes(t.Context(), "HEAD")
			return err
		}},
		{"Changes: the diff", &maxListing, "diff --raw -z", func(r *Repository) error {
			_, err := r.Changes(t.Context(), "")
			return err
		}},
		{"Files: the index", &maxListing, "ls-files --stage -z", func(r *Repository) error {
			_, err := r.Files(t.Context())
			return err
		}},
		{"Tracked", &maxListing, "ls-tree --name-only -z HEAD -- a.go", func(r *Repository) error {
			_, err := r.Tracked(t.Context(), "HEAD", "a.go")
			return err
		}},
		{"ReadAt: the tree", &maxListing, "ls-tree -z HEAD -- a.go", func(r *Repository) error {
			_, _, err := r.ReadAt(t.Context(), "HEAD", "a.go")
			return err
		}},
		{"ReadAt: the size", &maxLineOutput, "cat-file -s", func(r *Repository) error {
			_, _, err := r.ReadAt(t.Context(), "HEAD", "a.go")
			return err
		}},
		{"ChangedLines", &maxListing, "diff -U0", func(r *Repository) error {
			_, err := r.ChangedLines(t.Context(), "HEAD", "a.go")
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := newRepo(t)
			write(t, dir, "a.go", "package a\n")
			commitAll(t, dir, "one")
			write(t, dir, "a.go", "package a\n\n// B is new.\nconst B = 1\n")
			repo := open(t, dir)
			lower(t, tt.limit, 2)
			assertRefusedOutput(t, tt.call(repo), tt.command, 2)
		})
	}
}

// Open's own calls, the version and where the repository is, are bounded
// too, as is the look for the base commit. A git whose version output is
// refused gave no answer, so Open fails.
func TestOpenIsBounded(t *testing.T) {
	dir := newRepo(t)
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", "one")
	repo := open(t, dir)
	in := gitCall{tools: repo.tools, dir: dir}
	lower(t, &maxLineOutput, 2)
	_, err := repo.Changes(t.Context(), "")
	assertRefusedOutput(t, err, "rev-parse --verify --quiet HEAD^{commit}", 2)
	unsupported, err := gitSupport(t.Context(), in)
	if unsupported != nil {
		t.Fatalf("a refused version output read as an older git: %v", unsupported)
	}
	assertRefusedOutput(t, err, "version", 2)
	if _, err := Open(t.Context(), dir); err == nil {
		t.Fatal("Open succeeded with every rev-parse refused")
	}
	for name, locate := range map[string]func() error{
		"git 2.31 or later": func() error { _, err := locateAbsolute(t.Context(), in, anchor{}); return err },
		"an older git":      func() error { _, err := locateFromTop(t.Context(), in, anchor{}); return err },
	} {
		if err := locate(); err == nil || !strings.Contains(err.Error(), "printed more than 2 bytes") {
			t.Fatalf("%s: err = %v; want rev-parse refused", name, err)
		}
	}
}

// A repository without commits compares against the empty tree, whose id
// git prints, bounded.
func TestTheEmptyTreeIsBounded(t *testing.T) {
	repo := open(t, newRepo(t))
	// rev-parse of HEAD prints nothing here, so only hash-object passes 2.
	lower(t, &maxLineOutput, 2)
	_, err := repo.Changes(t.Context(), "")
	assertRefusedOutput(t, err, "hash-object -t tree --stdin", 2)
}

// assertRefusedOutput fails unless err is the refusal of git command's
// output past limit bytes.
func assertRefusedOutput(t *testing.T, err error, command string, limit int) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "git "+command) || !strings.Contains(err.Error(), fmt.Sprintf("printed more than %d bytes", limit)) {
		t.Fatalf("err = %v; want git %s refused past %d bytes", err, command, limit)
	}
}

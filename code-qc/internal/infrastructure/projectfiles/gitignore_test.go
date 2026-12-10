package projectfiles

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// gitIgnores asks git whether the root .gitignore text ignores target, a
// directory or a file at the repository root as dir says.
func gitIgnores(t *testing.T, text, target string, dir bool) bool {
	t.Helper()
	root := t.TempDir()
	run := func(args ...string) error {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		return cmd.Run()
	}
	if err := run("init", "-q"); err != nil {
		t.Fatalf("git init: %v", err)
	}
	full := filepath.Join(root, filepath.FromSlash(target))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if dir {
		if err := os.Mkdir(full, 0o755); err != nil {
			t.Fatal(err)
		}
	} else if err := os.WriteFile(full, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	err := run("check-ignore", "-q", "--no-index", "--", target)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false
	}
	if err != nil {
		t.Fatalf("git check-ignore: %v", err)
	}
	return true
}

// AC-15, T37: an equivalent spelling of the line is recognised, and the
// last line that matches decides. Each verdict is checked against git: a
// path the writer counts as ignored, git ignores. Where the writer cannot
// tell for certain it adds the line, even where git would have ignored the
// path (the cases marked conservative).
func TestIgnoredAtRoot(t *testing.T) {
	const worktrees = ".claude/worktrees/"
	tests := []struct {
		name, text, pattern string
		want                bool
	}{
		{"no file", "", worktrees, false},
		{"the line itself", ".claude/worktrees/\n", worktrees, true},
		{"root-anchored", "node_modules\n/.claude/worktrees/\n", worktrees, true},
		{"root-anchored without the slash", "/.claude/worktrees\n", worktrees, true},
		{"without the slash", ".claude/worktrees", worktrees, true},
		{"trailing spaces", "/.claude/worktrees/   \n", worktrees, true},
		{"a later ignoring glob", "/.claude/worktrees/\n*.log\n", worktrees, true},
		{"a later unrelated negation", "/.claude/worktrees/\n!/other/\n", worktrees, true},
		{"a later negated glob (conservative)", "/.claude/worktrees/\n!*.keep.log\n", worktrees, false},
		{"negated later", "/.claude/worktrees/\n!/.claude/worktrees/\n", worktrees, false},
		{"negated earlier", "!.claude/worktrees\n.claude/worktrees/\n", worktrees, true},
		{"negated by a glob", "/.claude/worktrees/\n!.claude/*\n", worktrees, false},
		{"negated by its base name", "/.claude/worktrees/\n!worktrees\n", worktrees, false},
		{"negated with a carriage return", "/.claude/worktrees/\n!/.claude/worktrees/\r\n", worktrees, false},
		{"a parent negated (conservative)", "/.claude/worktrees/\n!.claude/\n", worktrees, false},
		{"a parent ignored (conservative)", ".claude/\n", worktrees, false},
		{"an escape (conservative)", "\\.claude/worktrees/\n", worktrees, false},
		{"a literal leading !", "\\!x\n/.claude/worktrees/\n", worktrees, true},
		{"a carriage return", ".claude/worktrees/\r\n", worktrees, false},
		{"inside the directory", ".claude/worktrees/x/\n", worktrees, false},
		{"under a different path", "other/.claude/worktrees/\n", worktrees, false},
		{"a leading space", " .claude/worktrees/\n", worktrees, false},
		{"a comment", "# .claude/worktrees/\n", worktrees, false},
		{"a file, root-anchored", "/millennium.proposal.json\n", "millennium.proposal.json", true},
		{"a file, as a directory only", "millennium.proposal.json/\n", "millennium.proposal.json", false},
		{"a directory without a slash in it", "/millennium.proposal\n", "millennium.proposal/", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ignoredAtRoot(tt.text, tt.pattern)
			if got != tt.want {
				t.Fatalf("ignoredAtRoot(%q, %q) = %v, want %v", tt.text, tt.pattern, got, tt.want)
			}
			target := filepath.ToSlash(filepath.Clean(tt.pattern))
			if got && !gitIgnores(t, tt.text, target, tt.pattern != target) {
				t.Fatalf("the writer counts %q as ignored by %q, but git does not", tt.pattern, tt.text)
			}
		})
	}
}

// AC-15: config apply adds nothing for an equivalent line, and adds the
// line after a negation that re-includes the directory, which git then
// ignores again.
func TestIgnoreAddsOnlyWhatIsMissing(t *testing.T) {
	tests := []struct{ existing, want string }{
		{"/.claude/worktrees\n", "/.claude/worktrees\n"},
		{".claude/worktrees/\n!/.claude/worktrees/", ".claude/worktrees/\n!/.claude/worktrees/\n.claude/worktrees/\n"},
		{"other/.claude/worktrees/\n", "other/.claude/worktrees/\n.claude/worktrees/\n"},
	}
	for _, tt := range tests {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(tt.existing), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := New(root).Ignore(".claude/worktrees/"); err != nil {
			t.Fatal(err)
		}
		got := read(t, filepath.Join(root, ".gitignore"))
		if got != tt.want {
			t.Fatalf(".gitignore = %q, want %q", got, tt.want)
		}
		if added := got != tt.existing; added == gitIgnores(t, tt.existing, ".claude/worktrees", true) {
			t.Fatalf("added a line: %v; git ignored the directory before: %v", added, added)
		}
		if !gitIgnores(t, got, ".claude/worktrees", true) {
			t.Fatalf("git does not ignore .claude/worktrees after Ignore: %q", got)
		}
	}
}

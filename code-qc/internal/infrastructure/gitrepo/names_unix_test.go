//go:build unix

package gitrepo

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"millennium-code-qc/internal/application/usecase"
)

// QT-5: the .gitignore line the way out of a nested repository prints,
// written to the root .gitignore, makes git ignore that directory and
// nothing else: not a directory its name would match as a pattern, nor
// one of the same name deeper down. These names cannot exist on Windows.
func TestPrintedIgnoreLineIgnoresExactlyTheDirectory(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "main.go", "package main")
	commitAll(t, dir, "base")
	repo := open(t, dir)
	tests := []struct {
		name   string
		decoys []string
	}{
		{"scripts/[x]", []string{"scripts/x"}},
		{"a*b", []string{"aZb"}},
		{"**", []string{"zz"}},
		{"a?b", []string{"aZb"}},
		{`a\b`, []string{"ab"}},
		{"#x", nil},
		{"!x", []string{"x"}},
		{"x ", []string{"x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			line := printedLine(t, repo, tt.name)
			write(t, dir, ".gitignore", line+"\n")
			assertIgnoresOnly(t, dir, line, tt.name, append([]string{"deep/" + tt.name}, tt.decoys...))
		})
	}
}

// assertIgnoresOnly makes directories at name and at each of others, and
// fails unless git, with line in the root .gitignore, ignores name and
// none of others.
func assertIgnoresOnly(t *testing.T, dir, line, name string, others []string) {
	t.Helper()
	for _, p := range append([]string{name}, others...) {
		write(t, dir, p+"/f", "x")
	}
	if !ignored(t, dir, name) {
		t.Errorf("the line %q leaves %q not ignored", line, name)
	}
	for _, p := range others {
		if ignored(t, dir, p) {
			t.Errorf("the line %q ignores %q as well", line, p)
		}
	}
}

// printedLine is the .gitignore line the way out for a nested repository
// at name prints, between its backticks. Where gitrepo accepts the name,
// its own message for a nested repository that is gone must print the same
// way out; one holding a backslash it refuses before (QT-6).
func printedLine(t *testing.T, repo *Repository, name string) string {
	t.Helper()
	wayOut := usecase.IgnoreWayOut(name)
	if !strings.Contains(name, `\`) {
		if err := repo.nestedRepository(name); err == nil || !strings.HasSuffix(err.Error(), "remove it"+wayOut) {
			t.Fatalf("nestedRepository(%q): err = %v; want it to end with %q", name, err, wayOut)
		}
	}
	first, last := strings.Index(wayOut, "`"), strings.LastIndex(wayOut, "`")
	if first < 0 || last <= first {
		t.Fatalf("way out for %q = %q; want a line between backticks", name, wayOut)
	}
	return wayOut[first+1 : last]
}

// ignored asks git whether its ignore rules ignore p in the repository at
// dir. Without --no-index, check-ignore reads p as a pathspec against the
// index too, and `**` matches the tracked main.go, so it would report
// nothing ignored (it takes no `:(literal)` magic to prevent that).
func ignored(t *testing.T, dir, p string) bool {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "check-ignore", "-q", "--no-index", "--", p).CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return false
	}
	t.Fatalf("git check-ignore %q: %v\n%s", p, err, out)
	return false
}

// QT-6: a changed or untracked path whose name holds a backslash blocks,
// saying why and to rename it, never that it lies outside the repository.
func TestBackslashNamesBlockWithTheReason(t *testing.T) {
	const name = `dir\sub.go`
	tests := []struct {
		what  string
		setUp func(t *testing.T, dir string)
	}{
		{"untracked", func(t *testing.T, dir string) { write(t, dir, name, "package x") }},
		{"changed", func(t *testing.T, dir string) {
			write(t, dir, name, "package x")
			commitAll(t, dir, "add")
			write(t, dir, name, "package y")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.what, func(t *testing.T) {
			dir := newRepo(t)
			write(t, dir, "main.go", "package main")
			commitAll(t, dir, "base")
			tt.setUp(t, dir)
			_, err := open(t, dir).Changes(t.Context(), "")
			const want = `git reported "dir\\sub.go", whose name holds a backslash: a backslash separates paths on Windows, so the engine does not accept one in a name; rename it`
			if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "outside the repository") {
				t.Fatalf("Changes: err = %v\nwant %q", err, want)
			}
		})
	}
}

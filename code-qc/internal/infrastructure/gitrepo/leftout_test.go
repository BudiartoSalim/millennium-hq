package gitrepo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

// nestedRepo makes an untracked repository with one commit at dir inside
// the repository at root.
func nestedRepo(t *testing.T, root, dir string) string {
	t.Helper()
	gitT(t, root, "init", "-q", "-b", "main", dir)
	inner := filepath.Join(root, filepath.FromSlash(dir))
	write(t, inner, "inner.go", "package inner")
	commitAll(t, inner, "inner")
	return inner
}

func removeAll(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
}

func assertLeftOut(t *testing.T, got []domain.LeftOut, want ...domain.LeftOut) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("left out = %+v\nwant       %+v", got, want)
	}
}

// AC-10, SR-19: git lists an untracked nested repository as its directory
// with a trailing slash, never its files. Both a .git directory and a
// gitfile make one; each is left out and named, and the files around them
// are still listed.
func TestChangesAndFilesLeaveOutNestedRepositories(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "main.go", "package main")
	commitAll(t, dir, "base")
	nestedRepo(t, dir, "vendor/lib")
	elsewhere := nestedRepo(t, t.TempDir(), "elsewhere")
	write(t, dir, "tools/x/.git", "gitdir: "+filepath.Join(elsewhere, ".git")+"\n")
	write(t, dir, "new.txt", "new")
	want := []domain.LeftOut{
		{Path: "tools/x", Reason: domain.LeftOutNestedRepository},
		{Path: "vendor/lib", Reason: domain.LeftOutNestedRepository},
	}
	repo := open(t, dir)

	set, err := repo.Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	assertChanges(t, set.Files, domain.ChangedFile{Path: "new.txt", Kind: domain.ChangeAdded})
	assertLeftOut(t, set.LeftOut, want...)

	files, err := repo.Files(t.Context())
	if err != nil {
		t.Fatalf("Files: %v", err)
	}
	if !slices.Equal(files.Paths, []string{"main.go", "new.txt"}) {
		t.Fatalf("files = %q, want main.go and new.txt", files.Paths)
	}
	assertLeftOut(t, files.LeftOut, want...)
}

// AC-11, SR-22: a gitlink is left out when git gives its new side the
// gitlink mode and it is a directory: a moved commit or a newly added
// submodule. A former gitlink that is now a file is that file, checked
// like any other.
func TestChangesLeaveOutGitlinks(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "main.go", "package main")
	inner := nestedRepo(t, dir, "sub")
	commitAll(t, dir, "base")
	gitT(t, inner, "commit", "-q", "--allow-empty", "-m", "moved")
	nestedRepo(t, dir, "added")
	gitT(t, dir, "add", "added")
	repo := open(t, dir)
	gitlinks := []domain.LeftOut{{Path: "added", Reason: domain.LeftOutGitlink}, {Path: "sub", Reason: domain.LeftOutGitlink}}

	set, err := repo.Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	assertChanges(t, set.Files)
	assertLeftOut(t, set.LeftOut, gitlinks...)
	files, err := repo.Files(t.Context())
	if err != nil {
		t.Fatalf("Files: %v", err)
	}
	if !slices.Equal(files.Paths, []string{"main.go"}) {
		t.Fatalf("files = %q, want main.go alone", files.Paths)
	}
	assertLeftOut(t, files.LeftOut, gitlinks...)

	removeAll(t, inner)
	write(t, dir, "sub", "now a file\n")
	set, err = repo.Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	assertChanges(t, set.Files, domain.ChangedFile{Path: "sub", Kind: domain.ChangeModified})
	assertLeftOut(t, set.LeftOut, gitlinks[0])
}

func TestParseRaw(t *testing.T) {
	got, err := parseRaw([]byte(":160000 160000 0ce2ba0 0000000 M\x00sub\x00:000000 100644 0000000 0000000 A\x00a b.go\x00"))
	want := []listedEntry{
		{file: domain.ChangedFile{Path: "sub", Kind: domain.ChangeModified}, mode: gitlinkMode},
		{file: domain.ChangedFile{Path: "a b.go", Kind: domain.ChangeAdded}, mode: "100644"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("parseRaw = %+v, %v; want %+v", got, err, want)
	}
	for _, out := range []string{
		":100644 100644 a b M\x00",
		"M\x00a.go\x00",
		"100644 100644 a b M\x00a.go\x00",
		":100644 100644 a b\x00a.go\x00",
		":100644 10064x a b M\x00a.go\x00",
		":100644 1006440 a b M\x00a.go\x00",
		":100644 100644 a b X\x00a.go\x00",
		":100644 100644 a b M\x00../a.go\x00",
	} {
		if entries, err := parseRaw([]byte(out)); err == nil {
			t.Errorf("parseRaw(%q) = %+v, want an error", out, entries)
		}
	}
}

// QT-6: a name holding a backslash is refused as such, wherever the
// backslash stands; a path that leaves the repository, with a backslash
// or without, is refused as outside it.
func TestCheckedPath(t *testing.T) {
	const backslash, outside = "whose name holds a backslash", "outside the repository"
	tests := []struct{ path, want string }{
		{"a/b.go", ""},
		{`a\b.go`, backslash},
		{`dir\sub/x.go`, backslash},
		{`\x`, backslash},
		{`x\`, backslash},
		{`..\x`, backslash},
		{"../x", outside},
		{"/abs", outside},
		{"a//b", outside},
		{`../a\b`, outside},
		{`/a\b`, outside},
		{"", outside},
	}
	for _, tt := range tests {
		got, err := checkedPath(tt.path)
		switch {
		case tt.want == "" && (err != nil || got != tt.path):
			t.Errorf("checkedPath(%q) = %q, %v; want it accepted", tt.path, got, err)
		case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
			t.Errorf("checkedPath(%q): err = %v; want %q", tt.path, err, tt.want)
		}
	}
}

func TestParseStage(t *testing.T) {
	got, err := parseStage([]string{"160000 0ce2ba071f4b 0\tsub", "100644 509f21b1e1b9 2\ta\tb.go"})
	want := []listedEntry{
		{file: domain.ChangedFile{Path: "sub", Kind: domain.ChangeAdded}, mode: gitlinkMode},
		{file: domain.ChangedFile{Path: "a\tb.go", Kind: domain.ChangeAdded}, mode: "100644"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("parseStage = %+v, %v; want %+v", got, err, want)
	}
	for _, field := range []string{"sub", "160000 0ce2ba0\tsub", "16000 0ce2ba0 0\tsub", "160000 0ce2ba0 0\t/abs"} {
		if entries, err := parseStage([]string{field}); err == nil || !strings.Contains(err.Error(), "git") {
			t.Errorf("parseStage(%q) = %+v, %v; want an error", field, entries, err)
		}
	}
}

// Left-out entries come sorted, each once: an unmerged gitlink is listed
// once per stage.
func TestSortedLeftOut(t *testing.T) {
	got := sortedLeftOut(
		[]domain.LeftOut{{Path: "b", Reason: domain.LeftOutGitlink}, {Path: "b", Reason: domain.LeftOutGitlink}},
		[]domain.LeftOut{{Path: "a", Reason: domain.LeftOutNestedRepository}},
	)
	assertLeftOut(t, got, domain.LeftOut{Path: "a", Reason: domain.LeftOutNestedRepository}, domain.LeftOut{Path: "b", Reason: domain.LeftOutGitlink})
	if got := sortedLeftOut(nil, nil); got != nil {
		t.Fatalf("sortedLeftOut of nothing = %+v, want nil", got)
	}
}

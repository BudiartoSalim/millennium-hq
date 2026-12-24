package strictfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// ReadDir lists a directory up to its limit; more entries are an error,
// a missing directory wraps fs.ErrNotExist, and anything but a directory,
// a link to one included, is refused.
func TestReadDir(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		writeFile(t, filepath.Join(dir, name), "")
	}
	entries, err := ReadDir(dir, 3)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	if err != nil || !slices.Equal(names, []string{"a", "b", "c"}) {
		t.Fatalf("ReadDir at its limit = %v, %v", names, err)
	}
	if _, err := ReadDir(dir, 2); !errors.Is(err, ErrTooManyEntries) {
		t.Fatalf("ReadDir past its limit: %v, want ErrTooManyEntries", err)
	}
	if _, err := ReadDir(filepath.Join(dir, "missing"), 3); !errors.Is(err, fs.ErrNotExist) || isRefusal(err) {
		t.Fatalf("a missing directory: %v; want fs.ErrNotExist and no refusal", err)
	}
	assertDirRefused(t, filepath.Join(dir, "a"), "must be a directory, found a regular file")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
	assertDirRefused(t, link, "must be a directory, found a symlink")
}

// A directory swapped for another after it was inspected is refused for
// not being the one inspected.
func TestCheckOpenedRefusesAnotherDirectory(t *testing.T) {
	inspected, other := t.TempDir(), t.TempDir()
	info, err := os.Lstat(inspected)
	if err != nil {
		t.Fatal(err)
	}
	f, err := openNoFollow(other, directory)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := checkOpened(other, f, info, directory); !isRefusal(err) {
		t.Fatalf("another directory opened: %v, want it refused", err)
	}
}

// assertDirRefused fails unless listing path is a *RefusedError naming
// path, whose problem is want.
func assertDirRefused(t *testing.T, path, want string) {
	t.Helper()
	entries, err := ReadDir(path, 5)
	refusal, ok := asRefusal(err)
	if !ok || refusal.Path != path || refusal.Problem != want || entries != nil {
		t.Fatalf("ReadDir(%s) = %v, %v; want a refusal: %s", path, entries, err, want)
	}
}

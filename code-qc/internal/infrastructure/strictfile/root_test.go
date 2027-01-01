package strictfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ReadRegularIn reads a regular file in a folder opened as a root, within
// its limit, and refuses what is not one: a folder, a link, a file past
// the limit; a missing file wraps fs.ErrNotExist.
func TestReadRegularIn(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "count"), "3")
	writeFile(t, filepath.Join(dir, "big"), strings.Repeat("1", 9))
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	refused := map[string]string{"folder": "found a directory", "big": "8"}
	if err := os.Symlink(filepath.Join(dir, "count"), filepath.Join(dir, "link")); err == nil {
		refused["link"] = "found a symlink"
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if data, err := ReadRegularIn(root, "count", 8); err != nil || string(data) != "3" {
		t.Fatalf("ReadRegularIn = %q, %v", data, err)
	}
	for name, want := range refused {
		_, err := ReadRegularIn(root, name, 8)
		if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, name)) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want it refused naming the file and %q", name, err, want)
		}
	}
	if _, err := ReadRegularIn(root, "missing", 8); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing: err = %v, want fs.ErrNotExist", err)
	}
}

// ReadDirIn lists the folder the root holds open: every entry comes back
// at and under the limit — an empty directory's listing ends in io.EOF,
// which is tolerated.
func TestReadDirInListsWhatIsWithinTheLimit(t *testing.T) {
	tests := []struct {
		name    string
		entries int
		limit   int
	}{
		{"an empty directory", 0, 5},
		{"under the limit", 2, 5},
		{"at the limit", 5, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, want := openRootWithEntries(t, tt.entries)
			entries, err := ReadDirIn(root, tt.limit)
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			slices.Sort(names)
			if err != nil || !slices.Equal(names, want) {
				t.Fatalf("ReadDirIn = %v, %v; want the %d entries and no error", names, err, tt.entries)
			}
		})
	}
}

// One past the limit, ReadDirIn returns no entries and an error that
// wraps ErrTooManyEntries and names the folder.
func TestReadDirInRefusesPastItsLimit(t *testing.T) {
	tests := []struct {
		name    string
		entries int
		limit   int
	}{
		{"one past the limit", 6, 5},
		{"far past the limit", 12, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, _ := openRootWithEntries(t, tt.entries)
			entries, err := ReadDirIn(root, tt.limit)
			if entries != nil || !errors.Is(err, ErrTooManyEntries) || !strings.Contains(err.Error(), root.Name()) {
				t.Fatalf("ReadDirIn past the limit = %v, %v; want no entries and an error wrapping ErrTooManyEntries naming the folder", entries, err)
			}
		})
	}
}

// openRootWithEntries opens a fresh folder holding entries files named
// e00 upwards as a root, and returns the root and the names written.
func openRootWithEntries(t *testing.T, entries int) (*os.Root, []string) {
	t.Helper()
	dir := t.TempDir()
	want := make([]string, entries)
	for i := range entries {
		want[i] = fmt.Sprintf("e%02d", i)
		writeFile(t, filepath.Join(dir, want[i]), "")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, want
}

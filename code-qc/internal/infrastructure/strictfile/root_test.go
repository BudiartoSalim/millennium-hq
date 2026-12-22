package strictfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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

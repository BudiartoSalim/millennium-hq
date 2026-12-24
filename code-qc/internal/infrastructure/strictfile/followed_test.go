package strictfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// ReadFollowed reads what a path leads to, as go build reads a source:
// through links, the last one included. A directory, a missing file and a
// file over the limit are each told apart (H-4, SR-20a).
func TestReadFollowed(t *testing.T) {
	dir := t.TempDir()
	file := writeFile(t, filepath.Join(dir, "file"), "12345")
	if data, err := ReadFollowed(file, 5); err != nil || string(data) != "12345" {
		t.Fatalf("a file at the limit: %q, %v", data, err)
	}
	if _, err := ReadFollowed(dir, 5); !errors.Is(err, ErrDirectory) || isRefusal(err) {
		t.Fatalf("a directory: %v; want ErrDirectory", err)
	}
	if _, err := ReadFollowed(filepath.Join(dir, "missing"), 5); !errors.Is(err, fs.ErrNotExist) || isRefusal(err) {
		t.Fatalf("a missing file: %v; want fs.ErrNotExist and no refusal", err)
	}
	data, err := ReadFollowed(file, 4)
	if refusal, ok := asRefusal(err); !ok || refusal.Problem != "is larger than 4 bytes" || data != nil {
		t.Fatalf("a file over the limit: %q, %v; want it refused", data, err)
	}
	followsLinks(t, dir, file)
}

// followsLinks checks that ReadFollowed reads through a link to file, and
// tells a link to dir and a dangling one apart.
func followsLinks(t *testing.T, dir, file string) {
	t.Helper()
	link, dirLink, dangling := filepath.Join(dir, "link"), filepath.Join(dir, "dirlink"), filepath.Join(dir, "dangling")
	if err := os.Symlink(file, link); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
	for target, name := range map[string]string{dir: dirLink, filepath.Join(dir, "gone"): dangling} {
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	if data, err := ReadFollowed(link, 5); err != nil || string(data) != "12345" {
		t.Fatalf("a link to a file: %q, %v; want it followed", data, err)
	}
	if _, err := ReadFollowed(dirLink, 5); !errors.Is(err, ErrDirectory) {
		t.Fatalf("a link to a directory: %v; want ErrDirectory", err)
	}
	if _, err := ReadFollowed(dangling, 5); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a link that leads nowhere: %v; want fs.ErrNotExist", err)
	}
}

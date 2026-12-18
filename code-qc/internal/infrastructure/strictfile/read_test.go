package strictfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A caller tells a missing file from one that is refused: the first wraps
// fs.ErrNotExist, the second is a *RefusedError naming the file and what
// is wrong with it.
func TestReadRegularTellsMissingFromRefused(t *testing.T) {
	dir := t.TempDir()
	file := writeFile(t, filepath.Join(dir, "file"), "12345")
	if _, err := ReadRegular(filepath.Join(dir, "missing"), 5); !errors.Is(err, fs.ErrNotExist) || isRefusal(err) {
		t.Fatalf("a missing file: %v; want fs.ErrNotExist and no refusal", err)
	}
	if data, err := ReadRegular(file, 5); err != nil || string(data) != "12345" {
		t.Fatalf("a file at the limit: %q, %v", data, err)
	}
	assertRefused(t, file, 4, "is larger than 4 bytes")
	assertRefused(t, dir, 5, "must be a regular file, found a directory")
	link := filepath.Join(dir, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
	assertRefused(t, link, 5, "must be a regular file, found a symlink")
}

// A file far past the limit is refused from its size, before it is read:
// a sparse file of 1 GiB is refused at once.
func TestReadRegularRefusesALargeFileUnread(t *testing.T) {
	file := filepath.Join(t.TempDir(), "large")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(1 << 30); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	assertRefused(t, file, 1<<20, "is larger than 1048576 bytes")
	if took := time.Since(start); took > time.Second {
		t.Fatalf("refusing took %v; want it refused from its size", took)
	}
}

// A file replaced after it was inspected, by another regular file, is
// refused for not being the one inspected.
func TestReadOpenedRefusesAnotherFile(t *testing.T) {
	dir := t.TempDir()
	inspected := writeFile(t, filepath.Join(dir, "inspected"), "a")
	other := writeFile(t, filepath.Join(dir, "other"), "b")
	info, err := os.Lstat(inspected)
	if err != nil {
		t.Fatal(err)
	}
	f, err := openNoFollow(other, regularFile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, err = readOpened(other, f, info, 5)
	if refusal, ok := asRefusal(err); !ok || refusal.Problem != "changed while it was being read" {
		t.Fatalf("readOpened of another file: %v", err)
	}
}

// assertRefused fails unless reading path with limit is a *RefusedError
// naming path, whose problem is want, and not a missing file.
func assertRefused(t *testing.T, path string, limit int64, want string) {
	t.Helper()
	data, err := ReadRegular(path, limit)
	refusal, ok := asRefusal(err)
	if !ok || refusal.Path != path || refusal.Problem != want || err.Error() != path+" "+want || data != nil {
		t.Fatalf("ReadRegular(%s) = %q, %v; want a refusal: %s", path, data, err, want)
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a refusal reads as a missing file: %v", err)
	}
}

func asRefusal(err error) (*RefusedError, bool) {
	var refusal *RefusedError
	return refusal, errors.As(err, &refusal)
}

func isRefusal(err error) bool {
	_, ok := asRefusal(err)
	return ok
}

func writeFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

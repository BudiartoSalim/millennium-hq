//go:build unix

package strictfile

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A named pipe is refused at once: it is never opened, so no writer is
// waited for.
func TestReadRegularRefusesANamedPipe(t *testing.T) {
	fifo := makeFIFO(t, filepath.Join(t.TempDir(), "fifo"))
	start := time.Now()
	assertRefused(t, fifo, 5, "must be a regular file, found a named pipe")
	if took := time.Since(start); took > time.Second {
		t.Fatalf("refusing a named pipe took %v", took)
	}
}

// Should a named pipe or a link take the place of the regular file that
// was inspected, opening it neither waits for a writer nor follows the
// link, and the pipe opened is refused for not being the file inspected.
func TestOpenNeitherWaitsNorFollowsWhatWasSwappedIn(t *testing.T) {
	dir := t.TempDir()
	regular := writeFile(t, filepath.Join(dir, "regular"), "a")
	info, err := os.Lstat(regular)
	if err != nil {
		t.Fatal(err)
	}
	fifo := makeFIFO(t, filepath.Join(dir, "fifo"))
	f := openWithin(t, fifo, time.Second)
	defer f.Close()
	if _, err := readOpened(fifo, f, info, 5); !isRefusal(err) {
		t.Fatalf("a named pipe swapped in: %v", err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(regular, link); err != nil {
		t.Fatal(err)
	}
	if f, err := openNoFollow(link, regularFile); err == nil {
		_ = f.Close()
		t.Fatal("the open followed a link")
	}
}

// openWithin opens path with openNoFollow, failing the test when that
// fails or takes longer than limit (the open is then left blocked).
func openWithin(t *testing.T, path string, limit time.Duration) *os.File {
	t.Helper()
	type opened struct {
		f   *os.File
		err error
	}
	done := make(chan opened, 1)
	go func() {
		f, err := openNoFollow(path, regularFile)
		done <- opened{f, err}
	}()
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("open %s: %v", path, got.err)
		}
		return got.f
	case <-time.After(limit):
		t.Fatalf("opening %s waited for a writer", path)
	}
	return nil
}

func makeFIFO(t *testing.T, path string) string {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A named pipe where a directory is read is refused at once, and one
// swapped in after the directory was inspected fails to open as one,
// without waiting for a writer (SR-20a, SEC-4r2).
func TestReadDirNeverWaitsOnAPipe(t *testing.T) {
	dir := t.TempDir()
	fifo := makeFIFO(t, filepath.Join(dir, "fifo"))
	start := time.Now()
	assertDirRefused(t, fifo, "must be a directory, found a named pipe")
	done := make(chan error, 1)
	go func() {
		f, err := openNoFollow(fifo, directory)
		if err == nil {
			_ = f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a named pipe opened as a directory")
		}
	case <-time.After(time.Second):
		t.Fatal("opening a named pipe as a directory waited for a writer")
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("refusing a named pipe took %v", took)
	}
}

// A named pipe in a root is refused at once, never opened.
func TestReadRegularInRefusesANamedPipe(t *testing.T) {
	dir := t.TempDir()
	makeFIFO(t, filepath.Join(dir, "fifo"))
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	start := time.Now()
	if _, err := ReadRegularIn(root, "fifo", 8); err == nil || time.Since(start) > time.Second {
		t.Fatalf("err = %v after %v, want the pipe refused at once", err, time.Since(start))
	}
}

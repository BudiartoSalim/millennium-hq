//go:build unix

package strictfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A named pipe is refused without waiting for a writer, named directly or
// through a link, and so is a device: neither is read (H-4, SR-20a).
func TestReadFollowedRefusesSpecialFilesAtOnce(t *testing.T) {
	dir := t.TempDir()
	fifo := makeFIFO(t, filepath.Join(dir, "fifo.go"))
	link, device := filepath.Join(dir, "link.go"), filepath.Join(dir, "device.go")
	for target, name := range map[string]string{fifo: link, os.DevNull: device} {
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	for path, want := range map[string]string{fifo: "a named pipe", link: "a named pipe", device: "a device"} {
		data, err := ReadFollowed(path, 5)
		if refusal, ok := asRefusal(err); !ok || refusal.Problem != "must be a regular file, found "+want || data != nil {
			t.Errorf("ReadFollowed(%s) = %q, %v; want it refused as %s", path, data, err, want)
		}
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("refusing took %v", took)
	}
}

// A named pipe swapped in after the path was looked at opens without
// waiting for a writer, and is refused for not being the file looked at.
func TestReadFollowedNeverWaitsOnAPipeSwappedIn(t *testing.T) {
	dir := t.TempDir()
	regular := writeFile(t, filepath.Join(dir, "regular"), "a")
	inspected, err := os.Stat(regular)
	if err != nil {
		t.Fatal(err)
	}
	fifo := makeFIFO(t, filepath.Join(dir, "fifo"))
	done := make(chan error, 1)
	go func() {
		f, err := os.OpenFile(fifo, os.O_RDONLY|followFlags, 0)
		if err == nil {
			_, err = readOpened(fifo, f, inspected, 5)
			_ = f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if !isRefusal(err) {
			t.Fatalf("a named pipe swapped in: %v; want it refused", err)
		}
	case <-time.After(time.Second):
		t.Fatal("opening a named pipe swapped in waited for a writer")
	}
}

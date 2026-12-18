package strictfile

import (
	"errors"
	"fmt"
	"os"
)

// ErrDirectory is the error of ReadFollowed for a path that leads to a
// directory, which a caller may pass by: go build reads no source there.
var ErrDirectory = errors.New("is a directory, not a file")

// ReadFollowed reads the regular file path leads to, every link on the way
// followed, the last one included, as a program that reads it does: go
// build reading a source. Like ReadRegular, it never waits on a named pipe
// and refuses anything but a regular file of at most limit bytes with a
// *RefusedError, before reading any of it. A path that leads to a directory
// is an error that wraps ErrDirectory; a missing file, or a link that leads
// nowhere, one that wraps fs.ErrNotExist. What path leads to is looked at
// first, then opened without waiting for a writer, and the file opened must
// be the one looked at.
func ReadFollowed(path string, limit int64) ([]byte, error) {
	inspected, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", path, err)
	}
	if inspected.IsDir() {
		return nil, fmt.Errorf("%s %w", path, ErrDirectory)
	}
	if !regularFile.is(inspected.Mode()) {
		return nil, &RefusedError{Path: path, Problem: "must be " + regularFile.name() + ", found " + describeMode(inspected.Mode())}
	}
	f, err := os.OpenFile(path, os.O_RDONLY|followFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	return readOpened(path, f, inspected, limit)
}

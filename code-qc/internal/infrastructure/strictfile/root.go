package strictfile

import (
	"fmt"
	"os"
	"path/filepath"
)

// ReadRegularIn is ReadRegular of the file name in the folder root, which
// is reached through the folder opened, so that the folder cannot be
// swapped between the look and the read: only a regular file, never a
// link or a named pipe found or swapped in at name, at most limit bytes.
// A missing file is an error that wraps fs.ErrNotExist. Messages name the
// file by root's name and name.
func ReadRegularIn(root *os.Root, name string, limit int64) ([]byte, error) {
	path := filepath.Join(root.Name(), name)
	inspected, err := root.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", path, err)
	}
	if !regularFile.is(inspected.Mode()) {
		return nil, &RefusedError{Path: path, Problem: "must be " + regularFile.name() + ", found " + describeMode(inspected.Mode())}
	}
	// A link swapped in is followed inside root, but the file opened is
	// then not the one inspected, and is refused (see readOpened).
	f, err := root.OpenFile(name, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	return readOpened(path, f, inspected, limit)
}

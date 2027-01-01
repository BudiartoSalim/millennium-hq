package strictfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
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

// ReadDirIn is ReadDir of the folder root itself, which is reached
// through the folder opened: the root holds it open, so "." stays that
// folder whatever its path does after, and no inspection precedes the
// listing. At most limit entries, in the order the OS gives them; more is
// an error that wraps ErrTooManyEntries, found without reading them all.
// Messages name the folder by root's name.
func ReadDirIn(root *os.Root, limit int) ([]fs.DirEntry, error) {
	f, err := root.Open(".")
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", root.Name(), err)
	}
	defer f.Close()
	entries, err := f.ReadDir(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("list %s: %w", root.Name(), err)
	}
	if len(entries) > limit {
		return nil, fmt.Errorf("%s holds more than %d entries: %w", root.Name(), limit, ErrTooManyEntries)
	}
	return entries, nil
}

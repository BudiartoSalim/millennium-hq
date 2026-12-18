package strictfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
)

// kind is what open accepts at a path.
type kind int

const (
	// regularFile is a regular file.
	regularFile kind = iota
	// directory is a directory.
	directory
)

// is reports whether mode, as os.Lstat or a Stat of the opened file tells
// it, is of the kind.
func (k kind) is(mode fs.FileMode) bool {
	if k == directory {
		return mode.IsDir()
	}
	return mode.IsRegular()
}

// name names the kind, to follow "must be".
func (k kind) name() string {
	if k == directory {
		return "a directory"
	}
	return "a regular file"
}

// flags are the open flags the kind adds: a directory is opened as one, so
// a pipe or a file swapped in fails to open, whatever the OS would do on
// opening it.
func (k kind) flags() int {
	if k == directory {
		return directoryFlag
	}
	return 0
}

// ErrTooManyEntries is the error of a directory ReadDir does not list
// whole: it holds more entries than the limit.
var ErrTooManyEntries = errors.New("too many entries to list")

// ReadDir lists the directory at path, at most limit entries, in the
// order the OS gives them. Anything but a directory is refused with a
// *RefusedError, and a missing one is an error that wraps fs.ErrNotExist.
// It is opened as open does: a link is never followed, nor a named pipe
// waited on, put in its place after it was inspected. More than limit
// entries is an error that wraps ErrTooManyEntries, found without reading
// them all.
func ReadDir(path string, limit int) ([]fs.DirEntry, error) {
	f, inspected, err := open(path, directory)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := checkOpened(path, f, inspected, directory); err != nil {
		return nil, err
	}
	entries, err := f.ReadDir(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("list %s: %w", path, err)
	}
	if len(entries) > limit {
		return nil, fmt.Errorf("%s holds more than %d entries: %w", path, limit, ErrTooManyEntries)
	}
	return entries, nil
}

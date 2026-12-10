// Package strictfile reads files the engine cannot trust strictly: only
// regular files, never through a symlink, without waiting on a named pipe,
// bounded in size. The files that hold millennium's rules (the config,
// convention packs, proposals, approval records) are read so, as JSON with
// unknown fields, duplicate keys and trailing data all rejected; so are
// the test reports suites write and git's worktree records.
package strictfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// RefusedError is the error of a file ReadRegular found but will not
// read: one that is not a regular file, one replaced after it was
// inspected, or one larger than the limit. Callers tell it from a missing
// file, whose error wraps fs.ErrNotExist, with errors.As.
type RefusedError struct {
	// Path is the file refused.
	Path string
	// Problem says what is wrong with it, worded to follow the path.
	Problem string
}

func (e *RefusedError) Error() string { return e.Path + " " + e.Problem }

// ReadRegular reads the file at path, refusing anything but a regular file
// and anything larger than limit bytes with a *RefusedError. A missing file
// is an error that wraps fs.ErrNotExist, and one that may not be opened an
// error that wraps fs.ErrPermission. Where the OS has the flags, the file
// is opened without following a link and without waiting for a writer (see
// openFlags), so a link or a named pipe put in its place after it was
// inspected is never read through and cannot hold the caller; the opened
// file must then be the regular file inspected.
func ReadRegular(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, &RefusedError{Path: path, Problem: "must be a regular file, found " + describeMode(info.Mode())}
	}
	f, err := openNoFollow(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	return readOpened(path, f, info, limit)
}

// openNoFollow opens path to read with openFlags.
func openNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|openFlags, 0)
}

// readOpened reads f, opened from path, which must still be the regular
// file inspected found, bounded by limit.
func readOpened(path string, f *os.File, inspected fs.FileInfo, limit int64) ([]byte, error) {
	opened, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", path, err)
	}
	if !opened.Mode().IsRegular() || !os.SameFile(inspected, opened) {
		return nil, &RefusedError{Path: path, Problem: "changed while it was being read"}
	}
	// The size is checked first, so a file far past the limit is not read
	// at all; the bounded read then catches one that grows.
	if opened.Size() > limit {
		return nil, tooLarge(path, limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if int64(len(data)) > limit {
		return nil, tooLarge(path, limit)
	}
	return data, nil
}

func tooLarge(path string, limit int64) error {
	return &RefusedError{Path: path, Problem: fmt.Sprintf("is larger than %d bytes", limit)}
}

// describeMode names the kind of file mode describes, one that is not a
// regular file.
func describeMode(mode fs.FileMode) string {
	switch {
	case mode.IsDir():
		return "a directory"
	case mode&fs.ModeSymlink != 0:
		return "a symlink"
	case mode&fs.ModeNamedPipe != 0:
		return "a named pipe"
	case mode&(fs.ModeDevice|fs.ModeCharDevice) != 0:
		return "a device"
	}
	return "a special file"
}

// DecodeJSON decodes data into v: one JSON object, no duplicate keys, no
// fields v does not declare, nothing after it. An unknown field is reported
// with where it is and the fields allowed there.
func DecodeJSON(data []byte, v any) error {
	if err := rejectDuplicateKeys(data); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return explainDecodeError(err, data, v)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("parse: unexpected data after the object")
	}
	return nil
}

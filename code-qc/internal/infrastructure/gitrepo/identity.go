package gitrepo

import (
	"fmt"
	"path/filepath"
)

// fileID tells a file from every other on the machine: its device and
// inode, or on Windows its volume's serial number and its file index
// (SR-23g). Paths that differ in spelling, letter case or links lead to the
// same file when their fileIDs are equal.
type fileID struct{ volume, index uint64 }

// knownID is the identity of the file at path from its volume and index.
// An index of 0, which some file systems report for every file (SMB, FAT
// and exFAT on Windows), tells no file from another, so it is an error.
func knownID(path string, volume, index uint64) (fileID, error) {
	if index == 0 {
		return fileID{}, fmt.Errorf("%s: the file system reports no identity for it (a file index of 0), so whether it is the same folder as another cannot be told", path)
	}
	return fileID{volume: volume, index: index}, nil
}

// identities tells which file a path leads to, its links followed:
// fileIdentity on the real file system, a fake in tests.
type identities func(path string) (fileID, error)

// same reports whether a and b lead to the same file: they are the same
// path, cleaned, or have the same identity. One whose identity cannot be
// told is not the same as any other.
func (id identities) same(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	x, err := id(a)
	if err != nil {
		return false
	}
	y, err := id(b)
	return err == nil && x == y
}

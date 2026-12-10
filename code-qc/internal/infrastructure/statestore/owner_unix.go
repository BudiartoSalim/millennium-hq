//go:build unix

package statestore

import (
	"io/fs"
	"syscall"
)

// ownersChecked: a POSIX file system reports each file's owner and mode.
const ownersChecked = true

// fileOwner is the user id that owns the file, as stat reports it.
func fileOwner(info fs.FileInfo) (int, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(st.Uid), true
}

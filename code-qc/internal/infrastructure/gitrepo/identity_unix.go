//go:build unix

package gitrepo

import (
	"fmt"
	"os"
	"syscall"
)

// fileIdentity is the device and inode of the file path leads to.
func fileIdentity(path string) (fileID, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fileID{}, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, fmt.Errorf("%s: the OS reported no device and inode", path)
	}
	// Dev is an int32 on macOS and a uint64 on Linux.
	return knownID(path, uint64(st.Dev), st.Ino)
}

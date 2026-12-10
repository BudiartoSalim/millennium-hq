//go:build !windows

package gitrepo

import (
	"os"
	"syscall"
)

// openGitdir opens a worktree record's `gitdir` for reading without
// following a link and without blocking: should a named pipe take the
// place of the regular file Lstat found, opening it neither waits for a
// writer nor holds the hook (see readGitdir).
func openGitdir(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

//go:build windows

package gitrepo

import "os"

// openGitdir opens a worktree record's `gitdir` for reading. Windows has
// no named pipe on a file system, and a link swapped in after Lstat is
// caught by comparing the opened file with the one Lstat found (see
// readOpenedGitdir).
func openGitdir(p string) (*os.File, error) {
	return os.Open(p)
}

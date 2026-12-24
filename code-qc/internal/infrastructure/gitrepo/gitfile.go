package gitrepo

import (
	"os"
	"path/filepath"
	"strings"

	"millennium-code-qc/internal/infrastructure/strictfile"
)

// Git keeps paths in three kinds of file the engine reads before its first
// git call: a gitfile (`gitdir: <path>`, a linked worktree's `.git`), a
// `commondir`, and a worktree record's `gitdir`. Each path is read here
// one way, as absolute, relative or neither (see pathSyntax.kindOf), and
// each caller decides what one that cannot be told means for it.

// pathSyntax is how an OS reads a path: hostSyntax for the OS the engine
// runs on. Tests give Windows' rules on any OS.
type pathSyntax struct {
	isAbs       func(string) bool
	volumeName  func(string) string
	isSeparator func(byte) bool
}

var hostSyntax = pathSyntax{isAbs: filepath.IsAbs, volumeName: filepath.VolumeName, isSeparator: os.IsPathSeparator}

// pathKind is how a path one of git's files holds reads.
type pathKind int

const (
	// pathUnknown is a path that cannot be told: see kindOf and heldPath.
	pathUnknown pathKind = iota
	// pathAbsolute is a path git takes as it is.
	pathAbsolute
	// pathRelative is a path git takes from the file's directory, or the
	// worktree's.
	pathRelative
)

// kindOf is how the syntax reads p: absolute, relative, or neither, which
// on Windows is a path rooted without a drive (`/mnt/d/x`, which WSL's git
// writes into the same files) or one with a drive and no root (`D:x`). Git
// for Windows reads those from the current drive, which the engine does
// not guess.
func (s pathSyntax) kindOf(p string) pathKind {
	switch {
	case s.isAbs(p):
		return pathAbsolute
	case s.volumeName(p) != "" || (p != "" && s.isSeparator(p[0])):
		return pathUnknown
	}
	return pathRelative
}

// heldPath is the path content holds, the whole of a `commondir` or a
// gitfile after its `gitdir: `, as git reads it, its line end (every CR
// and LF at the end) removed, and how it reads. An empty path, which git
// refuses, and one holding a NUL, which git would cut short, cannot be
// told.
func heldPath(content string, syntax pathSyntax) (string, pathKind) {
	p := strings.TrimRight(content, "\r\n")
	kind := syntax.kindOf(p)
	if kind == pathUnknown || p == "" || strings.IndexByte(p, 0) >= 0 {
		return "", pathUnknown
	}
	return filepath.FromSlash(p), kind
}

// readGitfile is the path the gitfile at p names and how it reads (see
// heldPath). A file that is no gitfile, without `gitdir: `, names a path
// that cannot be told. Its error is that of reading p (see
// strictfile.ReadRegular), which follows no link at p and never waits on a
// pipe.
func readGitfile(p string, syntax pathSyntax) (string, pathKind, error) {
	content, err := strictfile.ReadRegular(p, maxGitdirSize)
	if err != nil {
		return "", pathUnknown, err
	}
	named, ok := strings.CutPrefix(string(content), "gitdir: ")
	if !ok {
		return "", pathUnknown, nil
	}
	named, kind := heldPath(named, syntax)
	return named, kind, nil
}

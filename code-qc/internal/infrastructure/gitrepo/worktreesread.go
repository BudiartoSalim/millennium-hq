package gitrepo

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The guard reads the worktree records itself, as git's worktree.c does
// for `git worktree list` (get_main_worktree, get_linked_worktree): the
// main checkout is the common directory's real path without `/.git`, and
// each entry under <common dir>/worktrees whose `gitdir` file git can
// read, and that is not empty, is one linked worktree, at the path that
// file holds with trailing white space and `/.git` removed; a relative
// path (git 2.48's worktree.useRelativePaths) is taken from the record's
// directory with its links followed. git reads every entry without looking
// at its type, so a pipe in place of a `gitdir` makes it block; the engine
// looks first and refuses one (see readGitdir).

// maxGitdirSize bounds a `gitdir` file: a path, far shorter than this.
const maxGitdirSize = 64 << 10

// gitSpace is what git's strbuf_rtrim removes from the end of a `gitdir`:
// git's own isspace, which is not C's (no `\v`, no `\f`).
const gitSpace = " \t\n\r"

// mainWorktree is the main checkout git lists for commonDir: its real path
// without `/.git`. named is false when the common directory is not named
// `.git` (a bare repository, or one placed with --separate-git-dir), whose
// main checkout git names from its config; the caller then asks git.
func mainWorktree(commonDir string) (root string, named bool, err error) {
	real, err := resolvePath(newOSFiles(), commonDir)
	if err != nil {
		return "", false, fmt.Errorf("resolve the repository's common git directory %s: %w", commonDir, err)
	}
	if filepath.Base(real) != ".git" {
		return "", false, nil
	}
	return filepath.Dir(real), true, nil
}

// readWorktrees is the main checkout and the linked worktree of each of
// records, an entry of recordsDir, that git lists.
func readWorktrees(main, recordsDir string, records []fs.DirEntry) ([]string, error) {
	files := newOSFiles()
	roots := []string{main}
	for _, record := range records {
		root, listed, err := recordWorktree(files, filepath.Join(recordsDir, record.Name()))
		if err != nil {
			return nil, err
		}
		if listed {
			roots = append(roots, root)
		}
	}
	return roots, nil
}

// recordWorktree is the root of the linked worktree the record at dir
// names, and whether git lists one: not for an entry that is not a
// directory, nor one, followed if a link, without a `gitdir` git can read
// that holds a byte.
func recordWorktree(files fileSystem, dir string) (string, bool, error) {
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission):
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("read the worktree record %s: %w; if it is not a worktree you need, remove it and run `git worktree prune`", dir, err)
	case !info.IsDir():
		return "", false, nil
	}
	content, err := readGitdir(filepath.Join(dir, "gitdir"))
	if err != nil || len(content) == 0 {
		return "", false, err
	}
	root, err := gitdirWorktree(files, dir, string(content), hostSyntax)
	if err != nil {
		return "", false, fmt.Errorf("read the worktree record %s: %w; if it is not a worktree you need, remove it (`git worktree remove --force <path>`, or delete the record and run `git worktree prune`)", dir, err)
	}
	return root, true, nil
}

// readGitdir is the content of a record's `gitdir` file, nil when git
// cannot read it either (it is missing, or may not be read). Only a
// regular file, at most maxGitdirSize bytes and without a NUL, is read:
// anything else blocks. It is looked at before it is opened, and opened
// without blocking and without following a link (see openGitdir), so a
// pipe put in its place cannot hold the hook.
func readGitdir(p string) ([]byte, error) {
	info, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission):
		return nil, nil
	case err != nil:
		return nil, gitdirError(p, err.Error())
	case !info.Mode().IsRegular():
		return nil, gitdirError(p, "is "+describeEntry(info.Mode())+", not a regular file, which git would block on or misread")
	}
	f, err := openGitdir(p)
	if errors.Is(err, fs.ErrPermission) {
		return nil, nil
	}
	if err != nil {
		return nil, gitdirError(p, err.Error())
	}
	defer f.Close()
	return readOpenedGitdir(p, f, info)
}

// readOpenedGitdir reads the opened `gitdir` at p, which must still be
// the regular file Lstat found, bounded.
func readOpenedGitdir(p string, f *os.File, info fs.FileInfo) ([]byte, error) {
	opened, err := f.Stat()
	if err != nil {
		return nil, gitdirError(p, err.Error())
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, gitdirError(p, "changed while it was being read")
	}
	content, err := io.ReadAll(io.LimitReader(f, maxGitdirSize+1))
	switch {
	case err != nil:
		return nil, gitdirError(p, err.Error())
	case len(content) > maxGitdirSize:
		return nil, gitdirError(p, fmt.Sprintf("is larger than %d bytes, far longer than a path", maxGitdirSize))
	case bytes.IndexByte(content, 0) >= 0:
		return nil, gitdirError(p, "holds a NUL byte, which no path does")
	}
	return content, nil
}

// gitdirError is the error of a `gitdir` file the engine cannot read as
// git does, with the way out: the record names a worktree that git
// commands would block on or misread too.
func gitdirError(p, problem string) error {
	return fmt.Errorf("the worktree record's file %s %s, so the repository's worktrees cannot be listed and every write is blocked; remove that file or its record directory, then run `git worktree prune` (or `git worktree remove --force <path>` for a worktree you no longer need)", p, problem)
}

// describeEntry names the kind of entry mode describes, one that is not a
// regular file.
func describeEntry(mode fs.FileMode) string {
	switch {
	case mode&fs.ModeSymlink != 0:
		return "a symlink"
	case mode.IsDir():
		return "a directory"
	case mode&fs.ModeNamedPipe != 0:
		return "a named pipe"
	case mode&(fs.ModeDevice|fs.ModeCharDevice) != 0:
		return "a device"
	}
	return "a special file"
}

// pathSyntax is how an OS reads a path: hostSyntax for the OS the engine
// runs on. Tests give Windows' rules on any OS.
type pathSyntax struct {
	isAbs       func(string) bool
	volumeName  func(string) string
	isSeparator func(byte) bool
}

var hostSyntax = pathSyntax{isAbs: filepath.IsAbs, volumeName: filepath.VolumeName, isSeparator: os.IsPathSeparator}

// gitdirKind is how a `gitdir` path is read.
type gitdirKind int

const (
	// gitdirAbsolute is a path git lists as it is.
	gitdirAbsolute gitdirKind = iota
	// gitdirRelative is a path git takes from the record's directory.
	gitdirRelative
)

// gitdirPath is the worktree path a `gitdir` file's content names, as git
// reads it: trailing white space (git's) and then `/.git` removed, and
// whether it is absolute or relative to the record. A path that is
// neither, on Windows one rooted without a drive (`/mnt/d/x`, which WSL's
// git writes into the same records) or one with a drive and no root
// (`D:x`), is an error: git for Windows would read it from the current
// drive, which the engine does not guess.
func gitdirPath(content string, syntax pathSyntax) (string, gitdirKind, error) {
	p := strings.TrimRight(content, gitSpace)
	p = strings.TrimSuffix(p, "/.git")
	switch {
	case syntax.isAbs(p):
		return p, gitdirAbsolute, nil
	case syntax.volumeName(p) != "" || (p != "" && syntax.isSeparator(p[0])):
		return "", 0, fmt.Errorf("its gitdir names %q, which is neither absolute nor plainly relative here (written by git on another OS?)", p)
	}
	return p, gitdirRelative, nil
}

// gitdirWorktree is the root of the worktree a record's `gitdir` content
// names: an absolute path cleaned, as git lists it, and a relative one
// resolved from the record's directory (see resolveFromRecord).
func gitdirWorktree(files fileSystem, recordDir, content string, syntax pathSyntax) (string, error) {
	p, kind, err := gitdirPath(content, syntax)
	if err != nil {
		return "", err
	}
	if kind == gitdirAbsolute {
		return filepath.Clean(filepath.FromSlash(p)), nil
	}
	return resolveFromRecord(files, recordDir, p)
}

// resolveFromRecord is rel taken from recordDir with every link followed,
// as git's strbuf_realpath_forgiving does: a `..` goes up from where the
// links before it lead, and the part from the first name that does not
// exist on is joined as written. A `..` in that part is an error: git
// takes it as text there, and text would undo a link the OS follows.
func resolveFromRecord(files fileSystem, recordDir, rel string) (string, error) {
	start, err := resolvePath(files, recordDir)
	if err != nil {
		return "", err
	}
	w := &walker{files: files, dangling: danglingFollowed}
	at := reached{path: start, kind: entryDir}
	parts := splitPath(rel)
	for i, part := range parts {
		if at.kind == entryFile && part != "." && part != ".." {
			return "", fmt.Errorf("its relative gitdir goes on below %s, which is not a directory", at.path)
		}
		if at, err = w.walk(at.path, []string{part}); err != nil {
			return "", fmt.Errorf("resolve its relative gitdir: %w", err)
		}
		if at.kind == entryMissing {
			return missingRest(at.path, parts[i+1:])
		}
	}
	return normalize(at.path)
}

// missingRest is the path of a relative gitdir from missing, the first
// part of it that does not exist, on: rest joined to it as written, which
// must hold no `..`.
func missingRest(missing string, rest []string) (string, error) {
	if slices.Contains(rest, "..") {
		return "", fmt.Errorf("its relative gitdir has a `..` after %s, which does not exist, so where it leads cannot be resolved", missing)
	}
	return normalize(filepath.Join(append([]string{missing}, rest...)...))
}

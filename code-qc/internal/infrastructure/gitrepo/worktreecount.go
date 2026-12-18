package gitrepo

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"millennium-code-qc/internal/infrastructure/strictfile"
)

// A worktree record, and a common directory's main checkout, count as
// folders agents can write only when they are what git takes for a
// worktree, as validate_worktree in git's worktree.c checks: the main
// checkout's `.git` is the common directory, and a linked worktree's `.git`
// is a gitfile that names its record. A record is a file anyone who can
// write the repository can forge, and one naming /usr/bin would otherwise
// make every tool there one the engine refuses, git included, which blocks
// every hook. The checks fail closed: what cannot be told counts.

// mainCounts reports whether the main checkout of the common directory
// common, a path with its links followed and named `.git`, counts: whether
// `<main>/.git`, which is common itself, is a directory. A common
// directory that is missing, as a `commondir` file naming any folder makes
// it, or is no directory, is no repository's; one that cannot be looked at
// counts.
func mainCounts(files fileSystem, common string) bool {
	kind, err := files.kind(common)
	return err != nil || kind == entryDir
}

// recordCounts reports whether the linked worktree root, which the record
// directory record names, counts. A root inside one of containers counts
// without a look at its `.git` (see contained); any other only when its
// `.git` names the record, or cannot be read (see gitfileCounts).
func recordCounts(files fileSystem, containers []string, record, root string) bool {
	return contained(files, containers, root) || gitfileCounts(files, record, root)
}

// counted are the folders of paths, and main unless it is "", with their
// links followed, that another folder can lie inside of (see contained):
// none that cannot be resolved, nor the root of a file system, which never
// counts (see toolpath.Tools.RefuseFolders).
func counted(files fileSystem, paths []string, main string) []string {
	if main != "" {
		paths = append(slices.Clip(paths), main)
	}
	var containers []string
	for _, p := range paths {
		real, err := resolvePath(files, p)
		if err == nil && filepath.Dir(real) != real {
			containers = append(containers, real)
		}
	}
	return containers
}

// contained reports whether root, a clean path, is one of containers,
// folders that count already, or lies inside one through directories that
// are no links: a tool there is refused as one in that folder, so root
// needs no look at its `.git`.
// The walk ends where a name is missing, since nothing below it exists to
// lead elsewhere; a link or a file on the way, root included, or a name
// that cannot be looked at, leaves root to gitfileCounts, so a record
// cannot make a link in the repository to /usr/bin count.
func contained(files fileSystem, containers []string, root string) bool {
	for _, container := range containers {
		if root == container {
			return true
		}
		rel, ok := strings.CutPrefix(root, container+string(filepath.Separator))
		if ok && plainBelow(files, container, rel) {
			return true
		}
	}
	return false
}

// plainBelow reports whether every name of rel, a clean relative path, from
// dir down, is a directory that is no link, up to the first that is
// missing.
func plainBelow(files fileSystem, dir, rel string) bool {
	for _, part := range splitPath(rel) {
		dir = filepath.Join(dir, part)
		kind, err := files.kind(dir)
		if err != nil || kind == entryFile || kind == entryLink {
			return false
		}
		if kind == entryMissing {
			return true
		}
	}
	return true
}

// gitfileCounts reports whether the linked worktree at root counts by its
// `.git`: links followed, it is a gitfile that names the record directory
// record, or it cannot be read (unreadable, special, oversized, holding a
// NUL or not a gitfile at all). It does not count when it is missing,
// reaches nothing, is a directory (a repository of its own) or names
// anything else. A pipe is never opened, so it cannot hold the hook.
func gitfileCounts(files fileSystem, record, root string) bool {
	dotGit, err := resolvePath(files, filepath.Join(root, ".git"))
	if err != nil {
		return !errors.As(err, new(*nothingThere))
	}
	kind, err := files.kind(dotGit)
	switch {
	case err != nil:
		return true
	case kind == entryFile:
		return readGitfile(files, dotGit, record, root)
	}
	return false
}

// readGitfile reads the gitfile at dotGit, of the worktree at root, and
// reports whether it names record or cannot be read.
func readGitfile(files fileSystem, dotGit, record, root string) bool {
	content, err := strictfile.ReadRegular(dotGit, maxGitdirSize)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return false
	}
	if err != nil || bytes.IndexByte(content, 0) >= 0 {
		return true
	}
	return namesRecord(files, record, root, string(content), hostSyntax)
}

// namesRecord reports whether the gitfile content of the worktree at root
// names record, or what it names cannot be told. Git reads a gitfile as
// `gitdir: <path>` with its line end removed, the path relative to the
// worktree unless absolute, and compares where it leads, its links
// followed, with the record's real path. Here the walk first follows both
// from what it read already, which a gitfile that names its record by the
// record's own path, as git writes it, leaves at one more look; when the
// two do not meet, the OS follows them and compares them by identity. A
// path syntax reads as neither absolute nor plainly relative, on Windows
// `/mnt/d/x` or `D:x`, cannot be told (see gitdirPath).
func namesRecord(files fileSystem, record, root, content string, syntax pathSyntax) bool {
	named, ok := strings.CutPrefix(content, "gitdir: ")
	named = strings.TrimRight(named, "\r\n")
	if !ok || named == "" {
		return true
	}
	if !syntax.isAbs(named) {
		if syntax.volumeName(named) != "" || syntax.isSeparator(named[0]) {
			return true
		}
		named = root + string(filepath.Separator) + named
	}
	return walksToRecord(files, named, record) || sameAsRecord(named, record)
}

// walksToRecord reports whether named and record, absolute paths, lead to
// the same directory as the walk follows them, a `..` taken from where the
// links before it lead. It is only ever a shortcut to yes: a walk that
// fails or ends elsewhere leaves the answer to sameAsRecord.
func walksToRecord(files fileSystem, named, record string) bool {
	at, err := (&walker{files: files, dangling: danglingUnknown}).resolve(named)
	if err != nil || at.kind != entryDir {
		return false
	}
	recorded, err := (&walker{files: files, dangling: danglingUnknown}).resolve(record)
	return err == nil && recorded.path == at.path
}

// sameAsRecord reports whether named, as the OS follows it, is the
// directory record, or that cannot be told.
func sameAsRecord(named, record string) bool {
	target, err := os.Stat(named)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return false
	}
	recorded, recordErr := os.Stat(record)
	if err != nil || recordErr != nil {
		return true
	}
	return os.SameFile(target, recorded)
}

// recordOrigin is why the worktree root counts that record names, with the
// way out for one that should not (see toolpath.Folder).
func recordOrigin(record, root string) string {
	return fmt.Sprintf("the worktree record %s names it as a worktree of the repository; if it is not a worktree you use, remove it (`git worktree remove --force %s`, or delete the record and run `git worktree prune`)", record, root)
}

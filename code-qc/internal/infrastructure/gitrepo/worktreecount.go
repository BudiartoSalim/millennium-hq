package gitrepo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"millennium-code-qc/internal/domain"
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
// reaches nothing, goes through a per-process path (see unwalkedCounts),
// is a directory (a repository of its own) or names anything else. A pipe
// is never opened, so it cannot hold the hook.
func gitfileCounts(files fileSystem, record, root string) bool {
	gitfile := filepath.Join(root, ".git")
	dotGit, err := resolvePath(files, gitfile)
	if err != nil {
		return unwalkedCounts(gitfile, err)
	}
	kind, err := files.kind(dotGit)
	switch {
	case err != nil:
		return true
	case kind == entryFile:
		return gitfileNamesRecord(files, dotGit, record, root)
	}
	return false
}

// unwalkedCounts reports whether the worktree counts whose gitfile, at
// gitfile, the walk failed to follow with err. It does not when the path
// goes through a per-process path, which the engine would follow in its
// own process (SR-20), or reaches nothing. Otherwise the OS tells: it does
// not when nothing is there, and counts when something is, or that cannot
// be told.
func unwalkedCounts(gitfile string, err error) bool {
	if errors.As(err, new(*perProcessPath)) || errors.As(err, new(*nothingThere)) {
		return false
	}
	_, err = os.Stat(gitfile)
	return !absent(err)
}

// absent reports whether err, from looking at a path, says that nothing is
// there: the path is missing, or goes on below a file.
func absent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// gitfileNamesRecord reads the gitfile at dotGit, of the worktree at root,
// and reports whether it names record, or what it names cannot be told
// (see readGitfile). A relative path is taken from root, as git takes it.
func gitfileNamesRecord(files fileSystem, dotGit, record, root string) bool {
	named, kind, err := readGitfile(dotGit, hostSyntax)
	switch {
	case absent(err):
		return false
	case err != nil || kind == pathUnknown:
		return true
	case kind == pathRelative:
		named = root + string(filepath.Separator) + named
	}
	return namesRecord(files, named, record)
}

// namesRecord reports whether named, the absolute path a gitfile names,
// leads to record, or that cannot be told. Git compares where it leads,
// its links followed, with the record's real path. Here the walk first
// follows both from what it read already, which a gitfile that names its
// record by the record's own path, as git writes it, leaves at one more
// look; when the two do not meet, the OS follows them and compares them by
// identity. A path through a per-process path names nothing (SR-20).
func namesRecord(files fileSystem, named, record string) bool {
	at, err := (&walker{files: files, dangling: danglingUnknown}).resolve(named)
	switch {
	case errors.As(err, new(*perProcessPath)):
		return false
	case err == nil && at.kind == entryDir && walksTo(files, record, at.path):
		return true
	}
	return sameAsRecord(named, record)
}

// walksTo reports whether the walk follows record, an absolute path, to
// dir. It is only ever a shortcut to yes: a walk that fails or ends
// elsewhere leaves the answer to sameAsRecord.
func walksTo(files fileSystem, record, dir string) bool {
	recorded, err := (&walker{files: files, dangling: danglingUnknown}).resolve(record)
	return err == nil && recorded.path == dir
}

// sameAsRecord reports whether named, as the OS follows it, is the
// directory record, or that cannot be told.
func sameAsRecord(named, record string) bool {
	target, err := os.Stat(named)
	if absent(err) {
		return false
	}
	recorded, recordErr := os.Stat(record)
	if err != nil || recordErr != nil {
		return true
	}
	return os.SameFile(target, recorded)
}

// maxPathShown is how many characters of a path a message shows.
const maxPathShown = 200

// recordOrigin is why the worktree root counts that record names, with the
// way out for one that should not (see toolpath.Folder). Both paths come
// from files agents can write, so they are shown quoted, escaped and
// bounded.
func recordOrigin(record, root string) string {
	return fmt.Sprintf("the worktree record %s names it as a worktree of the repository; if it is not a worktree you use, remove it (`git worktree remove --force %s`, or delete the record and run `git worktree prune`)",
		domain.QuoteUntrusted(record, maxPathShown), domain.QuoteUntrusted(root, maxPathShown))
}

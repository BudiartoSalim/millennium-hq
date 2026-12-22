package gitrepo

import (
	"fmt"
	"path/filepath"
	"strings"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// movedReason is why git's answer is not the repository the engine found.
type movedReason int

const (
	// movedByEnvironment: GIT_DIR or GIT_WORK_TREE is set.
	movedByEnvironment movedReason = iota
	// movedWithoutAnchor: git found a repository where the engine found no
	// `.git` entry.
	movedWithoutAnchor
	// movedWorkTree: git's top level is another folder (core.worktree).
	movedWorkTree
	// movedUnknownGitDir: where the anchor's `.git` leads cannot be told.
	movedUnknownGitDir
	// movedGitDir: git's git directory or common directory is another.
	movedGitDir
)

// movedError says that git takes the repository, or its working tree,
// from somewhere other than where the engine found it, and how to fix
// that. Every path comes from files or variables agents can set, so each
// is shown quoted, escaped and bounded (SR-23e).
type movedError struct {
	anchor    anchor
	found     located
	variables []string
	reason    movedReason
	// cause is git's own failure, when git could not find the repository
	// at all (see anchor.failedByEnvironment), or nil.
	cause error
}

func (e *movedError) Unwrap() error { return port.ErrMovedRepository }

func (e *movedError) Error() string {
	head := "git does not take this repository from where the engine found it, so the engine would check another tree than git does: "
	switch e.reason {
	case movedByEnvironment:
		return head + e.byEnvironment() + e.gitSaid()
	case movedWithoutAnchor:
		return head + fmt.Sprintf("git found the repository of %s, but no folder at or above where it ran holds a `.git` entry the engine could find (%v)", quote(e.found.top), e.anchor.err)
	case movedWorkTree:
		return head + e.byWorkTree()
	case movedUnknownGitDir:
		return head + fmt.Sprintf("where the `.git` of %s leads cannot be told, so git's git directory %s cannot be checked against it: %v", quote(e.anchor.root), quote(e.found.gitDir), e.anchor.err)
	}
	return head + fmt.Sprintf("git's git directory %s and common directory %s are not %s and %s, where the `.git` of %s leads; GIT_COMMON_DIR in the environment, or a `.git` file or `commondir` changed while the engine read it, can do that",
		quote(e.found.gitDir), quote(e.found.commonDir), quote(e.anchor.gitDir), quote(e.anchor.commonDir), quote(e.anchor.root))
}

// byEnvironment is the message for GIT_DIR or GIT_WORK_TREE set (U-26).
func (e *movedError) byEnvironment() string {
	return fmt.Sprintf("%s set in the environment the engine was started with, so git takes the repository from there, whatever folder holds the `.git` of the working directory (here %s). "+
		"Start the Claude Code or pi session without them: from a shell where neither GIT_DIR nor GIT_WORK_TREE is set (`env -u GIT_DIR -u GIT_WORK_TREE claude`), not from a git hook or a tool that sets them (such as vcsh)",
		strings.Join(e.variables, " and "), quote(e.anchor.root))
}

// gitSaid is git's own failure, when it is part of the message.
func (e *movedError) gitSaid() string {
	if e.cause == nil {
		return ""
	}
	return ". Git failed with them: " + domain.QuoteUntrusted(e.cause.Error(), maxGitSaid)
}

// maxGitSaid bounds how much of git's failure the message shows.
const maxGitSaid = 1000

// byWorkTree is the message for a top level that is another folder: what
// sets it, where, and how to remove it.
func (e *movedError) byWorkTree() string {
	gitDir, commonDir := e.anchor.gitDir, e.anchor.commonDir
	if gitDir == "" {
		gitDir, commonDir = e.found.gitDir, e.found.commonDir
	}
	return fmt.Sprintf("git takes the working tree from %s, not %s, the folder whose `.git` the engine found. core.worktree sets that, in %s or, with extensions.worktreeConfig, in %s. "+
		"Remove it (`git config --unset core.worktree`, and `git config --worktree --unset core.worktree`). While core.worktree names a folder that is missing, git refuses every command, git config included: then delete the worktree line of that file by hand",
		quote(e.found.top), quote(e.anchor.root), quote(filepath.Join(commonDir, "config")), quote(filepath.Join(gitDir, "config.worktree")))
}

// quote shows a path from a file or variable agents can set.
func quote(p string) string { return domain.QuoteUntrusted(p, maxPathShown) }

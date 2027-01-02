package domain

import (
	"path"
	"strings"
)

// ChangeKind says how a file differs from the base revision.
type ChangeKind string

// Change kinds. A rename is reported as a deletion plus an addition.
const (
	ChangeAdded    ChangeKind = "added"
	ChangeModified ChangeKind = "modified"
	ChangeDeleted  ChangeKind = "deleted"
)

// ChangedFile is one entry of a change set. Path is relative to the
// repository root and uses forward slashes.
type ChangedFile struct {
	Path string
	Kind ChangeKind
}

// ChangeSet is what the gates check: the files and the revision they are
// compared against. An empty Base means there is no "before": an audit, which
// holds every file to the full rules.
type ChangeSet struct {
	Base  string
	Files []ChangedFile
	// LeftOut are the directories git lists that hold no file of this
	// repository, sorted by path. The use cases decide whether each may be
	// left out (see Config.OverlappingComponent).
	LeftOut []LeftOut
	// Hidden are the tracked files the index marks to hide from the diff,
	// sorted by path. The gates check none of their changes, so they are an
	// error, not a finding: no config switches the check off, and the use
	// cases decide which of them block (see usecase.checkHidden).
	Hidden []HiddenFile
}

// HiddenMark says how the index hides a tracked file from the diff.
type HiddenMark string

// The marks. All hide a file's changes from the diff and from `git add`.
const (
	// HiddenAssumeUnchanged is a file marked assume-unchanged.
	HiddenAssumeUnchanged HiddenMark = "assume-unchanged"
	// HiddenSkipWorktree is a file marked skip-worktree; sparse checkout
	// marks the files it leaves out the same way.
	HiddenSkipWorktree HiddenMark = "skip-worktree"
	// HiddenSkipWorktreeAssumeUnchanged is a file carrying both marks, which
	// git tags with the lower-case s. The assume-unchanged mark always
	// hides, so the sparse exemption never applies to it.
	HiddenSkipWorktreeAssumeUnchanged HiddenMark = "skip-worktree+assume-unchanged"
)

// HiddenMarks lists every mark.
func HiddenMarks() []HiddenMark {
	return []HiddenMark{HiddenAssumeUnchanged, HiddenSkipWorktree, HiddenSkipWorktreeAssumeUnchanged}
}

// HiddenFile is a tracked file the index hides from the diff. Path is
// relative to the repository root and uses forward slashes.
type HiddenFile struct {
	Path string
	Mark HiddenMark
}

// WorkingFiles is every file in the working tree that the gates can read,
// tracked or not ignored, and the directories git lists that hold none of
// this repository's files.
type WorkingFiles struct {
	Paths   []string
	LeftOut []LeftOut
}

// LeftOutReason says why a directory git lists holds no file of this
// repository.
type LeftOutReason string

// Reasons to leave a directory out.
const (
	// LeftOutNestedRepository is an untracked directory holding a
	// repository of its own: git lists the directory, never its files.
	LeftOutNestedRepository LeftOutReason = "nested-repository"
	// LeftOutGitlink is a submodule's entry: a commit of another
	// repository, whose files are that repository's.
	LeftOutGitlink LeftOutReason = "gitlink"
)

// LeftOutReasons lists every reason.
func LeftOutReasons() []LeftOutReason {
	return []LeftOutReason{LeftOutNestedRepository, LeftOutGitlink}
}

// LeftOut is a directory that holds no file of this repository for the
// gates to read. Path is relative to the repository root, without a
// trailing slash.
type LeftOut struct {
	Path   string
	Reason LeftOutReason
}

// LanguageOf maps a path to the language whose checks apply to it, by
// extension. Extensionless scripts need DetectLanguage.
func LanguageOf(p string) (Language, bool) {
	switch strings.ToLower(path.Ext(p)) {
	case ".go":
		return LanguageGo, true
	case ".ts", ".tsx", ".mts", ".cts":
		return LanguageTypeScript, true
	case ".py":
		return LanguagePython, true
	case ".sh", ".bash":
		return LanguageShell, true
	}
	return "", false
}

// DetectLanguage is LanguageOf plus the shebang of extensionless files, so a
// script such as bin/deploy with "#!/usr/bin/env bash" is checked as shell.
// head is the start of the file; the first line is enough.
func DetectLanguage(p string, head []byte) (Language, bool) {
	if lang, ok := LanguageOf(p); ok {
		return lang, true
	}
	if path.Ext(p) != "" {
		return "", false
	}
	if _, ok := ShellDialect(head); ok {
		return LanguageShell, true
	}
	return "", false
}

// ShellDialect reads a shell shebang ("#!/bin/sh", "#!/usr/bin/env bash")
// and returns the interpreter name, or false when there is none.
func ShellDialect(head []byte) (string, bool) {
	line, _, _ := strings.Cut(string(head), "\n")
	if !strings.HasPrefix(line, "#!") {
		return "", false
	}
	fields := strings.Fields(strings.TrimPrefix(line, "#!"))
	if len(fields) == 0 {
		return "", false
	}
	interpreter := path.Base(fields[0])
	if interpreter == "env" {
		args := fields[1:]
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			args = args[1:]
		}
		if len(args) == 0 {
			return "", false
		}
		interpreter = path.Base(args[0])
	}
	return interpreter, isShell(interpreter)
}

// isShell reports whether interpreter is a shell shellcheck understands.
func isShell(interpreter string) bool {
	switch interpreter {
	case "sh", "bash", "dash", "ksh":
		return true
	}
	return false
}

// IsRepoRelative reports whether p is a clean path inside the repository:
// non-empty, relative, forward slashes only, and free of "." and ".."
// segments and NUL bytes. Paths from git are checked with it before use.
func IsRepoRelative(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
		return false
	}
	for _, segment := range strings.Split(p, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

package usecase

import (
	"errors"
	"fmt"
	"strings"

	"millennium-code-qc/internal/domain"
)

// ErrHiddenFile means a tracked file is marked to hide its changes from the
// diff, so the gates would check none of them. It is an error, not a
// finding: no config switches the check off (D1).
var ErrHiddenFile = errors.New("tracked files marked to hide their changes from the diff")

// maxNamedHidden is how many marked files the message names; the rest are
// counted, so thousands of marks cannot flood it (SR-5, T10).
const maxNamedHidden = 10

// checkHidden refuses the marked files a gate would check none of, except
// the ones the config excludes: an excluded file is not code the gates
// check, and D1 lets its owner keep the mark (AC-4).
func checkHidden(cfg domain.Config, hidden []domain.HiddenFile) error {
	var kept []domain.HiddenFile
	for _, h := range hidden {
		if !cfg.Excluded(h.Path) {
			kept = append(kept, h)
		}
	}
	return hiddenProblem(kept)
}

// hiddenProblem refuses every marked file it is given, excluded or not:
// scope checks every changed path, and a marked file is one the diff hides,
// so scope must not miss it (AC-4). A file carrying both marks needs both
// commands cleared: clearing one may leave the other blocking (SEC-1).
func hiddenProblem(hidden []domain.HiddenFile) error {
	if len(hidden) == 0 {
		return nil
	}
	return fmt.Errorf("%w:%s\nThe mark may be yours: ask before clearing it, and do not commit that file.\nTo clear a mark, put the file's name where <file> is and run the command for the mark it carries, and both when a file carries two, since clearing one may leave the other blocking:\n  git update-index --no-assume-unchanged <file>\n  git update-index --no-skip-worktree <file>",
		ErrHiddenFile, describeHidden(hidden))
}

// describeHidden lists the marked files, at most maxNamedHidden of them by
// name and the rest counted. A name is quoted, so one holding a command
// substitution, a backtick or a newline cannot run from the message, and no
// name enters the commands the message shows: they name <file> (SR-5, T7).
func describeHidden(hidden []domain.HiddenFile) string {
	var b strings.Builder
	named := min(len(hidden), maxNamedHidden)
	for _, h := range hidden[:named] {
		fmt.Fprintf(&b, "\n  %q (%s)", h.Path, h.Mark)
	}
	if rest := len(hidden) - named; rest > 0 {
		fmt.Fprintf(&b, "\n  and %d more", rest)
	}
	return b.String()
}

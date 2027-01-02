package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"millennium-code-qc/internal/domain"
)

// hiddenFiles lists the tracked files the index marks to hide from the
// diff, in one `git ls-files -v -z` (E-9: 4 ms on 20,000 files). A mark
// hides the file's changes from every diff and from `git add`, so the gates
// would check none of them while the index keeps the file and every commit
// keeps it (T3). Only marked paths are validated: an unmarked tracked file,
// backslash in its name or not, changes nothing here (SR-6), and the
// listings that carry changes refuse such names as they always have.
func (r *Repository) hiddenFiles(ctx context.Context) ([]domain.HiddenFile, error) {
	out, err := r.git(ctx, maxListing, "ls-files", "-v", "-z")
	if err != nil {
		return nil, fmt.Errorf("list the index's marks: %w", err)
	}
	entries, err := parseMarks(out)
	if err != nil {
		return nil, err
	}
	return r.keepHidden(ctx, entries)
}

// markedEntry is one index entry with the mark it carries, if any.
type markedEntry struct {
	path string
	mark domain.HiddenMark
}

// parseMarks reads `git ls-files -v -z` output: per entry a tag, a space,
// the path and a NUL. The tags git prints for an index listing are H
// (cached), h (assume-unchanged), S and s (skip-worktree), and M (unmerged,
// one per stage): git refuses to mark an unmerged path, the diff still
// lists it as changed, and resolving the conflict clears the mark, so M
// hides nothing. Any other tag is output this parser does not know, and is
// refused rather than guessed at (SR-3). A marked path is checked like any
// listed path; an unmarked one is left as git wrote it (SR-6).
func parseMarks(out []byte) ([]markedEntry, error) {
	var entries []markedEntry
	for _, field := range splitNUL(out) {
		if len(field) < 2 || field[1] != ' ' {
			return nil, fmt.Errorf("unexpected git ls-files output: %q, want a tag, a space and a path", field)
		}
		tag, path := field[0], field[2:]
		mark, ok := markOf(tag)
		if !ok {
			return nil, fmt.Errorf("unexpected git ls-files tag %q for %q", tag, path)
		}
		if mark == "" {
			continue
		}
		p, err := checkedPath(path)
		if err != nil {
			return nil, err
		}
		entries = append(entries, markedEntry{path: p, mark: mark})
	}
	return entries, nil
}

// markOf maps the tag git prints for an entry to the mark it carries, and
// says whether git prints the tag at all.
func markOf(tag byte) (domain.HiddenMark, bool) {
	switch tag {
	case 'H', 'M':
		return "", true
	case 'h':
		return domain.HiddenAssumeUnchanged, true
	case 'S', 's':
		return domain.HiddenSkipWorktree, true
	}
	return "", false
}

// keepHidden decides which marked entries hide a file from the diff. An
// assume-unchanged mark always does. A skip-worktree mark does too, unless
// sparse checkout is on and nothing is on disk at the path: sparse checkout
// marks the files it leaves out the same way, and an ordinary sparse
// checkout passes (E-7, AC-3); a marked file deleted under sparse checkout
// stays in the index and a commit keeps it, the accepted cost (D2). A
// directory at the path counts as present; a sandbox device, which stands
// where a protected path's file is absent, counts as absent.
func (r *Repository) keepHidden(ctx context.Context, entries []markedEntry) ([]domain.HiddenFile, error) {
	sparse, err := r.sparseIfMarked(ctx, entries)
	if err != nil {
		return nil, err
	}
	var hidden []domain.HiddenFile
	for _, e := range entries {
		keep, err := r.hidesDiff(e, sparse)
		if err != nil {
			return nil, err
		}
		if keep {
			hidden = append(hidden, domain.HiddenFile{Path: e.path, Mark: e.mark})
		}
	}
	slices.SortFunc(hidden, func(a, b domain.HiddenFile) int { return strings.Compare(a.Path, b.Path) })
	return hidden, nil
}

// sparseIfMarked reads core.sparseCheckout when an entry carries the
// skip-worktree mark, and false when none does: an assume-unchanged mark is
// never sparse checkout's, and the read costs a git call.
func (r *Repository) sparseIfMarked(ctx context.Context, entries []markedEntry) (bool, error) {
	for _, e := range entries {
		if e.mark == domain.HiddenSkipWorktree {
			return r.sparseCheckout(ctx)
		}
	}
	return false, nil
}

// hidesDiff reports whether e's mark hides the file from the diff: an
// assume-unchanged mark always does, and a skip-worktree mark does too,
// unless sparse checkout is on and nothing is on disk at the path.
func (r *Repository) hidesDiff(e markedEntry, sparse bool) (bool, error) {
	if e.mark == domain.HiddenAssumeUnchanged || !sparse {
		return true, nil
	}
	return r.onDisk(e.path)
}

// onDisk reports whether something is at p: a file, empty or not, or a
// directory. A special file is not: the sandbox's device stands where a
// protected path's file is absent, so it reads as absent.
func (r *Repository) onDisk(p string) (bool, error) {
	state, err := r.inspect(p)
	if err != nil {
		return false, err
	}
	return state.present(), nil
}

// sparseCheckout reports whether core.sparseCheckout is true. Git parses
// the setting itself (--bool): an unset key answers exit 1, which reads as
// git's own default, false; a value git cannot read as a boolean fails the
// call, and the check blocks on it rather than guess (SR-3).
func (r *Repository) sparseCheckout(ctx context.Context) (bool, error) {
	out, err := r.git(ctx, maxLineOutput, "config", "--bool", "--get", "core.sparseCheckout")
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read core.sparseCheckout: %w", err)
	}
	switch strings.TrimRight(string(out), "\r\n") {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("git printed %q for core.sparseCheckout, want true or false", out)
}

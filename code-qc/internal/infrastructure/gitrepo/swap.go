package gitrepo

import (
	"path/filepath"
	"strings"

	"millennium-code-qc/internal/infrastructure/strictfile"
)

// A subagent working in a linked worktree of the project is checked there
// on its own Stop, and not in the project's checkout, whose unrelated work
// would block it (U-30). Git takes a gitfile and its `commondir` without
// checking the record's back link, so "the same common directory" proves
// nothing: two small files in any folder agents write make one (T1). So the
// worktree takes the project's place only when the project's own record
// for it says so, each step by file identity and through the strict
// reader, and anything that cannot be told keeps the project checked.
// This is not SR-17's rule, which counts an unreadable record as one that
// makes its folder writable: here an unreadable record never helps.

// Swappable reports whether the directory's repository is a linked
// worktree of the project's nearest repository whose record points back
// (SR-24c): its git directory is an entry of the project's
// `<common>/worktrees`, listed strictly, that is no link; that record's
// `commondir` leads to the project's common directory; and its `gitdir`
// names the worktree's `.git`. Whether the worktree is opted in at its
// HEAD, the last condition, is the caller's to tell once it is open.
func (s *Session) Swappable() bool {
	if len(s.project) == 0 {
		return false
	}
	project, here := s.project[0], s.here
	if project.err != nil || here.err != nil || here.root == "" || s.folders.ids.same(project.root, here.root) {
		return false
	}
	record, ok := s.recordOf(project.commonDir, here.gitDir)
	return ok && s.recordPointsBack(record, project.commonDir, here.root)
}

// recordOf is the entry of common's worktree records that is, by
// identity, the git directory gitDir, and whether there is one: a
// directory, not a link, in a listing read strictly.
func (s *Session) recordOf(common, gitDir string) (string, bool) {
	records := filepath.Join(common, "worktrees")
	entries, err := strictfile.ReadDir(records, maxWorktreeRecords)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		record := filepath.Join(records, entry.Name())
		if entry.IsDir() && s.folders.ids.same(record, gitDir) {
			return record, true
		}
	}
	return "", false
}

// recordPointsBack reports whether the record's `commondir` leads to
// common and its `gitdir` names root's `.git`, each by identity. A file
// missing, unreadable, special or holding a path that cannot be told is a
// no.
func (s *Session) recordPointsBack(record, common, root string) bool {
	commondir := filepath.Join(record, "commondir")
	content, err := strictfile.ReadRegular(commondir, maxGitdirSize)
	if err != nil {
		return false
	}
	target, kind := heldPath(string(content), hostSyntax)
	led, err := pathIn(s.folders.files, record, commondir, target, kind)
	if err != nil || !s.folders.ids.same(led, common) {
		return false
	}
	content, err = readGitdir(filepath.Join(record, "gitdir"))
	if err != nil || len(content) == 0 {
		return false
	}
	named, kind := heldPath(strings.TrimRight(string(content), gitSpace), hostSyntax)
	named, err = pathIn(s.folders.files, record, record, named, kind)
	return err == nil && s.folders.ids.same(named, filepath.Join(root, ".git"))
}

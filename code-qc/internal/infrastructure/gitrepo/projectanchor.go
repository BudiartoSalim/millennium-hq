package gitrepo

import (
	"path/filepath"
	"strings"
)

// A session's hooks are anchored on the project's repository as well as
// the working directory's (SR-24, U-25): an agent can make a repository of
// its own inside the project (`git init nested`) and work from there, and
// the Stop gate would then check only that one, which the project's config
// does not reach, and the guard would see a repository that is not opted
// in. So a repository inside the project's working tree stands for the
// working directory only when it is the project's own: the project's
// repository, one of its worktrees (such as `.claude/worktrees/x`), or one
// of its submodules. Any other leaves the hook, and a command run with
// CLAUDE_PROJECT_DIR set, on the project's repository.

// target is the repository a hook or command run in dir is about, and the
// directory git is asked in: the one around dir, asked in dir, unless dir
// lies inside the project's working tree in a repository that is not the
// project's own; then the project's, asked in its folder.
func (a *agentFolders) target(dir string) (anchor, string) {
	if a.project.root == "" || !a.insideProject() || a.ownedByProject() {
		return a.here, dir
	}
	return a.project, a.project.root
}

// insideProject reports whether the directory lies inside the project's
// working tree, as named or with its links followed: a link inside the
// project to a repository elsewhere does not lead out of it.
func (a *agentFolders) insideProject() bool {
	return within(a.start, a.project.root) || within(a.start, a.projectDir) ||
		a.here.root != "" && within(a.here.root, a.project.root)
}

// ownedByProject reports whether the repository around the directory is
// the project's own: the project's repository itself, one of its
// worktrees, which share its common directory, or one of its submodules,
// whose git directory git keeps in the `modules` folder of the project's
// common directory. Directories are compared by identity; one that cannot
// be told is not the project's.
func (a *agentFolders) ownedByProject() bool {
	here, project := a.here, a.project
	switch {
	case here.root == "":
		return false
	case a.ids.same(here.root, project.root):
		return true
	case here.commonDir == "" || project.commonDir == "":
		return false
	}
	return a.ids.same(here.commonDir, project.commonDir) || within(here.commonDir, filepath.Join(project.commonDir, "modules"))
}

// within reports whether p, a clean absolute path, is dir or lies below
// it, as named.
func within(p, dir string) bool {
	return dir != "" && (p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator)))
}

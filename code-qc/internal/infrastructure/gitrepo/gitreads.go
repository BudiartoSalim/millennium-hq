package gitrepo

import (
	"path/filepath"
	"slices"

	"millennium-code-qc/internal/infrastructure/starter"
)

// gitReads is the repository a git call reads, as far as the engine knows
// it: its root and its git directory and common directory, each "" when
// unknown. A call that reaches its deadline names the named pipes,
// devices and sockets found among the files git reads there (SR-22g).
type gitReads struct {
	root, gitDir, commonDir string
}

// reads is what the engine knows, from files, of the repository at a
// before git first runs.
func (a anchor) reads() gitReads {
	return gitReads{root: a.root, gitDir: a.gitDir, commonDir: a.commonDir}
}

// gitDirFiles are the files of its own that git reads in a git directory
// and a common directory. A linked worktree's `.git` is a file, so the
// starter, which looks for them under the root's `.git`, would not find
// them there: they are named in the real directories.
var gitDirFiles = []string{"HEAD", "config", "commondir", "index", "packed-refs", filepath.Join("info", "exclude")}

// inputs are the starter's Inputs of a git call run in dir with args: the
// repository's root, or dir where that is unknown; the files git reads in
// the git directory and common directory; dir itself, so that the
// `.gitignore` and `.gitattributes` on its way are looked at; and the
// paths after `--`, the files the caller asks about.
func (g gitReads) inputs(dir string, args []string) starter.Inputs {
	root := g.root
	if root == "" {
		root = dir
	}
	var paths []string
	for _, folder := range []string{g.gitDir, g.commonDir} {
		if folder == "" {
			continue
		}
		for _, name := range gitDirFiles {
			paths = append(paths, filepath.Join(folder, name))
		}
	}
	paths = append(paths, dir)
	if dashes := slices.Index(args, "--"); dashes >= 0 {
		paths = append(paths, args[dashes+1:]...)
	}
	return starter.Inputs{Root: root, Paths: paths}
}

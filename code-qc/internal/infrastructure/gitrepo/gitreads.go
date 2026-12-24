package gitrepo

import (
	"path/filepath"
	"slices"
	"strings"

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
// and a common directory. A linked worktree's `.git` is a file, so they are
// named in the real directories.
var gitDirFiles = []string{"HEAD", "config", "commondir", "index", "packed-refs", filepath.Join("info", "exclude")}

// ignoreFiles are the files git reads in each folder on its way to a path.
var ignoreFiles = []string{".gitignore", ".gitattributes"}

// maxNamedFiles bounds the files one git call's Inputs name, as the
// starter bounds what one timeout looks at.
const maxNamedFiles = 4096

// inputs are the starter's Inputs of a git call run in dir with args. The
// starter looks only at what they name (SR-22g, MR-3), so they name every
// file git may wait on: the files git reads in the git directory and
// common directory; dir and the paths after `--`, the files the caller
// asks about; the `.gitignore` and `.gitattributes` in each folder from the
// repository's root down to each of them; and, for a call that walks the
// working tree, the root as a tree, so that a timeout finds a special file
// anywhere in it (CR-5), in every folder git enters: all but `.git`
// (round 4's CR-3). A tree's listing is bounded, so in a large
// repository it may never reach the ignore file on a changed path: that is
// why those are named as well.
func (g gitReads) inputs(dir string, args []string) starter.Inputs {
	root := g.root
	if root == "" {
		root = dir
	}
	asked := []string{dir}
	if dashes := slices.Index(args, "--"); dashes >= 0 {
		asked = append(asked, args[dashes+1:]...)
	}
	paths := slices.Concat(g.gitFiles(root), asked)
	for _, path := range asked {
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		for _, folder := range foldersOn(root, path) {
			for _, name := range ignoreFiles {
				paths = append(paths, filepath.Join(folder, name))
			}
		}
	}
	in := starter.Inputs{Root: root, Paths: paths[:min(len(paths), maxNamedFiles)], Skip: starter.SkipGitDir}
	if walksTree(args) {
		in.Trees = []string{root}
	}
	return in
}

// gitFiles are the files git reads in the git directory and common
// directory, or in root's own while neither is known.
func (g gitReads) gitFiles(root string) []string {
	folders := []string{g.gitDir, g.commonDir}
	if g.gitDir == "" && g.commonDir == "" {
		folders = []string{filepath.Join(root, ".git")}
	}
	var files []string
	for _, folder := range folders {
		if folder == "" {
			continue
		}
		for _, name := range gitDirFiles {
			files = append(files, filepath.Join(folder, name))
		}
	}
	return files
}

// foldersOn are the folders from root down to path, path itself included,
// which may be a folder: none when path is outside root. Nothing is looked
// at here, so building a call's Inputs costs no file system access; a path
// that is a file names ignore files below it that do not exist, which a
// timeout's probe finds missing.
func foldersOn(root, path string) []string {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	folders := []string{root}
	dir := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "." {
			continue
		}
		dir = filepath.Join(dir, part)
		folders = append(folders, dir)
	}
	return folders
}

// walksTree reports whether git run with args reads the whole working
// tree: `status`, `ls-files` listing untracked files, and a `diff` against
// the working tree with no paths after `--`, which looks at every tracked
// file.
func walksTree(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "status":
		return true
	case "ls-files":
		return slices.ContainsFunc(args[1:], func(a string) bool { return a == "-o" || a == "--others" })
	case "diff":
		dashes := slices.Index(args, "--")
		return !slices.Contains(args, "--cached") && (dashes < 0 || dashes == len(args)-1)
	}
	return false
}

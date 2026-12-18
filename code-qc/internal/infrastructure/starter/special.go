package starter

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/strictfile"
)

// Inputs are what a program reads where agents can write: the repository
// at Root, "" for none; Paths, files and folders it reads besides its own
// folder and its arguments, absolute or relative to Root (for git, the
// changed paths); and Trees, folders it loads whole with the folders below
// them, as go vet ./... loads a module's packages and tsc a project. A
// timeout's message names each special file found among them (see
// SpecialFiles).
type Inputs struct {
	Root  string
	Paths []string
	Trees []string
}

// gitFiles are the files of git's own in a repository that git, and every
// program that asks it, reads (SR-22g).
var gitFiles = []string{".git/HEAD", ".git/config", ".git/commondir", ".git/index", ".git/packed-refs", ".git/info/exclude"}

// ignoreFiles are the files git reads in each folder on a path.
var ignoreFiles = []string{".gitignore", ".gitattributes"}

// maxLooks bounds the files one probe looks at, and maxTreeTime how long
// it lists Trees: the probe runs only once a program reached its
// deadline, out of the time the hook keeps for its answer, and listing a
// folder of a Windows drive from WSL takes milliseconds.
const (
	maxLooks    = 4096
	maxTreeTime = time.Second
)

// SpecialFiles are the named pipes, devices and sockets among the files a
// program that timed out may have waited on (SR-22g): git's files in the
// repository at in.Root (see gitFiles); each of in.Paths, and the
// .gitignore and .gitattributes files in every folder from the root down
// to each path, and in a path that is a folder; and the entries of
// in.Trees and of the folders below them (see treeSpecials). Each is
// looked at without being opened or followed, so a probe cannot hang on
// what it finds; at most maxLooks are. Paths and trees are absolute or
// relative to the root; a path outside it is looked at alone. A linked
// worktree's .git is a file, so git's files are not found under it: a
// caller that knows the git directory gives its files in paths.
func SpecialFiles(in Inputs) []domain.SpecialFile {
	files := probed(in.Root, in.Paths)
	var found []domain.SpecialFile
	for _, file := range files {
		if info, err := os.Lstat(file); err == nil {
			if kind, special := domain.SpecialKindOf(info.Mode()); special {
				found = append(found, domain.SpecialFile{Path: file, Kind: kind})
			}
		}
	}
	return append(found, treeSpecials(in.Root, in.Trees, maxLooks-len(files))...)
}

// skippedFolder reports whether a folder named name is one the tools that
// load whole trees skip: the go command skips names that start with "."
// or "_" and testdata, and tsc node_modules unless asked.
func skippedFolder(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "node_modules"
}

// treeSpecials are the special files among the entries of trees and of
// the folders below them, but those skippedFolder names, breadth first:
// at most looks entries, for at most maxTreeTime. Each folder is listed
// through strictfile, which follows no link and never waits on a pipe put
// where a folder was; an entry's kind is the one the listing gives, so it
// is not opened either. A folder that cannot be listed, or holds more than
// maxLooks entries, is passed over.
func treeSpecials(root string, trees []string, looks int) []domain.SpecialFile {
	var found []domain.SpecialFile
	queue := make([]string, 0, len(trees))
	for _, tree := range trees {
		queue = append(queue, inRoot(root, tree))
	}
	end := time.Now().Add(maxTreeTime)
	for len(queue) > 0 && looks > 0 && time.Now().Before(end) {
		folder := queue[0]
		queue = queue[1:]
		entries, err := strictfile.ReadDir(folder, maxLooks)
		if err != nil {
			continue
		}
		for _, entry := range entries[:min(len(entries), looks)] {
			looks--
			p := filepath.Join(folder, entry.Name())
			if kind, special := domain.SpecialKindOf(entry.Type()); special {
				found = append(found, domain.SpecialFile{Path: p, Kind: kind})
			} else if entry.IsDir() && !skippedFolder(entry.Name()) {
				queue = append(queue, p)
			}
		}
	}
	return found
}

// inRoot is p, absolute or relative to root, as an absolute path.
func inRoot(root, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(root, filepath.FromSlash(p))
}

// probed are the files SpecialFiles looks at, each once, in order, at
// most maxLooks.
func probed(root string, paths []string) []string {
	files := &fileList{seen: map[string]bool{}}
	if root != "" {
		for _, name := range gitFiles {
			files.add(filepath.Join(root, filepath.FromSlash(name)))
		}
	}
	for _, p := range paths {
		if len(files.list) >= maxLooks {
			break
		}
		abs := inRoot(root, p)
		files.add(abs)
		for _, dir := range foldersOn(root, abs) {
			for _, name := range ignoreFiles {
				files.add(filepath.Join(dir, name))
			}
		}
	}
	return files.list[:min(len(files.list), maxLooks)]
}

// foldersOn are the folders from root down to abs, abs included when it
// is a folder, or none when abs lies outside root.
func foldersOn(root, abs string) []string {
	rel, err := filepath.Rel(root, abs)
	if root == "" || err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	folders := []string{root}
	dir := root
	parts := strings.Split(rel, string(filepath.Separator))
	if info, err := os.Lstat(abs); err != nil || !info.IsDir() {
		parts = parts[:len(parts)-1]
	}
	for _, part := range parts {
		if part == "." {
			continue
		}
		dir = filepath.Join(dir, part)
		folders = append(folders, dir)
	}
	return folders
}

// fileList is a list of files without repeats.
type fileList struct {
	list []string
	seen map[string]bool
}

func (l *fileList) add(file string) {
	if !l.seen[file] {
		l.seen[file] = true
		l.list = append(l.list, file)
	}
}

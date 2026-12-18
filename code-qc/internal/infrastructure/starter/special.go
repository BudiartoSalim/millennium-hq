package starter

import (
	"os"
	"path/filepath"
	"strings"

	"millennium-code-qc/internal/domain"
)

// Inputs are what a program reads where agents can write: the repository
// at Root, "" for none, and Paths, files and folders it reads besides its
// own folder and its arguments, absolute or relative to Root (for git, the
// changed paths). A timeout's message names each special file found
// among them (see SpecialFiles).
type Inputs struct {
	Root  string
	Paths []string
}

// gitFiles are the files of git's own in a repository that git, and every
// program that asks it, reads (SR-22g).
var gitFiles = []string{".git/HEAD", ".git/config", ".git/commondir", ".git/index", ".git/packed-refs", ".git/info/exclude"}

// ignoreFiles are the files git reads in each folder on a path.
var ignoreFiles = []string{".gitignore", ".gitattributes"}

// maxLooks bounds the files one probe looks at.
const maxLooks = 4096

// SpecialFiles are the named pipes, devices and sockets among the files a
// program that timed out may have waited on (SR-22g): git's files in the
// repository at root (see gitFiles), each of paths, and the .gitignore and
// .gitattributes files in every folder from root down to each path, and in
// a path that is a folder. Each is looked at with Lstat alone, which opens
// nothing and follows no link, so a probe cannot hang on what it finds;
// at most maxLooks are. paths are absolute or relative to root; a path
// outside root is looked at alone. A linked worktree's .git is a file, so
// git's files are not found under it: a caller that knows the git
// directory gives its files in paths.
func SpecialFiles(root string, paths []string) []domain.SpecialFile {
	var found []domain.SpecialFile
	for _, file := range probed(root, paths) {
		if info, err := os.Lstat(file); err == nil {
			if kind, special := domain.SpecialKindOf(info.Mode()); special {
				found = append(found, domain.SpecialFile{Path: file, Kind: kind})
			}
		}
	}
	return found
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
		abs := p
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, filepath.FromSlash(p))
		}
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

package starter

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/strictfile"
)

// Inputs are what a program reads where agents can write, as its caller
// names them: Paths, files and folders it reads besides its own folder and
// its arguments (for git, the files of its own in the git directory, and
// the changed paths); Trees, folders it loads whole with the folders below
// them, as go vet ./... loads a module's packages, tsc a project and git
// status a working tree; Skip, the folders below a tree the program does
// not walk; and Root, the folder that relative Paths and Trees are
// relative to, "" for none. A timeout's message names each special file
// found among them (see SpecialFiles). The starter knows no program's
// files: a caller whose program reads more, such as git's ignore files,
// names them.
type Inputs struct {
	Root  string
	Paths []string
	Trees []string
	Skip  TreeSkip
}

// TreeSkip is which folders below a tree a timeout's probe passes over:
// those the program does not walk, as its caller knows them. Each rule
// passes over few folders, so the probe's bounds, not the rule, keep it
// short.
type TreeSkip int

const (
	// SkipUnloaded, the zero value, is the rule of the tools that load
	// whole packages or projects: the go command skips folders whose names
	// start with "." or "_" and testdata, and tsc node_modules unless
	// asked.
	SkipUnloaded TreeSkip = iota
	// SkipGitDir is git's: a walk of the working tree skips `.git` alone,
	// and reads the `.gitignore` of every other folder it enters,
	// testdata, .github, _tools and node_modules included, which only the
	// ignore rules the probe does not read would keep it out of (CR-3).
	SkipGitDir
)

// skips reports whether a probe under rule s passes over a folder named
// name.
func (s TreeSkip) skips(name string) bool {
	if s == SkipGitDir {
		return name == ".git"
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "node_modules"
}

// maxLooks bounds the files one probe looks at, and maxTreeTime how long
// it lists Trees: the probe runs only once a program reached its
// deadline, out of the time the hook keeps for its answer, and listing a
// folder of a Windows drive from WSL takes milliseconds.
const (
	maxLooks    = 4096
	maxTreeTime = time.Second
)

// SpecialFiles are the named pipes, devices and sockets among the files a
// program that timed out may have waited on (SR-22g): each of in.Paths,
// and the entries of in.Trees and of the folders below them but those
// in.Skip passes over (see treeSpecials), and nothing else. Each is looked at without being opened
// or followed, so a probe cannot hang on what it finds; at most maxLooks
// are. Paths and trees are absolute or relative to in.Root.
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
	return append(found, treeSpecials(in.Root, in.Trees, in.Skip, maxLooks-len(files))...)
}

// treeSpecials are the special files among the entries of trees and of
// the folders below them, but those skip passes over, breadth first:
// at most looks entries, for at most maxTreeTime. Each folder is listed
// through strictfile, which follows no link and never waits on a pipe put
// where a folder was; an entry's kind is the one the listing gives, so it
// is not opened either. A folder that cannot be listed, or holds more than
// maxLooks entries, is passed over.
func treeSpecials(root string, trees []string, skip TreeSkip, looks int) []domain.SpecialFile {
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
			} else if entry.IsDir() && !skip.skips(entry.Name()) {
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

// probed are the files SpecialFiles looks at: paths, those that are
// relative joined to root, each once, in order, at most maxLooks.
func probed(root string, paths []string) []string {
	seen := make(map[string]bool, len(paths))
	var files []string
	for _, p := range paths {
		if len(files) >= maxLooks {
			break
		}
		if abs := inRoot(root, p); !seen[abs] {
			seen[abs] = true
			files = append(files, abs)
		}
	}
	return files
}

package starter

import (
	"os"
	"path/filepath"
	"slices"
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
// status a working tree; Skip, the program's rule for the folders below a
// tree: those it does not walk, and those the probe looks into last; and
// Root, the folder that relative Paths and Trees are relative to, "" for
// none. A timeout's message names each special file found among them (see
// SpecialFiles). The starter knows no program's files: a caller whose
// program reads more, such as git's ignore files, names them.
type Inputs struct {
	Root  string
	Paths []string
	Trees []string
	Skip  TreeSkip
}

// TreeSkip is which folders below a tree a timeout's probe passes over,
// and which it looks into last: the rule of the program it probes, as its
// caller knows it. Each rule passes over few folders, so the probe's
// bounds, not the rule, keep it short.
type TreeSkip int

const (
	// SkipUnloaded, the zero value, is the go command's rule, which npm's
	// runs keep too: folders whose names start with "." or "_", testdata
	// and node_modules are passed over.
	SkipUnloaded TreeSkip = iota
	// SkipGitDir is git's: a walk of the working tree skips `.git` alone,
	// and reads the `.gitignore` of every other folder it enters,
	// testdata, .github, _tools and node_modules included, which only the
	// ignore rules the probe does not read would keep it out of (CR-3).
	// node_modules, mostly ignored and often holding more entries than
	// the probe looks at, is looked into after every other folder (CR-1).
	SkipGitDir
	// SkipTypeScript is tsc's: its wildcards match no folder whose name
	// starts with ".", nor node_modules, bower_components or
	// jspm_packages unless a tsconfig names them; folders starting with
	// "_", and testdata, it loads.
	SkipTypeScript
	// SkipMypy is mypy's, as it finds the sources in a folder: folders
	// whose names start with "." (its .mypy_cache included), __pycache__,
	// site-packages and node_modules are passed over; folders starting
	// with "_", and testdata, it loads.
	SkipMypy
)

// folderVisit is when a probe looks into a folder below a tree.
type folderVisit int

const (
	// visitInTurn is breadth first, with the tree's other folders.
	visitInTurn folderVisit = iota
	// visitLast is once every folder to visit in turn has been listed:
	// a bulk folder, which would use up the probe's looks before it
	// reached the folders after it.
	visitLast
	// visitNever is for a folder the program does not walk.
	visitNever
)

// typeScriptSkips and mypySkips are the folder names, besides those
// starting with ".", that tsc's wildcards and mypy's search pass over.
var (
	typeScriptSkips = []string{"node_modules", "bower_components", "jspm_packages"}
	mypySkips       = []string{"__pycache__", "site-packages", "node_modules"}
)

// visit is when a probe under rule s looks into a folder named name.
func (s TreeSkip) visit(name string) folderVisit {
	dotted := strings.HasPrefix(name, ".")
	switch s {
	case SkipGitDir:
		return gitVisit(name)
	case SkipTypeScript:
		return passedOverIf(dotted || slices.Contains(typeScriptSkips, name))
	case SkipMypy:
		return passedOverIf(dotted || slices.Contains(mypySkips, name))
	}
	return passedOverIf(dotted || strings.HasPrefix(name, "_") || name == "testdata" || name == "node_modules")
}

// gitVisit is when a probe under git's rule looks into a folder named
// name.
func gitVisit(name string) folderVisit {
	switch name {
	case ".git":
		return visitNever
	case "node_modules":
		return visitLast
	}
	return visitInTurn
}

// passedOverIf is visitNever for a folder the rule skips, else
// visitInTurn.
func passedOverIf(skipped bool) folderVisit {
	if skipped {
		return visitNever
	}
	return visitInTurn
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
// the folders below them, but those skip passes over, breadth first, the
// folders skip looks into last after all the others: at most looks
// entries, for at most maxTreeTime. Each folder is listed through
// strictfile, which follows no link and never waits on a pipe put where a
// folder was; an entry's kind is the one the listing gives, so it is not
// opened either. A folder that cannot be listed, or holds more than
// maxLooks entries, is passed over.
func treeSpecials(root string, trees []string, skip TreeSkip, looks int) []domain.SpecialFile {
	w := treeWalk{skip: skip, looks: looks}
	for _, tree := range trees {
		w.inTurn = append(w.inTurn, inRoot(root, tree))
	}
	end := time.Now().Add(maxTreeTime)
	for w.looks > 0 && time.Now().Before(end) {
		folder, ok := w.next()
		if !ok {
			break
		}
		w.list(folder)
	}
	return w.found
}

// treeWalk is one probe of trees under a rule: the looks it has left, the
// folders it has still to list, in turn and last, and what it found.
type treeWalk struct {
	skip         TreeSkip
	looks        int
	inTurn, last []string
	found        []domain.SpecialFile
}

// next takes the folder to list next: the first in turn or, when none is
// left, the first of those looked into last; false when none is left.
func (w *treeWalk) next() (string, bool) {
	queue := &w.inTurn
	if len(*queue) == 0 {
		queue = &w.last
	}
	if len(*queue) == 0 {
		return "", false
	}
	folder := (*queue)[0]
	*queue = (*queue)[1:]
	return folder, true
}

// list looks at the entries of folder, as many as the walk's looks allow:
// each special file is found, and each folder queued as w.skip says.
func (w *treeWalk) list(folder string) {
	entries, err := strictfile.ReadDir(folder, maxLooks)
	if err != nil {
		return
	}
	for _, entry := range entries[:min(len(entries), w.looks)] {
		w.looks--
		p := filepath.Join(folder, entry.Name())
		if kind, special := domain.SpecialKindOf(entry.Type()); special {
			w.found = append(w.found, domain.SpecialFile{Path: p, Kind: kind})
		} else if entry.IsDir() {
			w.queue(p, w.skip.visit(entry.Name()))
		}
	}
}

// queue queues the folder p to be listed as visit says.
func (w *treeWalk) queue(p string, visit folderVisit) {
	switch visit {
	case visitInTurn:
		w.inTurn = append(w.inTurn, p)
	case visitLast:
		w.last = append(w.last, p)
	}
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

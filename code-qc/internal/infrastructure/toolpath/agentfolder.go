package toolpath

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// agentFolder is a folder agents can write, known by what it is rather
// than by how it is spelled: a link, another letter case or a short name
// leads to the same one.
type agentFolder struct {
	path string
	info fs.FileInfo
}

// errNotAbsolute is the reason a PATH entry such as `bin`, `.` or the empty
// one is ignored.
var errNotAbsolute = errors.New("its PATH entry is not an absolute path, so it names a different folder in each directory a program runs in")

// writableError is the reason a path is not used that leads into folder.
type writableError struct{ folder string }

func (e *writableError) Error() string {
	return fmt.Sprintf("its path leads through %s, where agents can write, so it may not be the program it claims to be", e.folder)
}

// IgnoredError is the error of a trusted tool that PATH offers only where
// the engine does not take it from.
type IgnoredError struct {
	// Name is the tool, and Path the first copy ignored.
	Name, Path string
	// Reason says why it is ignored.
	Reason error
}

func (e *IgnoredError) Error() string {
	return fmt.Sprintf("%s is at %s, which the engine does not run: %v; install %s outside the repository, in a folder on PATH", e.Name, e.Path, e.Reason, installable(e.Name))
}

func (e *IgnoredError) Unwrap() error { return e.Reason }

// installable is what to install for the tool name.
func installable(name string) string {
	for _, python := range pythonNames {
		if name == python {
			return "Python 3.10 or newer"
		}
	}
	return name
}

// Refuse adds folders agents can write, absolute paths: no trusted tool is
// used from then on that lies in one or is reached through one. One that
// does not exist holds no tool, and one that cannot be looked at cannot be
// walked through either (see Check), so neither is kept. Nor is the root of
// a file system, wherever it comes from: with a session started in /, as in
// many containers, it would leave no tool to trust, and none the user could
// install elsewhere. What was decided before is forgotten only when a folder
// is new.
func (t *Tools) Refuse(agentFolders ...string) {
	known := len(t.folders)
	infos, slash := identities(agentFolders), unixRoot()
	for i, path := range agentFolders {
		if info := infos[i]; info != nil && t.refusedFolder(info) == nil && !t.isRoot(path, info, slash) {
			t.folders = append(t.folders, agentFolder{path: path, info: info})
		}
	}
	if len(t.folders) > known {
		t.found, t.kept = map[string]string{}, nil
	}
}

// identities are what os.Stat tells of each of paths, nil for one it
// cannot, looked up several at a time (see eachInParallel): a hook refuses
// every worktree, and on a Windows drive under WSL each look takes
// milliseconds.
func identities(paths []string) []fs.FileInfo {
	infos := make([]fs.FileInfo, len(paths))
	eachInParallel(len(paths), func(i int) {
		if info, err := os.Stat(paths[i]); err == nil {
			infos[i] = info
		}
	})
	return infos
}

// unixRoot is what tells / apart, where it is the only root of a file
// system, or nil: on Windows, where each volume has its own, and when / cannot
// be looked at.
func unixRoot() fs.FileInfo {
	if runtime.GOOS == "windows" {
		return nil
	}
	info, err := os.Stat("/")
	if err != nil {
		return nil
	}
	return info
}

// isRoot reports whether path, its links followed, is the root of a file
// system: / or that of a Windows volume. A folder another file system is
// mounted at is not, and neither is a path that cannot be followed. info
// is what os.Stat tells of path, and slash of / (see unixRoot): a folder
// that is not / is no root, which spares following path one name at a time,
// one look on a Windows drive under WSL each. Where slash is nil, and for
// / by another name, the names are followed.
func (t *Tools) isRoot(path string, info, slash fs.FileInfo) bool {
	if slash != nil && !os.SameFile(info, slash) {
		return false
	}
	last := ""
	err := t.walker.Trail(path, func(dir string, _ fs.FileInfo) error { last = dir; return nil })
	return err == nil && filepath.Dir(last) == last
}

// refusedFolder is the folder agents can write that info is of, or nil.
func (t *Tools) refusedFolder(info fs.FileInfo) *agentFolder {
	for i := range t.folders {
		if os.SameFile(info, t.folders[i].info) {
			return &t.folders[i]
		}
	}
	return nil
}

// Check returns an error when abs, an absolute path, lies in a folder
// agents can write, when any link on the way to it lies in or leads
// through one, or when where it leads cannot be told. The folder abs names
// counts as well as what is in it. abs need not exist: the part that does
// is checked. A path with `..` is checked as Linux and macOS read it, after
// following links, and as Windows does, as text.
func (t *Tools) Check(abs string) error {
	if !filepath.IsAbs(abs) {
		return fmt.Errorf("%s is not an absolute path", abs)
	}
	if err := t.walker.Trail(abs, t.enter); err != nil {
		return err
	}
	if clean := filepath.Clean(abs); clean != abs {
		return t.walker.Trail(clean, t.enter)
	}
	return nil
}

// checkEntry is Check of path, found through a PATH entry.
func (t *Tools) checkEntry(entry, path string) error {
	if !filepath.IsAbs(entry) {
		return errNotAbsolute
	}
	return t.Check(path)
}

// enter returns an error when the directory info is of is a folder agents
// can write.
func (t *Tools) enter(_ string, info fs.FileInfo) error {
	if folder := t.refusedFolder(info); folder != nil {
		return &writableError{folder: folder.path}
	}
	return nil
}

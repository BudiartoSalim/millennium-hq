package toolpath

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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
	for _, path := range agentFolders {
		if info, err := os.Stat(path); err == nil && t.refusedFolder(info) == nil && !t.isRoot(path) {
			t.folders = append(t.folders, agentFolder{path: path, info: info})
		}
	}
	if len(t.folders) > known {
		t.found, t.kept = map[string]string{}, nil
	}
}

// isRoot reports whether path, its links followed, is the root of a file
// system: / or that of a Windows volume. A folder another file system is
// mounted at is not, and neither is a path that cannot be followed.
func (t *Tools) isRoot(path string) bool {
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

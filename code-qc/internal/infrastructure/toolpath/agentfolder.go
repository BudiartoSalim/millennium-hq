package toolpath

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"millennium-code-qc/internal/domain"
)

// agentFolder is a folder agents can write, known by what it is rather
// than by how it is spelled: a link, another letter case or a short name
// leads to the same one.
type agentFolder struct {
	path, origin string
	info         fs.FileInfo
}

// Folder is a folder agents can write, an absolute path, and Origin, when
// it is not plain why the folder counts, which file says so and how to
// stop it counting, worded to follow "it counts because": a tool refused
// through the folder quotes it, so the user can tell a folder that counts
// only because a stale or forged record names it.
type Folder struct {
	Path, Origin string
	// Info, unless nil, is what os.Stat tells of Path, which the caller
	// read already in this run: a hook finds the worktrees by walking
	// them, and on a Windows drive under WSL each look takes milliseconds.
	Info fs.FileInfo
}

// errNotAbsolute is the reason a PATH entry such as `bin`, `.` or the empty
// one is ignored.
var errNotAbsolute = errors.New("its PATH entry is not an absolute path, so it names a different folder in each directory a program runs in")

// WritableError is the reason Check refuses a path that leads into, or
// through, Folder, a folder agents can write, which counts for the reason
// Origin gives, "" when that is plain (see Folder). Its text speaks of a
// program; a caller that checks a folder words its own from Folder and
// Because.
type WritableError struct{ Folder, Origin string }

func (e *WritableError) Error() string {
	return fmt.Sprintf("its path leads through %s, where agents can write, so it may not be the program it claims to be", e.Shown()) + e.Because()
}

// Shown is Folder as messages show it: quoted and bounded (see
// domain.QuoteUntrusted), since a record agents can write may name it
// (MR-6).
func (e *WritableError) Shown() string { return domain.QuoteUntrusted(e.Folder, maxFolderShown) }

// maxFolderShown is how many characters of a folder a message shows.
const maxFolderShown = 200

// Because says why Folder counts, worded to end a sentence about the path:
// "; <Folder> counts because <Origin>", or "" when Origin is.
func (e *WritableError) Because() string {
	if e.Origin == "" {
		return ""
	}
	return "; " + e.Shown() + " counts because " + e.Origin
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

// Refuse adds folders agents can write, absolute paths, as RefuseFolders
// does, each without an origin.
func (t *Tools) Refuse(agentFolders ...string) {
	folders := make([]Folder, len(agentFolders))
	for i, path := range agentFolders {
		folders[i] = Folder{Path: path}
	}
	t.RefuseFolders(folders...)
}

// RefuseFolders adds folders agents can write: no trusted tool is used from
// then on that lies in one or is reached through one. One that does not
// exist holds no tool, and one that cannot be looked at cannot be walked
// through either (see Check), so neither is kept. Nor is the root of a file
// system, wherever it comes from: with a session started in /, as in many
// containers, it would leave no tool to trust, and none the user could
// install elsewhere. A folder added already, by any name, keeps the origin
// it was first added with. What was decided before is forgotten only when
// a folder is new.
func (t *Tools) RefuseFolders(agentFolders ...Folder) {
	known := len(t.folders)
	infos, slash := identities(agentFolders), unixRoot()
	for i, folder := range agentFolders {
		if info := infos[i]; info != nil && t.refusedFolder(info) == nil && !t.isRoot(folder.Path, info, slash) {
			t.folders = append(t.folders, agentFolder{path: folder.Path, origin: folder.Origin, info: info})
		}
	}
	if len(t.folders) > known {
		t.found, t.kept = map[string]string{}, nil
	}
}

// identities are what os.Stat tells of each of folders, nil for one it
// cannot: the Info given, or looked up several at a time (see
// EachInParallel), since a hook refuses every worktree, and on a Windows
// drive under WSL each look takes milliseconds.
func identities(folders []Folder) []fs.FileInfo {
	infos := make([]fs.FileInfo, len(folders))
	EachInParallel(len(folders), func(i int) {
		if folders[i].Info != nil {
			infos[i] = folders[i].Info
		} else if info, err := os.Stat(folders[i].Path); err == nil {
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
		return &WritableError{Folder: folder.path, Origin: folder.origin}
	}
	return nil
}

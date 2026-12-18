package gitrepo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"
)

// The guard resolves the paths a tool names, and the protected locations
// of each checkout, by walking them one name at a time and following every
// link itself, rather than with filepath.EvalSymlinks: since Go 1.23,
// EvalSymlinks on Windows walks through a directory junction without
// following it (Go reports one as neither a directory nor a symlink), while
// Windows follows it, and `mklink /J` needs no privilege. The walk also
// decides what a link that leads nowhere means, which differs between a
// tool's path and a protected location (see danglingLink), and refuses
// what it cannot resolve as the opening process would: the per-process
// entries (perProcessPaths) and a volume Windows mounts nowhere.

// entryKind is what a path names on the file system, as the walk reads it.
type entryKind int

const (
	// entryMissing is nothing.
	entryMissing entryKind = iota
	// entryDir is a directory, which the walk enters.
	entryDir
	// entryFile is anything else the walk does not follow, such as a file
	// or a device: nothing lies below it.
	entryFile
	// entryLink is a symlink, or on Windows a directory junction or another
	// reparse point that redirects a name: the walk follows it where
	// os.Readlink says it leads, and blocks when it cannot read it.
	entryLink
)

// Windows file attributes, as os.Lstat reports them on Windows in
// syscall.Win32FileAttributeData.
const (
	win32AttributeDirectory    = 0x10
	win32AttributeReparsePoint = 0x400
)

// classify is the kind of an entry from what os.Lstat reports: its mode,
// and on Windows its file attributes (0 elsewhere). Go sets ModeSymlink
// only for a symlink. For the reparse points that redirect a name (a name
// surrogate, such as a directory junction) it sets neither ModeSymlink nor
// ModeDir, though Windows keeps their directory attribute; other reparse
// points, such as cloud-file placeholders, keep the mode of what they are.
// So a directory attribute on a reparse point that Go reports as no
// directory is a link the walk must follow.
func classify(mode fs.FileMode, win32Attributes uint32) entryKind {
	redirect := win32Attributes&win32AttributeReparsePoint != 0 && win32Attributes&win32AttributeDirectory != 0 && !mode.IsDir()
	switch {
	case mode&fs.ModeSymlink != 0 || redirect:
		return entryLink
	case mode.IsDir():
		return entryDir
	}
	return entryFile
}

// danglingLink is what a walk makes of a link that leads to nothing.
type danglingLink int

const (
	// danglingUnknown: where the path leads is unknown, an error. A tool's
	// path is checked as the OS opens it, and the engine does not predict
	// what the OS creates through a link that leads nowhere.
	danglingUnknown danglingLink = iota
	// danglingFollowed: the link is followed as it reads, and the rest of
	// the path joined to that. A protected location is where a write
	// lands once the link's target exists: with `.pi` a link to `conf`
	// that does not exist yet, creating `conf/extensions/x.ts` makes pi
	// load it.
	danglingFollowed
)

// nothingThere is the error of a path that reaches nothing: a link that
// leads to nothing, a part below a file, or more links than the OS
// follows. The OS opens nothing there, so a caller may tell it from a path
// whose lead is unknown, as one that may not be looked at. Its
// ReachesNothing method says so to callers that do not import this
// package (see Resolver.Resolve).
type nothingThere struct{ reason string }

func (e *nothingThere) Error() string { return e.reason }

// ReachesNothing reports that the path reaches nothing.
func (e *nothingThere) ReachesNothing() bool { return true }

// errBelowFile is a path that goes on below a part that is not a
// directory: nothing can be created there.
var errBelowFile = &nothingThere{"not a directory, so nothing lies below it"}

// errTooManyLinks is a path through more links than the OS follows in one
// path (maxLinks), such as a link that leads to itself: the OS opens
// nothing through it, so nothing can be created there either.
var errTooManyLinks = &nothingThere{fmt.Sprintf("more than %d links one after another, more than the OS follows in one path, so it may loop", maxLinks)}

// perProcessPath is the error of a path through one of perProcessPaths:
// where it leads for the process that opens it is unknown. A worktree
// record, `commondir` or gitfile that names one makes no folder count (see
// gitfileCounts), since the engine would follow it in its own process,
// where /proc/self/root/usr/bin is /usr/bin.
type perProcessPath struct{ path string }

func (e *perProcessPath) Error() string {
	return fmt.Sprintf("resolve %s: it leads somewhere else for each process that opens it, so where it leads for the one that does is unknown", e.path)
}

// perProcessPaths lead somewhere else for each process that opens a path
// through them, so the engine would resolve them in its own process rather
// than in the one that opens the path, such as pi loading its extensions.
// /proc/<pid> is matched too (see perProcess).
var perProcessPaths = []string{"/proc/self", "/proc/thread-self", "/dev/fd", "/dev/stdin", "/dev/stdout", "/dev/stderr"}

// fileSystem is what a walk reads: the kind of an entry, without following
// it, where a link leads, and the paths Windows mounts a volume at, the
// volume named by its GUID (`\\?\Volume{GUID}\`). osFiles reads the real
// one.
type fileSystem interface {
	kind(path string) (entryKind, error)
	readlink(path string) (string, error)
	volumePaths(volume string) ([]string, error)
}

// walker walks paths over files, following at most maxLinks links in all.
type walker struct {
	files    fileSystem
	dangling danglingLink
	links    int
	// enter, unless nil, is called with each directory the walk goes
	// through, and its error ends the walk (see Resolver.Trail).
	enter func(dir string) error
}

// reached is where a walk ends: the path, with every link in it followed,
// and the kind of what is there. A path with a part that does not exist is
// entryMissing, with the rest joined to it as named.
type reached struct {
	path string
	kind entryKind
}

// resolve walks abs, an absolute path, from its volume's root.
func (w *walker) resolve(abs string) (reached, error) {
	volume := filepath.VolumeName(abs)
	return w.walk(volume+string(filepath.Separator), splitPath(abs[len(volume):]))
}

// walk follows parts, names one below the other, from dir, a directory
// whose links are followed already.
func (w *walker) walk(dir string, parts []string) (reached, error) {
	at := reached{path: dir, kind: entryDir}
	if err := w.visit(at); err != nil {
		return reached{}, err
	}
	for i, part := range parts {
		if at.kind == entryFile {
			return reached{}, fmt.Errorf("inspect %s: %w", filepath.Join(at.path, part), errBelowFile)
		}
		next, err := w.step(at.path, part)
		if err == nil {
			err = w.visit(next)
		}
		if err != nil {
			return reached{}, err
		}
		if next.kind == entryMissing {
			return reached{path: filepath.Join(append([]string{next.path}, parts[i+1:]...)...), kind: entryMissing}, nil
		}
		at = next
	}
	return at, nil
}

// visit calls enter for a directory the walk reached.
func (w *walker) visit(at reached) error {
	if w.enter == nil || at.kind != entryDir {
		return nil
	}
	return w.enter(at.path)
}

// step is where one name leads from dir. dir has its links followed, so
// its parent is the directory ".." opens.
func (w *walker) step(dir, part string) (reached, error) {
	switch part {
	case ".":
		return reached{path: dir, kind: entryDir}, nil
	case "..":
		return reached{path: filepath.Dir(dir), kind: entryDir}, nil
	}
	next := filepath.Join(dir, part)
	if perProcess(next) {
		return reached{}, &perProcessPath{next}
	}
	kind, err := w.files.kind(next)
	if err != nil {
		return reached{}, fmt.Errorf("inspect %s: %w", next, err)
	}
	if kind == entryLink {
		return w.follow(dir, next)
	}
	return reached{path: next, kind: kind}, nil
}

// follow is where the link at link, an entry of dir, leads.
func (w *walker) follow(dir, link string) (reached, error) {
	w.links++
	if w.links > maxLinks {
		return reached{}, fmt.Errorf("resolve %s: %w", link, errTooManyLinks)
	}
	target, err := w.files.readlink(link)
	if err != nil {
		return reached{}, fmt.Errorf("resolve %s: it is a link (a symlink, or on Windows a directory junction or another reparse point) whose target cannot be read, so where a path through it leads is unknown: %w", link, err)
	}
	from, parts, err := w.linkStart(dir, link, target)
	if err != nil {
		return reached{}, fmt.Errorf("resolve %s: %w", link, err)
	}
	end, err := w.walk(from, parts)
	if err == nil && end.kind == entryMissing && w.dangling == danglingUnknown {
		return reached{}, &nothingThere{fmt.Sprintf("resolve %s: it leads to %s, which does not exist", link, end.path)}
	}
	return end, err
}

// linkStart is where the target of link, an entry of dir, is walked from,
// and its names. A volume named by its GUID (`\\?\Volume{GUID}\rest`),
// which os.Readlink gives for a volume mount point and for a junction to a
// volume, is walked from a path Windows mounts the volume at (see
// volumeStart); any other target as plainTarget says.
func (w *walker) linkStart(dir, link, target string) (string, []string, error) {
	if volume, rest, ok := volumeTarget(target); ok {
		return w.volumeStart(link, volume, rest)
	}
	return plainTarget(dir, target)
}

// volumeTarget splits a target that names a volume by its GUID into the
// volume, `\\?\Volume{GUID}\` as Windows lists its mount paths by, and
// the rest of the target below it.
func volumeTarget(target string) (volume, rest string, ok bool) {
	const prefix = `\\?\Volume{`
	if len(target) < len(prefix) || !strings.EqualFold(target[:len(prefix)], prefix) {
		return "", "", false
	}
	end := strings.IndexByte(target, '}') + 1
	if end == 0 {
		return "", "", false
	}
	rest, separated := strings.CutPrefix(target[end:], `\`)
	if !separated && rest != "" {
		return "", "", false
	}
	return target[:end] + `\`, rest, true
}

// volumeStart is where a path on volume, at rest below its root, is walked
// from: below link itself when Windows mounts the volume there (a second
// disk, a VHD or a Dev Drive mounted at C:\dev), so the path keeps the
// spelling it is named by, and otherwise below the first path Windows
// lists for the volume. A volume whose paths cannot be listed, or that
// Windows mounts nowhere, is an error: no other spelling of its files is
// known.
func (w *walker) volumeStart(link, volume, rest string) (string, []string, error) {
	mounts, err := w.files.volumePaths(volume)
	if err != nil {
		return "", nil, fmt.Errorf("its target %s is a volume whose mount paths cannot be read, so no other spelling of its files is known: %w", volume, err)
	}
	if len(mounts) == 0 {
		return "", nil, fmt.Errorf("its target %s is a volume with no drive letter or mounted folder, so no other spelling of its files is known", volume)
	}
	parts := splitPath(rest)
	if slices.ContainsFunc(mounts, func(mount string) bool { return strings.EqualFold(filepath.Clean(mount), link) }) {
		return link, parts, nil
	}
	if !filepath.IsAbs(mounts[0]) {
		return "", nil, fmt.Errorf("its target %s is a volume Windows mounts at %s, which is not an absolute path", volume, mounts[0])
	}
	from, mountParts, err := plainTarget("", mounts[0])
	return from, append(mountParts, parts...), err
}

// plainTarget is where a link's target is walked from, and its names: an
// absolute target from its volume's root, a relative one from the link's
// directory, dir. A target that is neither is an error, as on Windows a
// rooted one without a volume (`\x`) or one with a volume and no root
// (`C:x`). So is any other device path (`\\?\`, `\??\`): no other spelling
// of the same file matches it.
func plainTarget(dir, target string) (string, []string, error) {
	switch {
	case target == "":
		return "", nil, errors.New("its target is empty")
	case strings.HasPrefix(target, `\\?\`) || strings.HasPrefix(target, `\??\`):
		return "", nil, fmt.Errorf("its target %s is a device path, which no other spelling of the same file matches", target)
	case filepath.IsAbs(target):
		volume := filepath.VolumeName(target)
		return volume + string(filepath.Separator), splitPath(target[len(volume):]), nil
	case filepath.VolumeName(target) != "" || os.IsPathSeparator(target[0]):
		return "", nil, fmt.Errorf("its target %s is neither absolute nor plainly relative", target)
	}
	return dir, splitPath(target), nil
}

// splitPath is the names of p, between any separators the OS accepts.
func splitPath(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r < utf8.RuneSelf && os.IsPathSeparator(byte(r)) })
}

// osFiles is the real file system. It reads each entry once: a hook
// decision resolves the protected locations of every worktree, which share
// most of their paths, and the file system is taken to hold still for that
// long. It is safe for concurrent use, since a hook reads the worktree
// records, and checks the PATH folders, several at a time (see
// toolpath.EachInParallel).
type osFiles struct {
	mu    sync.Mutex
	kinds map[string]entryKind
	// dirs is what is known of each directory read (see directory).
	dirs map[string]fs.FileInfo
}

func newOSFiles() *osFiles {
	return &osFiles{kinds: map[string]entryKind{}, dirs: map[string]fs.FileInfo{}}
}

func (f *osFiles) kind(p string) (entryKind, error) {
	f.mu.Lock()
	kind, ok := f.kinds[p]
	f.mu.Unlock()
	if ok {
		return kind, nil
	}
	info, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		f.remember(p, entryMissing, nil)
		return entryMissing, nil
	}
	if err != nil {
		return 0, err
	}
	if kind, err = entryOf(info); err != nil {
		return 0, err
	}
	f.remember(p, kind, info)
	return kind, nil
}

// remember notes what kind read of p: its kind, and for a directory what
// tells which one it is.
func (f *osFiles) remember(p string, kind entryKind, info fs.FileInfo) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kinds[p] = kind
	if kind == entryDir {
		f.dirs[p] = info
	}
}

// directory tells which directory p is, for os.SameFile. It is read again
// only when kind did not read it as one: for a volume's root, and for a
// folder Windows mounts a volume at, which stands for the volume's root.
func (f *osFiles) directory(p string) (fs.FileInfo, error) {
	f.mu.Lock()
	info, ok := f.dirs[p]
	f.mu.Unlock()
	if ok {
		return info, nil
	}
	info, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dirs[p] = info
	return info, nil
}

// knownDirectory is what directory tells of p when it read that already,
// as kind does of a directory that is no link, without a look; otherwise
// nil.
func (f *osFiles) knownDirectory(p string) fs.FileInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dirs[p]
}

func (f *osFiles) readlink(p string) (string, error) { return os.Readlink(p) }

func (f *osFiles) volumePaths(volume string) ([]string, error) { return volumePathNames(volume) }

// multiString is the strings of a Windows multi-string, UTF-16 strings
// each ended by a NUL, the list ended by an empty one; a list cut off at
// the end of buf ends there.
func multiString(buf []uint16) []string {
	var list []string
	for len(buf) > 0 && buf[0] != 0 {
		end := slices.Index(buf, 0)
		if end < 0 {
			end = len(buf)
		}
		list = append(list, string(utf16.Decode(buf[:end])))
		buf = buf[min(end+1, len(buf)):]
	}
	return list
}

// perProcess reports whether p, a path the walk reaches, is one of
// perProcessPaths or /proc/<pid>. These are Unix paths: on Windows a
// walked path has a volume, so none matches.
func perProcess(p string) bool {
	if slices.Contains(perProcessPaths, p) {
		return true
	}
	pid, ok := strings.CutPrefix(p, "/proc/")
	return ok && pid != "" && strings.Trim(pid, "0123456789") == ""
}

// Resolver resolves paths for one hook decision, reading each entry of the
// file system once however many paths pass through it. It is safe for
// concurrent use.
type Resolver struct {
	files *osFiles
}

// NewResolver returns a Resolver that has read nothing yet.
func NewResolver() *Resolver { return &Resolver{files: newOSFiles()} }

// Resolve is abs, an absolute path, cleaned and with its links followed in
// the longest part of it that exists, so a path through a link names what
// it reaches, and one that does not exist yet (a write may create the
// rest) still resolves. abs is cleaned as text, so a caller that cannot
// trust its ".." parts refuses them first. A part that exists but cannot
// be followed or looked at is an error, and so is a link that leads to
// nothing, a walk through more links than the OS follows, a part below a
// file, and a path through one that leads elsewhere for each process
// (`/proc/self`). The error of a path that reaches nothing, as a link that
// leads to nothing, a part below a file or a loop, has a ReachesNothing
// method that reports true; any other error means that what the path
// reaches is unknown.
func (r *Resolver) Resolve(abs string) (string, error) { return resolvePath(r.files, abs) }

// Trail follows abs, an absolute path, as the OS opens it, and calls enter
// with each directory it goes through and what tells which one it is, from
// the volume's root on: those abs names, and those on the way of each
// link's target. It ends with enter's first error. Unlike Resolve it takes a `..` after a link from
// where the link leads, so abs need not be clean. The part of abs that does
// not exist is not followed; a part or a link that cannot be followed is an
// error, as for Resolve.
func (r *Resolver) Trail(abs string, enter func(dir string, info fs.FileInfo) error) error {
	if !filepath.IsAbs(abs) {
		return fmt.Errorf("cannot follow %s: it is not an absolute path", abs)
	}
	identified := func(dir string) error {
		info, err := r.files.directory(dir)
		if err != nil {
			return fmt.Errorf("inspect %s: %w", dir, err)
		}
		return enter(dir, info)
	}
	_, err := (&walker{files: r.files, dangling: danglingUnknown, enter: identified}).resolve(abs)
	return err
}

// Location is where a write to protected, a protected location such as
// `.pi/extensions` (slash-separated), in the checkout at root lands. root
// is a directory with its links followed, as Resolve gives it. A link that
// leads to nothing is followed as it reads (see danglingFollowed), and ""
// means nothing can be written there: a part of it is a file, or it goes
// through more links than the OS follows, such as a link to itself, and
// the next call resolves it anew. An error means where it lands is
// unknown, as when a part may not be looked at, is a link that cannot be
// read, or leads elsewhere for each process (`/proc/self`).
func (r *Resolver) Location(root, protected string) (string, error) {
	return location(r.files, root, protected)
}

// resolvePath is Resolver.Resolve over files.
func resolvePath(files fileSystem, abs string) (string, error) {
	if !filepath.IsAbs(abs) {
		return "", fmt.Errorf("cannot resolve %s: it is not an absolute path", abs)
	}
	end, err := (&walker{files: files, dangling: danglingUnknown}).resolve(filepath.Clean(abs))
	if err != nil {
		return "", err
	}
	return normalize(end.path)
}

// location is Resolver.Location over files.
func location(files fileSystem, root, protected string) (string, error) {
	end, err := (&walker{files: files, dangling: danglingFollowed}).walk(root, splitPath(filepath.FromSlash(protected)))
	if nothing := new(*nothingThere); errors.As(err, nothing) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return normalize(end.path)
}

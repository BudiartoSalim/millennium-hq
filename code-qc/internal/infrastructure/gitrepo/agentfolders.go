package gitrepo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"millennium-code-qc/internal/infrastructure/strictfile"
	"millennium-code-qc/internal/infrastructure/toolpath"
)

// Git is the first program a hook runs, and the one that says where the
// repository is. So the folders agents can write are first worked out from
// files alone, the way git finds a repository: otherwise a git planted in
// the repository would answer for it. A worktree record that cannot be
// read is skipped here: it takes nothing away from the folders found, and
// the guard's own listing (OtherWorktrees) still blocks writes while one
// is unreadable. A worktree a record names counts only when it is one (see
// recordCounts), so a forged record cannot make /usr/bin a folder agents
// can write.

// projectDirVariable names the folder the session started in, which Claude
// Code sets for hooks. The event's cwd follows the agent, out of the
// repository too, so it alone does not tell where the agent writes.
const projectDirVariable = "CLAUDE_PROJECT_DIR"

// agentFolders collects the folders agents can write.
type agentFolders struct {
	files *osFiles
	// around are the folders addAround found already, and listings the
	// worktree records of each common git directory read already, by its
	// real path. paths are the folders found, in the order found.
	around   map[string]bool
	listings map[string]*worktreeListing
	paths    []toolpath.Folder
}

// add adds path, which counts for the reason origin gives, if any, with
// what tells which folder it is when the walks read that already (see
// toolpath.Folder).
func (a *agentFolders) add(path, origin string) {
	a.paths = append(a.paths, toolpath.Folder{Path: path, Origin: origin, Info: a.files.knownDirectory(path)})
}

// known are the paths of the folders found so far.
func (a *agentFolders) known() []string {
	paths := make([]string, len(a.paths))
	for i, folder := range a.paths {
		paths[i] = folder.Path
	}
	return paths
}

// sessionFolders are the folders agents can write in a session: the
// worktrees of the repositories around dir (the event's cwd), the engine's
// own working directory and CLAUDE_PROJECT_DIR, and that folder itself. One
// that is the root of a file system does not count (see
// toolpath.Tools.Refuse).
func sessionFolders(files *osFiles, dir string) (*agentFolders, error) {
	start, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("find the directory %s names: %w", dir, err)
	}
	a := &agentFolders{files: files, around: map[string]bool{}, listings: map[string]*worktreeListing{}}
	a.addAround(start)
	if own, err := os.Getwd(); err == nil { // one that is gone holds no tool
		a.addAround(own)
	}
	if project := os.Getenv(projectDirVariable); filepath.IsAbs(project) {
		a.add(project, "")
		a.addAround(project)
	}
	return a, nil
}

// addAround adds the nearest folder at or above dir, its links followed,
// that has a `.git` entry of any kind, and the worktrees of the repository
// that entry leads to. dir need not exist.
func (a *agentFolders) addAround(dir string) {
	nearest, err := nearestRepository(a.files, dir)
	if err != nil || nearest == "" || a.around[nearest] {
		return
	}
	a.around[nearest] = true
	a.add(nearest, "")
	if common, err := commonDirOf(a.files, nearest); err == nil {
		a.addWorktrees(common)
	}
}

// nearestRepository is the nearest folder at or above dir, an absolute path
// whose links are followed, that has a `.git` entry of any kind, or "" when
// there is none. A folder that cannot be looked at is passed by, but when no
// other has an entry, its error is returned: it may have one.
func nearestRepository(files *osFiles, dir string) (string, error) {
	resolved, unknown := resolvePath(files, dir)
	if unknown == nil {
		dir = resolved
	}
	for {
		kind, err := files.kind(filepath.Join(dir, ".git"))
		if err == nil && kind != entryMissing {
			return dir, nil
		}
		if unknown == nil && err != nil {
			unknown = err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", unknown
		}
		dir = parent
	}
}

// outsideRepositories reports whether it is certain, without git, that dir
// is in no repository. It never is with GIT_DIR or GIT_WORK_TREE set: git
// would find the repository they name, which no file around dir shows.
func outsideRepositories(files *osFiles, dir string) bool {
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" {
		return false
	}
	start, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	nearest, err := nearestRepository(files, start)
	return err == nil && nearest == ""
}

// addWorktrees adds the main checkout and every linked worktree of the
// repository whose common git directory is common that count (see
// mainCounts and recordCounts), reading each repository once, and returns
// what it read: nil when common cannot be resolved. A record that cannot
// be read adds nothing.
func (a *agentFolders) addWorktrees(common string) *worktreeListing {
	real, err := resolvePath(a.files, common)
	if err != nil {
		return nil
	}
	if listing, seen := a.listings[real]; seen {
		return listing
	}
	listing, err := readListing(a.files, real, a.known())
	a.listings[real] = listing
	if err != nil {
		return nil
	}
	if listing.mainCounts {
		a.add(listing.main, "")
	}
	for i, r := range listing.readings {
		if r.counts {
			a.add(r.root, recordOrigin(filepath.Join(listing.recordsDir, listing.records[i].Name()), r.root))
		}
	}
	return listing
}

// commonDirOf is the common git directory of the working tree at folder,
// as git finds it: the git directory, or where its `commondir` file leads,
// which a linked worktree's has.
func commonDirOf(files *osFiles, folder string) (string, error) {
	gitDir, err := gitDirOf(files, folder)
	if err != nil {
		return "", err
	}
	commondir := filepath.Join(gitDir, "commondir")
	content, err := strictfile.ReadRegular(commondir, maxGitdirSize)
	if errors.Is(err, fs.ErrNotExist) {
		return gitDir, nil
	}
	if err != nil {
		return "", err
	}
	target, kind := heldPath(string(content), hostSyntax)
	return pathIn(files, gitDir, commondir, target, kind)
}

// gitDirOf is the git directory of the working tree at folder: its `.git`
// directory, or the one its `.git` file names. A gitfile that names no
// path that can be told (see readGitfile) is an error, as git's is: the
// repository adds no worktree then, and once git answers, its own root and
// main checkout are added (see Open).
func gitDirOf(files *osFiles, folder string) (string, error) {
	dotGit, err := resolvePath(files, filepath.Join(folder, ".git"))
	if err != nil {
		return "", err
	}
	kind, err := files.kind(dotGit)
	if err != nil {
		return "", err
	}
	if kind == entryDir {
		return dotGit, nil
	}
	target, held, err := readGitfile(dotGit, hostSyntax)
	if err != nil {
		return "", err
	}
	return pathIn(files, folder, dotGit, target, held)
}

// pathIn is target, the path the file at file holds, with its links
// followed: an absolute one, or one relative to dir. One that cannot be
// told is an error.
func pathIn(files *osFiles, dir, file, target string, kind pathKind) (string, error) {
	switch kind {
	case pathAbsolute:
		return resolvePath(files, target)
	case pathRelative:
		return resolveFromRecord(files, dir, target)
	}
	return "", fmt.Errorf("%s names no path the engine can tell: it is empty, holds a NUL byte, is a `.git` file without `gitdir: `, or is neither absolute nor plainly relative here (written by git on another OS?)", file)
}

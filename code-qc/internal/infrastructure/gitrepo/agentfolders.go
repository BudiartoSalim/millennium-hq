package gitrepo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"millennium-code-qc/internal/infrastructure/strictfile"
)

// Git is the first program a hook runs, and the one that says where the
// repository is. So the folders agents can write are first worked out from
// files alone, the way git finds a repository: otherwise a git planted in
// the repository would answer for it. What cannot be read is skipped here:
// it takes nothing away from the folders found, and the guard's own listing
// (OtherWorktrees) still blocks writes while a worktree record is
// unreadable.

// projectDirVariable names the folder the session started in, which Claude
// Code sets for hooks. The event's cwd follows the agent, out of the
// repository too, so it alone does not tell where the agent writes.
const projectDirVariable = "CLAUDE_PROJECT_DIR"

// agentFolders collects the folders agents can write.
type agentFolders struct {
	files *osFiles
	// around are the folders addAround found already, and commons the
	// common git directories read already, as real paths.
	around, commons map[string]bool
	paths           []string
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
	a := &agentFolders{files: files, around: map[string]bool{}, commons: map[string]bool{}}
	a.addAround(start)
	if own, err := os.Getwd(); err == nil { // one that is gone holds no tool
		a.addAround(own)
	}
	if project := os.Getenv(projectDirVariable); filepath.IsAbs(project) {
		a.paths = append(a.paths, project)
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
	a.paths = append(a.paths, nearest)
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
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			return dir, nil
		}
		if unknown == nil && !errors.Is(err, fs.ErrNotExist) {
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
// repository whose common git directory is common, reading each repository
// once.
func (a *agentFolders) addWorktrees(common string) {
	real, err := resolvePath(a.files, common)
	if err != nil || a.commons[real] {
		return
	}
	a.commons[real] = true
	if main, named, err := mainWorktree(real); err == nil && named {
		a.paths = append(a.paths, main)
	}
	recordsDir := filepath.Join(real, "worktrees")
	records, _, err := worktreeRecords(recordsDir)
	if err != nil {
		return
	}
	for _, record := range records {
		root, listed, err := recordWorktree(a.files, filepath.Join(recordsDir, record.Name()))
		if err == nil && listed {
			a.paths = append(a.paths, root)
		}
	}
}

// commonDirOf is the common git directory of the working tree at folder,
// as git finds it: the git directory, or where its `commondir` file leads,
// which a linked worktree's has.
func commonDirOf(files *osFiles, folder string) (string, error) {
	gitDir, err := gitDirOf(files, folder)
	if err != nil {
		return "", err
	}
	content, err := strictfile.ReadRegular(filepath.Join(gitDir, "commondir"), maxGitdirSize)
	if errors.Is(err, fs.ErrNotExist) {
		return gitDir, nil
	}
	if err != nil {
		return "", err
	}
	return pathIn(files, gitDir, string(content))
}

// gitDirOf is the git directory of the working tree at folder: its `.git`
// directory, or the one its `.git` file names.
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
	content, err := strictfile.ReadRegular(dotGit, maxGitdirSize)
	if err != nil {
		return "", err
	}
	target, ok := strings.CutPrefix(string(content), "gitdir: ")
	if !ok {
		return "", fmt.Errorf("%s names no git directory", dotGit)
	}
	return pathIn(files, folder, target)
}

// pathIn is the path one of git's files holds, without its line end and
// with its links followed: an absolute one, or one relative to dir.
func pathIn(files *osFiles, dir, content string) (string, error) {
	p := filepath.FromSlash(strings.TrimRight(content, "\r\n"))
	if filepath.IsAbs(p) {
		return resolvePath(files, p)
	}
	return resolveFromRecord(files, dir, p)
}

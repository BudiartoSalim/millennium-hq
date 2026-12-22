package gitrepo

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"

	"millennium-code-qc/internal/domain"
)

// The session's project is the trust root of every hook (SR-24, U-28): the
// repository CLAUDE_PROJECT_DIR lies in is checked wherever the agent
// works. So the variable is checked before anything rests on it (SR-24a),
// and the project is found from files as SR-23 finds a repository: the
// nearest folder with a `.git` entry at or above it. An agent can make a
// repository of its own between the two (`git init` in the folder the
// session started in) or hide the project's `.git`, so the walk goes on
// above the nearest one, to every enclosing repository that may be opted
// in, and any folder up to the root that holds the config file but no
// `.git` blocks (SR-24b). Without the variable, the hook's cwd is the
// project's folder for these rules (U-34).

// checkProjectDir is the folder value, CLAUDE_PROJECT_DIR as set and not
// empty, names, clean, or why it cannot be the project's (SR-24a): it must
// be absolute as syntax reads it (on Windows a drive or UNC path), have no
// `..` part, and name an existing directory, links followed. stat looks at
// it; it is never opened, so a named pipe cannot hold the hook.
func checkProjectDir(value string, syntax pathSyntax, stat func(string) (fs.FileInfo, error)) (string, error) {
	var problem string
	switch {
	case !syntax.isAbs(value):
		problem = "is not an absolute path"
	case slices.Contains(splitBy(value, syntax), ".."):
		problem = "has a `..` part, so the folder it names depends on links the engine would have to guess"
	default:
		problem = directoryProblem(value, stat)
	}
	if problem == "" {
		return filepath.Clean(value), nil
	}
	return "", fmt.Errorf("%s is %s, which %s, so the engine cannot tell the session's project, which every hook checks: "+
		"Claude Code sets it to the absolute path of the folder the session started in; start the session again from that folder, without setting the variable yourself, or leave it empty",
		projectDirVariable, domain.QuoteUntrusted(value, maxPathShown), problem)
}

// directoryProblem says why path, followed as stat follows it, is not an
// existing directory, or is "" when it is one.
func directoryProblem(path string, stat func(string) (fs.FileInfo, error)) string {
	info, err := stat(path)
	switch {
	case err != nil:
		return "cannot be looked at (" + err.Error() + ")"
	case !info.IsDir():
		return "is not a directory but " + describeKind(info.Mode())
	}
	return ""
}

// describeKind names the kind of file mode, which is no directory, tells.
func describeKind(mode fs.FileMode) string {
	if kind, special := domain.SpecialKindOf(mode); special {
		return "a " + string(kind)
	}
	return "a file"
}

// splitBy are the names of p, split where syntax reads a separator.
func splitBy(p string, syntax pathSyntax) []string {
	var parts []string
	start := 0
	for i := 0; i < len(p); i++ {
		if syntax.isSeparator(p[i]) {
			parts = append(parts, p[start:i])
			start = i + 1
		}
	}
	return append(parts, p[start:])
}

// projectSource is where the project's folder comes from, as a message
// names it.
type projectSource string

const (
	// fromProjectDir is CLAUDE_PROJECT_DIR, which Claude Code sets.
	fromProjectDir projectSource = "the folder the session started in (" + projectDirVariable + ")"
	// fromHookCwd is the hook's cwd, which stands for the project's folder
	// when CLAUDE_PROJECT_DIR is not set: pi runs every hook with the
	// session's fixed folder as its cwd (U-34).
	fromHookCwd projectSource = "the hook's working directory (`cwd`), which stands for the session's folder while " + projectDirVariable + " is not set (as under pi)"
)

// missingGitError is the error of a project whose `.git` is missing or
// moved, or nil (SR-24b, T4): a folder from dir, the project's folder, up
// to the root of the file system that holds the config file and is none
// of repositories, the folders of the project's repositories (a folder
// whose `.git` the walk found but left out holds no config file). Such a
// folder was a repository that is opted in, and with its `.git` renamed no
// hook would see one; so is one whose `.git` cannot be looked at. The walk
// goes past every `.git` it meets, so a repository an agent made below
// the moved one hides nothing (U-34).
func missingGitError(files *osFiles, dir string, repositories []string, source projectSource) error {
	if resolved, err := resolvePath(files, dir); err == nil {
		dir = resolved
	}
	for {
		if !slices.Contains(repositories, dir) && holdsConfig(dir) {
			return fmt.Errorf("the project's `.git` is missing or moved: %s holds %s but no `.git`, and it is %s or a folder above it, so this repository is opted in but cannot be checked; "+
				"restore its `.git` (a renamed `.git` stops every check); %s",
				domain.QuoteUntrusted(dir, maxPathShown), domain.ConfigPath, source, domain.UserOnlyFix)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

// enclosingRepositories are the repositories around the folder above,
// nearest first, up to the root of the file system, that the project's
// hooks check as well (SR-24b): each whose `.git` can be read, which is
// checked when it turns out opted in, and each whose `.git` cannot be read
// but whose working tree holds the config file. Those that hold it count as
// folders agents can write, as the nearest did before an agent made a
// repository below it.
func (a *agentFolders) enclosingRepositories(above string) []anchor {
	var found []anchor
	for dir := filepath.Dir(above); ; {
		folder, err := nearestRepository(a.files, dir)
		if err != nil || folder == "" {
			return found
		}
		at := a.anchorOf(folder)
		configured := holdsConfig(folder)
		if at.err == nil || configured {
			found = append(found, at)
		}
		if configured {
			a.addRepository(at)
		}
		parent := filepath.Dir(folder)
		if parent == folder {
			return found
		}
		dir = parent
	}
}

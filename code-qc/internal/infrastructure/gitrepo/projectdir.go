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
// in, and a folder on the way that holds the config file but no `.git`
// blocks (SR-24b).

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

// missingGitError is the error of a project whose `.git` is missing or
// moved, or nil (SR-24b, T4): a folder from projectDir up to nearest, the
// folder of the nearest `.git` entry ("" when there is none, then up to the
// root of the file system), that holds the config file. Such a folder
// was a repository that is opted in, and with its `.git` renamed no hook
// would see one.
func missingGitError(files *osFiles, projectDir, nearest string) error {
	dir := projectDir
	if resolved, err := resolvePath(files, projectDir); err == nil {
		dir = resolved
	}
	for dir != nearest {
		if holdsConfig(dir) {
			return fmt.Errorf("the project's `.git` is missing or moved: %s holds %s but no `.git`, and it is the folder the session started in (%s) or one above it, so this repository is opted in but cannot be checked; "+
				"restore its `.git` (a renamed `.git` stops every check), and only the user can do that: agents must not touch it",
				domain.QuoteUntrusted(dir, maxPathShown), domain.ConfigPath, projectDirVariable)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
	return nil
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

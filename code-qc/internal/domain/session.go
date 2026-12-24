package domain

import "fmt"

// maxRootShown bounds a repository's folder in a hook's message.
const maxRootShown = 200

// RepositoryAt names the repository at root in a hook's answer. The folder
// comes from files agents can write, so it is quoted and bounded.
func RepositoryAt(root string) string {
	return "the repository at " + QuoteUntrusted(root, maxRootShown)
}

// ProjectFolderSource is where the hooks take the session's project
// folder from (SR-24b).
type ProjectFolderSource int

const (
	// FromProjectDir is CLAUDE_PROJECT_DIR, which Claude Code sets.
	FromProjectDir ProjectFolderSource = iota
	// FromHookCwd is the hook's cwd, which stands for the project's folder
	// while CLAUDE_PROJECT_DIR is not set: pi runs every hook with the
	// session's fixed folder as its cwd (U-34).
	FromHookCwd
)

// Folder names the project's folder as it comes from source, in a
// message.
func (s ProjectFolderSource) Folder() string {
	if s == FromHookCwd {
		return "the hook's working directory (`cwd`), which stands for the session's folder while CLAUDE_PROJECT_DIR is not set (as under pi)"
	}
	return "the folder the session started in (CLAUDE_PROJECT_DIR)"
}

// ProjectRole is which of the session's project's repositories one is
// (SR-24b).
type ProjectRole int

const (
	// NearestRepository is the nearest repository at or above the
	// project's folder: the session's project itself.
	NearestRepository ProjectRole = iota
	// EnclosingRepository is an opted-in repository around the project's
	// folder, above the nearest one, or above where the nearest would be
	// when that one is left out (its `.git` cannot be read and it holds no
	// config).
	EnclosingRepository
)

// SessionProject names the session's project, the repository at root
// that the project's folder, from source, lies in, which every hook of
// the session checks wherever the agent works (SR-24f): it names where
// that folder comes from, CLAUDE_PROJECT_DIR or, as under pi, the hook's
// cwd.
func SessionProject(root string, source ProjectFolderSource) string {
	if source == FromHookCwd {
		return fmt.Sprintf("the session's project %s (the hook's `cwd`, as under pi, which sets no `CLAUDE_PROJECT_DIR`)", QuoteUntrusted(root, maxRootShown))
	}
	return fmt.Sprintf("the session's project %s (`CLAUDE_PROJECT_DIR`)", QuoteUntrusted(root, maxRootShown))
}

// EnclosingProject names an opted-in repository at root around the
// session's project, which every hook of the session checks as well
// (SR-24b). The project's folder may be the hook's cwd (pi sets no
// CLAUDE_PROJECT_DIR), so the variable is not named.
func EnclosingProject(root string) string {
	return fmt.Sprintf("%s, an opted-in repository around the session's project", QuoteUntrusted(root, maxRootShown))
}

// SessionProjectStop heads the failing report of the session's project,
// or of a repository around it, named by project, in a Stop's answer
// (SR-24f).
func SessionProjectStop(project string) string {
	return project + ", which every Stop of this session checks"
}

// SessionProjectNote follows a failing report of the session's project, or
// of a repository around it, given to an agent working elsewhere (SR-24f,
// U-32): what the agent does, and the user's way out.
const SessionProjectNote = "millennium-code-qc: an agent whose task did not change these files must not change them: report them instead. " +
	"The user's way out: commit or stash the project's own changes, or start the session in the task's folder."

// SessionProjectGuard heads a tool call the session's project's guard, or
// that of a repository around it, named by project, denied or could not
// decide while the agent works elsewhere (SR-24f).
func SessionProjectGuard(project string) string {
	return "in " + project + ", whose rules apply to every tool call of this session"
}

// UserOnlyFix says that what blocks comes from files only the user may
// change, such as the project's config, its worktree records or its
// `.git`: the one wording of it, which agents act on.
const UserOnlyFix = "only the user can fix this; an agent must not try, and should report it"

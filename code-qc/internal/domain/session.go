package domain

import "fmt"

// maxRootShown bounds a repository's folder in a hook's message.
const maxRootShown = 200

// RepositoryAt names the repository at root in a hook's answer. The folder
// comes from files agents can write, so it is quoted and bounded.
func RepositoryAt(root string) string {
	return "the repository at " + QuoteUntrusted(root, maxRootShown)
}

// SessionProject names the session's project, the repository at root
// that CLAUDE_PROJECT_DIR lies in, which every hook of the session checks
// wherever the agent works (SR-24f).
func SessionProject(root string) string {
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

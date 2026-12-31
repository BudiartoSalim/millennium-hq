package usecase

import (
	"context"
	"errors"

	"millennium-code-qc/internal/domain"
)

// sessionRun is one run of a Stop, with the repository it is of: one of
// the project's, in its role, or the working directory's own.
type sessionRun struct {
	StopRun
	own  bool
	role domain.ProjectRole
	root string
}

// Stop runs the gates of every repository the Stop checks: each of the
// project's, and the working directory's own when that is another one
// (SR-24). No repository ever takes the project's place, a linked
// worktree of the project included: a SubagentStop checks what a Stop
// checks (SR-24c, U-33). The runs kept are those of repositories that are
// opted in or could not be checked; the others pass and say nothing.
func (u *CheckSession) Stop(ctx context.Context) []StopRun {
	own, ownErr := u.openOwn(ctx)
	if own != nil {
		defer own.Close()
	}
	var runs []sessionRun
	for _, r := range u.repos.Project {
		if run, ok := projectRun(ctx, r); ok {
			runs = append(runs, run)
		}
	}
	if run, ok := u.ownRun(ctx, own, ownErr); ok {
		runs = append(runs, run)
	}
	return u.named(runs)
}

// openOwn opens the working directory's own repository, if there may be
// one: nil, nil when there is none.
func (u *CheckSession) openOwn(ctx context.Context) (RepositoryHooks, error) {
	if u.repos.Own == nil {
		return nil, nil
	}
	hooks, err := u.repos.Own.Open(ctx)
	if errors.Is(err, ErrNothingToCheck) {
		return nil, nil
	}
	return hooks, err
}

// projectRun is the run of the project's repository r, and whether it is
// one to keep.
func projectRun(ctx context.Context, r HookRepository) (sessionRun, bool) {
	run := sessionRun{role: r.Role, root: r.Root}
	hooks, err := r.Open(ctx)
	switch {
	case errors.Is(err, ErrNothingToCheck):
		return run, false
	case err != nil:
		run.Problem = err
		return run, true
	}
	defer hooks.Close()
	run.Report, run.Problem = hooks.Stop(ctx)
	return run, run.optedIn()
}

// ownRun is the run of the working directory's own repository, own, or
// the error that kept it from opening, and whether it is one to keep.
func (u *CheckSession) ownRun(ctx context.Context, own RepositoryHooks, err error) (sessionRun, bool) {
	run := sessionRun{own: true}
	switch {
	case err != nil:
		run.root, run.Problem = u.repos.Own.Root, err
		return run, true
	case own == nil:
		return run, false
	}
	run.root = own.Root()
	run.Report, run.Problem = own.Stop(ctx)
	return run, run.optedIn()
}

// named are the runs as the Stop's answer shows them: a failing run of
// an enclosing repository, or of the project's nearest one while the agent
// works outside its checkout, named as the session's and followed by what
// the agent and the user can do (SR-24f); any other named by its
// repository when there are several.
func (u *CheckSession) named(runs []sessionRun) []StopRun {
	named := make([]StopRun, len(runs))
	for i, run := range runs {
		named[i] = run.StopRun
		named[i].Root = run.root
		switch {
		case !run.own && u.headed(run.role) && !run.passed():
			named[i].Repository = domain.SessionProjectStop(u.projectName(run.role, run.root))
			named[i].Note = domain.SessionProjectNote
		case len(runs) > 1:
			named[i].Repository = ownName(run.root)
		}
	}
	return named
}

// ownName names a repository in a Stop that checked several.
func ownName(root string) string {
	if root == "" {
		return "the working directory's own repository"
	}
	return domain.RepositoryAt(root)
}

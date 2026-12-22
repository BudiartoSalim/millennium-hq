package usecase

import (
	"context"
	"errors"

	"millennium-code-qc/internal/domain"
)

// runRole is which of a Stop's repositories a run is of.
type runRole int

const (
	runProject runRole = iota
	runEnclosing
	runOwn
)

// sessionRun is one run of a Stop, with the repository it is of.
type sessionRun struct {
	StopRun
	role runRole
	root string
}

// Stop runs the gates of every repository the Stop checks: each of the
// project's, and the working directory's own when that is another one
// (SR-24). A SubagentStop checks a linked worktree of the project in the
// project's nearest repository's place when its record points back and it
// is opted in at its HEAD (SR-24c); a main agent's Stop never does. The
// runs kept are those of repositories that are opted in or could not be
// checked; the others pass and say nothing.
func (u *CheckSession) Stop(ctx context.Context, kind StopKind) []StopRun {
	own, ownErr := u.openOwn(ctx)
	if own != nil {
		defer own.Close()
	}
	project := u.repos.Project
	first := runProject
	if kind == SubagentStop && u.swapped(ctx, own) {
		project, first = project[1:], runEnclosing
	}
	var runs []sessionRun
	for _, r := range project {
		if run, ok := projectRun(ctx, r, first); ok {
			runs = append(runs, run)
		}
		first = runEnclosing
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

// swapped reports whether own, a linked worktree of the project whose
// record points back, is checked in the project's place: when it is opted
// in by a config committed at its HEAD that its working tree holds.
// Anything that cannot be told keeps the project checked.
func (u *CheckSession) swapped(ctx context.Context, own RepositoryHooks) bool {
	if !u.repos.Swappable || own == nil {
		return false
	}
	committed, err := own.CommittedConfig(ctx)
	return err == nil && committed
}

// projectRun is the run of the project's repository r, in role, and
// whether it is one to keep.
func projectRun(ctx context.Context, r HookRepository, role runRole) (sessionRun, bool) {
	run := sessionRun{role: role, root: r.Root}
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
	return run, kept(run.StopRun)
}

// ownRun is the run of the working directory's own repository, own, or
// the error that kept it from opening, and whether it is one to keep.
func (u *CheckSession) ownRun(ctx context.Context, own RepositoryHooks, err error) (sessionRun, bool) {
	run := sessionRun{role: runOwn}
	switch {
	case err != nil:
		run.root, run.Problem = u.repos.Own.Root, err
		return run, true
	case own == nil:
		return run, false
	}
	run.root = own.Root()
	run.Report, run.Problem = own.Stop(ctx)
	return run, kept(run.StopRun)
}

// kept reports whether a run is one a Stop's answer shows: of a
// repository that is opted in, or that could not be checked.
func kept(run StopRun) bool { return run.Problem != nil || run.Report.Enabled }

// named are the runs as the Stop's answer shows them: a failing run of
// an enclosing repository, or of the project's nearest one while the agent
// works outside its checkout, named as the session's and followed by what
// the agent and the user can do (SR-24f); any other named by its
// repository when there are several.
func (u *CheckSession) named(runs []sessionRun) []StopRun {
	named := make([]StopRun, len(runs))
	for i, run := range runs {
		named[i] = run.StopRun
		session := run.role == runEnclosing || run.role == runProject && u.repos.Outside
		switch {
		case session && !run.passed():
			named[i].Repository, named[i].Note = sessionName(run), domain.SessionProjectNote
		case len(runs) > 1:
			named[i].Repository = ownName(run.root)
		}
	}
	return named
}

// sessionName names the project's repository a run is of.
func sessionName(run sessionRun) string {
	if run.role == runEnclosing {
		return domain.EnclosingProject(run.root)
	}
	return domain.SessionProject(run.root)
}

// ownName names a repository in a Stop that checked several.
func ownName(root string) string {
	if root == "" {
		return "the working directory's own repository"
	}
	return domain.RepositoryAt(root)
}

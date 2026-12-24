package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

// Session is what a hook event checks: the repositories of the session
// (SR-24 to SR-24d), found from files before git runs. Each is opened only
// when a hook asks it something.
type Session struct {
	// Problem, when set, blocks every hook: CLAUDE_PROJECT_DIR cannot be
	// the project's, or the project's `.git` is missing (SR-24a, SR-24b).
	Problem error
	// Project are the project's repositories, the nearest at or above the
	// project's folder first, unless it is left out, each with its role.
	Project []SessionRepository
	// Source is where the project's folder came from: CLAUDE_PROJECT_DIR
	// or, as under pi, the hook's cwd.
	Source domain.ProjectFolderSource
	// Own opens the repository a directory lies in: the event's cwd or,
	// when that no longer exists, one of its parents. It is nil when the
	// working directory's repository is one of the project's, or there
	// is none.
	Own func(ctx context.Context, dir string) (Deps, error)
	// OwnRoot is the folder of the working directory's repository, as
	// found from files, for messages; "" when no file shows one.
	OwnRoot string
	// Outside is usecase.SessionRepositories'.
	Outside bool
}

// SessionRepository is one of the project's repositories.
type SessionRepository struct {
	// Root is its folder, as found from files.
	Root string
	// Role says whether it is the nearest repository at or above the
	// project's folder or one around it.
	Role domain.ProjectRole
	Open func(ctx context.Context) (Deps, error)
}

// SessionFactory finds the session of a hook event whose cwd is cwd.
type SessionFactory func(ctx context.Context, cwd string) (Session, error)

// WithSessions sets how hooks find what they check. Without it, a hook
// checks the repository of its cwd only, which the DepsFactory builds.
func (a *App) WithSessions(sessions SessionFactory) *App {
	a.sessions = sessions
	return a
}

// session is the session of a hook event in cwd.
func (a *App) session(ctx context.Context, cwd string) (Session, error) {
	if a.sessions != nil {
		return a.sessions(ctx, cwd)
	}
	return Session{Own: func(ctx context.Context, dir string) (Deps, error) { return a.deps(ctx, dir) }}, nil
}

// checkSession is the use case that combines the answers of what s holds
// for the hook event in.
func (a *App) checkSession(s Session, in hookInput) *usecase.CheckSession {
	repos := usecase.SessionRepositories{Outside: s.Outside, Source: s.Source}
	for _, r := range s.Project {
		repos.Project = append(repos.Project, usecase.HookRepository{Root: r.Root, Role: r.Role, Open: opener(in, r.Open)})
	}
	if s.Own != nil {
		own := func(ctx context.Context) (Deps, error) { return ownDeps(ctx, s.Own, in.Cwd) }
		repos.Own = &usecase.HookRepository{Root: s.OwnRoot, Open: opener(in, own)}
	}
	return usecase.NewCheckSession(repos)
}

// opener opens a repository with open and asks it what the hook event in
// asks: a repository that is not there after all is nothing to check.
func opener(in hookInput, open func(context.Context) (Deps, error)) func(context.Context) (usecase.RepositoryHooks, error) {
	return func(ctx context.Context) (usecase.RepositoryHooks, error) {
		deps, err := open(ctx)
		if err != nil {
			release(deps)
			if errors.Is(err, ErrNoRepository) {
				return nil, fmt.Errorf("%w: %w", usecase.ErrNothingToCheck, err)
			}
			return nil, err
		}
		return openedRepository{deps: deps, in: in}, nil
	}
}

// openedRepository is an opened repository, asked what a hook event asks.
type openedRepository struct {
	deps Deps
	in   hookInput
}

func (r openedRepository) Root() string { return r.deps.Root }

func (r openedRepository) Guard(ctx context.Context) (domain.GuardDecision, error) {
	return guardCall(ctx, r.deps, r.in)
}

func (r openedRepository) Stop(ctx context.Context) (domain.Report, error) {
	return r.deps.Stop.Execute(ctx)
}

func (r openedRepository) Config(ctx context.Context) (domain.Config, bool, error) {
	return r.deps.Config.Execute(ctx)
}

func (r openedRepository) Close() { release(r.deps) }

// maxVanishedLevels bounds the walk up from a hook event's cwd that no
// longer exists. A removed worktree is one level; a session deep inside one
// a few more.
const maxVanishedLevels = 32

// ownDeps opens, with open, the repository of the event's cwd. A cwd that
// no longer exists, such as a worktree removed while the session was in
// it, is evaluated in its nearest existing parent; otherwise every tool
// call, cd included, would block. Each step is the lexical parent of an
// absolute, clean path, so the walk reaches only directories the event
// names, and it moves up only past a directory that does not exist: the
// first one that does exist decides, and any other failure blocks.
func ownDeps(ctx context.Context, open func(context.Context, string) (Deps, error), cwd string) (Deps, error) {
	deps, err := open(ctx, cwd)
	if !errors.Is(err, ErrNoDirectory) {
		return deps, err
	}
	release(deps)
	if !filepath.IsAbs(cwd) || filepath.Clean(cwd) != cwd {
		return Deps{}, fmt.Errorf("the hook's cwd %s does not exist, and the engine looks for an existing parent only of an absolute path in clean form "+
			"(no . or .. parts, no trailing separator), so the hook blocks: change to a directory that exists, such as the repository root", cwd)
	}
	dir := cwd
	for range maxVanishedLevels {
		dir = filepath.Dir(dir)
		deps, err := open(ctx, dir)
		if !errors.Is(err, ErrNoDirectory) {
			return deps, err
		}
		release(deps)
	}
	return Deps{}, fmt.Errorf("the hook's cwd %s does not exist, nor do its %d nearest parents: change to a directory that exists", cwd, maxVanishedLevels)
}

// release frees what deps hold, if anything.
func release(deps Deps) {
	if deps.Close != nil {
		deps.Close()
	}
}

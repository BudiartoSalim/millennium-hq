package usecase

import (
	"context"
	"errors"
	"fmt"

	"millennium-code-qc/internal/domain"
)

// RepositoryHooks is what a hook asks of one repository it checks, once
// opened: its guard's decision on the tool call at hand, its Stop's run of
// the gates, its config, and whether it is opted in by a config committed
// at its HEAD that its working tree holds. Close releases it.
type RepositoryHooks interface {
	Root() string
	Guard(ctx context.Context) (domain.GuardDecision, error)
	Stop(ctx context.Context) (domain.Report, error)
	Config(ctx context.Context) (domain.Config, bool, error)
	CommittedConfig(ctx context.Context) (bool, error)
	Close()
}

// ErrNothingToCheck is what opening a repository returns when there is
// none after all: git finds no repository there, so nothing is checked.
var ErrNothingToCheck = errors.New("no repository to check there")

// HookRepository is one repository a hook may check, opened when needed.
type HookRepository struct {
	// Root is its folder as found from files, for messages; "" when no
	// file shows it.
	Root string
	Open func(ctx context.Context) (RepositoryHooks, error)
}

// SessionRepositories are the repositories one hook event checks (SR-24
// to SR-24c).
type SessionRepositories struct {
	// Project are the project's repositories: the nearest at or above
	// CLAUDE_PROJECT_DIR first, then each enclosing one.
	Project []HookRepository
	// Own is the working directory's repository when that may be another
	// one, or nil.
	Own *HookRepository
	// Swappable says that Own is a linked worktree of Project[0] whose
	// record points back (SR-24c), so that a SubagentStop may check it
	// in the project's place once it is opted in at its HEAD.
	Swappable bool
	// Outside says that the working directory lies outside the checkout
	// of Project[0] (SR-24f).
	Outside bool
}

// StopKind is which agent stops.
type StopKind int

const (
	// MainStop is the main agent's Stop, which never checks a worktree in
	// the project's place.
	MainStop StopKind = iota
	// SubagentStop is a subagent's.
	SubagentStop
)

// CheckSession combines the answers of the repositories a hook checks:
// a call any of their guards denies is denied, and a Stop passes only when
// every run passes (SR-24, SR-24d). Which runs a Stop makes, and how its
// answer names each, is decided here; opening a repository and asking it
// is the caller's.
type CheckSession struct {
	repos SessionRepositories
}

// NewCheckSession returns the use case over repos.
func NewCheckSession(repos SessionRepositories) *CheckSession {
	return &CheckSession{repos: repos}
}

// Empty reports whether the hook has no repository to check at all.
func (u *CheckSession) Empty() bool {
	return len(u.repos.Project) == 0 && u.repos.Own == nil
}

// Guard decides the tool call: each of the project's repositories' guards,
// then the working directory's own repository's, which is never put in
// the project's place (SR-24d). The first that denies or cannot decide
// decides. A deny or failure of the project's, given while the agent works
// outside its checkout, names that repository; a failure, which comes
// from the project's own files, says that only the user can fix it.
func (u *CheckSession) Guard(ctx context.Context) (domain.GuardDecision, error) {
	for i, r := range u.repos.Project {
		decision, err := guard(ctx, r)
		if err != nil {
			return domain.GuardDecision{}, u.projectFailure(i, r.Root, err)
		}
		if decision.Deny {
			return u.projectDeny(i, r.Root, decision), nil
		}
	}
	if u.repos.Own == nil {
		return domain.GuardDecision{}, nil
	}
	decision, err := guard(ctx, *u.repos.Own)
	if err != nil && len(u.repos.Project) > 0 {
		return domain.GuardDecision{}, fmt.Errorf("the working directory's own repository: %w", err)
	}
	return decision, err
}

// guard is the decision of r's guard: allowed when r is not a repository
// after all.
func guard(ctx context.Context, r HookRepository) (domain.GuardDecision, error) {
	hooks, err := r.Open(ctx)
	if errors.Is(err, ErrNothingToCheck) {
		return domain.GuardDecision{}, nil
	}
	if err != nil {
		return domain.GuardDecision{}, err
	}
	defer hooks.Close()
	return hooks.Guard(ctx)
}

// projectDeny is decision, a deny of the project's repository i at root,
// headed by that repository's name when the agent works outside it.
func (u *CheckSession) projectDeny(i int, root string, decision domain.GuardDecision) domain.GuardDecision {
	if u.repos.Outside || i > 0 {
		decision.Reason = "millennium-code-qc: " + u.projectGuard(i, root) + ": " + decision.Reason
	}
	return decision
}

// projectFailure is err, the failure of the guard of the project's
// repository i at root, which comes from that repository's own files,
// headed by its name when the agent works outside it.
func (u *CheckSession) projectFailure(i int, root string, err error) error {
	if u.repos.Outside || i > 0 {
		return fmt.Errorf("%s: %w; %s", u.projectGuard(i, root), err, domain.UserOnlyFix)
	}
	return fmt.Errorf("%w; %s", err, domain.UserOnlyFix)
}

// projectGuard heads what the guard of the project's repository i, at
// root, says.
func (u *CheckSession) projectGuard(i int, root string) string {
	if i > 0 {
		return domain.SessionProjectGuard(domain.EnclosingProject(root))
	}
	return domain.SessionProjectGuard(domain.SessionProject(root))
}

// Briefing is the config of the repository a new session or subagent
// works in: the working directory's own when it is opted in, else the
// project's first that is, and whether there is one. A repository that
// cannot be opened blocks the briefing, as every hook does; a config that
// cannot be read briefs nothing: the gates report it on the first Stop.
func (u *CheckSession) Briefing(ctx context.Context) (domain.Config, bool, error) {
	candidates := u.repos.Project
	if u.repos.Own != nil {
		candidates = append([]HookRepository{*u.repos.Own}, candidates...)
	}
	for _, r := range candidates {
		cfg, ok, err := briefing(ctx, r)
		if err != nil || ok {
			return cfg, ok, err
		}
	}
	return domain.Config{}, false, nil
}

// briefing is r's config, when it is opted in.
func briefing(ctx context.Context, r HookRepository) (domain.Config, bool, error) {
	hooks, err := r.Open(ctx)
	if errors.Is(err, ErrNothingToCheck) {
		return domain.Config{}, false, nil
	}
	if err != nil {
		return domain.Config{}, false, err
	}
	defer hooks.Close()
	cfg, enabled, err := hooks.Config(ctx)
	return cfg, err == nil && enabled, nil
}

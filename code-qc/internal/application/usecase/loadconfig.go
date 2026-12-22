// Package usecase holds the engine's use-cases: loading the project config
// and running the gates over a change set.
package usecase

import (
	"context"
	"errors"
	"fmt"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// Errors that mean the gates cannot decide; callers must treat them as a block.
var (
	ErrConfigRemoved  = errors.New(domain.ConfigPath + " is tracked at HEAD but missing from the working tree; restore it, the gates cannot be switched off by deleting it")
	ErrConfigRequired = errors.New(domain.ConfigPath + " is required here but missing")
	// ErrRequiredWithProposal refuses requiring the repository's config while
	// replacing it with a proposal: the run could pass without one.
	ErrRequiredWithProposal = errors.New("a required config must be the repository's own; it cannot be combined with a proposal")
)

// LoadConfig reads the project config and decides whether the repository is
// opted in: by its committed config or, for a repository the user does not
// own, by a local config kept outside it.
type LoadConfig struct {
	source port.ConfigSource
	local  port.ConfigSource
	repo   port.Repository
}

// NewLoadConfig returns the load-config use-case for the committed config.
func NewLoadConfig(source port.ConfigSource, repo port.Repository) *LoadConfig {
	return &LoadConfig{source: source, repo: repo}
}

// WithLocal adds a local config, used when the repository has none of its
// own. A committed config always wins.
func (u *LoadConfig) WithLocal(local port.ConfigSource) *LoadConfig {
	u.local = local
	return u
}

// Execute returns the config and true when the repository is opted in, or a
// zero Config and false when it never was. A config that is missing from the
// working tree while still tracked at HEAD is ErrConfigRemoved, not "never
// opted in", so deleting the file cannot disable the gates. An opted-in
// repository that cannot be checked safely here is an error; one that is
// not opted in is never refused for it, as nothing checks it. A repository
// version control takes from elsewhere is told opted in without its
// working tree (see refuseMoved).
func (u *LoadConfig) Execute(ctx context.Context) (domain.Config, bool, error) {
	if moved := u.repo.Supported(); errors.Is(moved, port.ErrMovedRepository) {
		return domain.Config{}, false, u.refuseMoved(ctx, moved)
	}
	cfg, enabled, err := u.find(ctx)
	if err != nil || !enabled {
		return domain.Config{}, false, err
	}
	if err := u.repo.Supported(); err != nil {
		return domain.Config{}, false, fmt.Errorf("this repository is opted in, but cannot be checked here: %w", err)
	}
	return cfg, true, nil
}

// refuseMoved refuses a repository that version control takes from
// somewhere other than where the engine found it, moved, when it is opted
// in. Its working tree is not the one version control would check, so
// that is told without it: by the config committed at HEAD, or the local
// config (SR-23c). One that is not opted in is not checked, so it is not
// refused; whatever cannot be told is.
func (u *LoadConfig) refuseMoved(ctx context.Context, moved error) error {
	committed, err := u.repo.Tracked(ctx, "HEAD", domain.ConfigPath)
	if err != nil {
		return fmt.Errorf("%w; and whether %s is committed cannot be told: %w", moved, domain.ConfigPath, err)
	}
	if !committed {
		_, local, err := u.loadLocal()
		if err != nil || !local {
			return err
		}
	}
	return fmt.Errorf("this repository is opted in, but cannot be checked here: %w", moved)
}

// find returns the committed config, else the local one, and whether there
// is one.
func (u *LoadConfig) find(ctx context.Context) (domain.Config, bool, error) {
	cfg, err := u.source.Load()
	if err == nil {
		return cfg, true, nil
	}
	if !errors.Is(err, port.ErrConfigNotFound) {
		return domain.Config{}, false, fmt.Errorf("load config: %w", err)
	}
	if err := u.checkNotRemoved(ctx); err != nil {
		return domain.Config{}, false, err
	}
	return u.loadLocal()
}

// Committed reports whether the repository is opted in by a config
// committed at HEAD that its working tree holds and that can be read: what
// lets a linked worktree be checked in its project's place (SR-24c). A
// worktree added at a commit before the project opted in, or one whose
// config an agent wrote and did not commit, is not.
func (u *LoadConfig) Committed(ctx context.Context) (bool, error) {
	if _, err := u.source.Load(); err != nil {
		return false, nil
	}
	return u.repo.Tracked(ctx, "HEAD", domain.ConfigPath)
}

// OrProposed returns the proposed config when there is one, else the
// repository's, and whether there is a config to check against. A proposal
// stands in for the repository's config, but the repository's own must
// still be readable, or absent and never committed: a dry run must not hide
// that the gates were switched off or broken.
func (u *LoadConfig) OrProposed(ctx context.Context, proposed *domain.Config) (domain.Config, bool, error) {
	if proposed == nil {
		return u.Execute(ctx)
	}
	if _, _, err := u.Execute(ctx); err != nil {
		return domain.Config{}, false, err
	}
	return *proposed, true, nil
}

// checkNotRemoved fails when the config is missing from the working tree
// while still tracked at HEAD, or when that cannot be told.
func (u *LoadConfig) checkNotRemoved(ctx context.Context) error {
	tracked, err := u.repo.Tracked(ctx, "HEAD", domain.ConfigPath)
	if err != nil {
		return fmt.Errorf("check whether %s is tracked: %w", domain.ConfigPath, err)
	}
	if tracked {
		return ErrConfigRemoved
	}
	return nil
}

func (u *LoadConfig) loadLocal() (domain.Config, bool, error) {
	if u.local == nil {
		return domain.Config{}, false, nil
	}
	cfg, err := u.local.Load()
	if errors.Is(err, port.ErrConfigNotFound) {
		return domain.Config{}, false, nil
	}
	if err != nil {
		return domain.Config{}, false, fmt.Errorf("load the local config: %w", err)
	}
	return cfg, true, nil
}

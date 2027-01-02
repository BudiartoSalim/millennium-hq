package usecase

import (
	"context"
	"fmt"
	"strings"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// ScopeInput is a work package's boundary: what the branch is compared
// against and the paths the package may change.
type ScopeInput struct {
	Base  string
	Allow []string
}

// CheckScope verifies that an engineer's branch stays inside its work
// package before the tech lead merges it, however the files were written:
// every changed path must match an allowed pattern, and none may be a
// protected path or an acceptance test.
type CheckScope struct {
	config *LoadConfig
	repo   port.Repository
}

// NewCheckScope returns the scope-check use-case.
func NewCheckScope(config *LoadConfig, repo port.Repository) *CheckScope {
	return &CheckScope{config: config, repo: repo}
}

// Execute checks the change set against the package's paths.
func (u *CheckScope) Execute(ctx context.Context, in ScopeInput) (domain.Report, error) {
	allowed, err := parseAllowed(in.Allow)
	if err != nil {
		return domain.Report{}, err
	}
	cfg, enabled, err := u.config.Execute(ctx)
	if err != nil {
		return domain.Report{}, err
	}
	if !enabled {
		return domain.Report{}, ErrConfigRequired
	}
	changes, err := u.repo.Changes(ctx, in.Base)
	if err != nil {
		return domain.Report{}, fmt.Errorf("detect changes: %w", err)
	}
	// Scope checks every changed path, so a marked file blocks it even
	// when the config excludes it (AC-4): the diff hides the file from the
	// gate, and scope must not miss it.
	if err := hiddenProblem(changes.Hidden); err != nil {
		return domain.Report{}, err
	}
	result := domain.GateResult{Gate: "scope"}
	for _, p := range changedPaths(changes) {
		if finding, ok := scopeFinding(cfg, allowed, p); ok {
			result.Findings = append(result.Findings, finding)
		}
	}
	return domain.Report{Enabled: true, ChangedFiles: len(changes.Files), Results: []domain.GateResult{result}}, nil
}

// changedPaths is every path the branch changes: its files, and the
// gitlinks and nested repositories the gates leave out, which are changes
// too and must be inside the package's paths like any file.
func changedPaths(changes domain.ChangeSet) []string {
	paths := make([]string, 0, len(changes.Files)+len(changes.LeftOut))
	for _, f := range changes.Files {
		paths = append(paths, f.Path)
	}
	for _, entry := range changes.LeftOut {
		paths = append(paths, entry.Path)
	}
	return paths
}

func parseAllowed(raw []string) ([]domain.Pattern, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("a scope check needs the package's paths (--allow)")
	}
	patterns := make([]domain.Pattern, 0, len(raw))
	for _, r := range raw {
		p, err := domain.ParsePattern(r, domain.RecursivePattern)
		if err != nil {
			return nil, fmt.Errorf("--allow: %w", err)
		}
		patterns = append(patterns, p)
	}
	return patterns, nil
}

// scopeFinding is what is wrong with a changed path, if anything.
func scopeFinding(cfg domain.Config, allowed []domain.Pattern, p string) (domain.Finding, bool) {
	if finding, ok := protectedFinding(p); ok {
		return finding, true
	}
	if domain.Within(p, cfg.AcceptanceTests) {
		return domain.Finding{Gate: "scope", Rule: "acceptance-test-changed", File: p, Message: "the branch changes an acceptance test; only qa-tester changes those"}, true
	}
	for _, pattern := range allowed {
		if pattern.Covers(p) {
			return domain.Finding{}, false
		}
	}
	return domain.Finding{Gate: "scope", Rule: "out-of-scope", File: p, Message: "outside the work package (" + patternList(allowed) + ")"}, true
}

// protectedFinding reports a changed path that changes protected paths.
// They match as the guard matches them, anywhere in the path and in any
// spelling that reaches them (domain.ProtectedPathIn): a branch is checked
// out on case-insensitive and Windows file systems too, and a nested
// checkout's or directory's rules are protected like the root's. A path
// that is a leading part of one (domain.ProtectedLeadIn) is a file or a
// symlink in place of the directory that holds them: a symlink `.pi` to
// `conf` makes the branch's `conf/extensions/x.ts` an extension pi loads.
func protectedFinding(p string) (domain.Finding, bool) {
	if protected, ok := domain.ProtectedPathIn(p); ok {
		return domain.Finding{Gate: "scope", Rule: "protected-path", File: p, Message: "the branch changes " + protected + ", which no agent may change"}, true
	}
	if lead, ok := domain.ProtectedLeadIn(p); ok {
		return domain.Finding{Gate: "scope", Rule: "protected-path", File: p,
			Message: "the branch puts a file or a symlink at " + lead + ", where protected paths lie; a symlink there makes what it leads to the protected paths, which no agent may change"}, true
	}
	return domain.Finding{}, false
}

func patternList(patterns []domain.Pattern) string {
	names := make([]string, len(patterns))
	for i, p := range patterns {
		names[i] = p.String()
	}
	return strings.Join(names, ", ")
}

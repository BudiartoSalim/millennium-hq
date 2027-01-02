package usecase

import (
	"context"
	"fmt"
	"time"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// ConfigRequirement says whether a repository without a config is acceptable.
type ConfigRequirement int

const (
	// ConfigOptional treats a repository without a config as not opted in.
	// Claude Code hooks use it, so the plugin stays out of other projects.
	ConfigOptional ConfigRequirement = iota
	// ConfigRequired blocks when the config is missing; the tech lead's
	// final, CI-equivalent run uses it.
	ConfigRequired
)

// RunGatesInput selects what to compare and how to treat a missing config.
type RunGatesInput struct {
	// Base is the revision to compare the working tree against; empty means HEAD.
	Base   string
	Config ConfigRequirement
	Tier   domain.Tier
	// Proposed, when set, gates against it instead of the repository's
	// config: a dry run of a proposal before the user applies it.
	Proposed *domain.Config
}

// RunGates runs every gate over the change set and collects the report.
type RunGates struct {
	config *LoadConfig
	repo   port.Repository
	gates  []port.Gate
}

// NewRunGates returns the run-gates use-case.
func NewRunGates(config *LoadConfig, repo port.Repository, gates []port.Gate) *RunGates {
	return &RunGates{config: config, repo: repo, gates: gates}
}

// Execute runs the gates. An error means the run could not decide and must
// be treated as a block by the caller. The run times itself: the report
// carries how long the whole run took and how long each gate took, which
// the measurement record of the run carries (AC-1).
func (u *RunGates) Execute(ctx context.Context, in RunGatesInput) (domain.Report, error) {
	start := time.Now()
	if in.Proposed != nil && in.Config == ConfigRequired {
		return domain.Report{}, ErrRequiredWithProposal
	}
	cfg, enabled, err := u.config.OrProposed(ctx, in.Proposed)
	if err != nil {
		return domain.Report{}, err
	}
	if !enabled {
		if in.Config == ConfigRequired {
			return domain.Report{}, ErrConfigRequired
		}
		return domain.Report{}, nil
	}
	changes, err := u.repo.Changes(ctx, in.Base)
	if err != nil {
		return domain.Report{}, fmt.Errorf("detect changes: %w", err)
	}
	if err := checkLeftOut(cfg, changes.LeftOut); err != nil {
		return domain.Report{}, err
	}
	if err := checkHidden(cfg, changes.Hidden); err != nil {
		return domain.Report{}, err
	}
	changes.Files = withoutExcluded(cfg, changes.Files)
	report, err := runAll(ctx, u.gates, port.GateInput{Config: cfg, Changes: changes, Tier: tierOrFull(in.Tier)})
	report.Proposed = in.Proposed != nil
	report.DurationMs = time.Since(start).Milliseconds()
	return report, err
}

// tierOrFull defaults an unset tier to the thorough one.
func tierOrFull(tier domain.Tier) domain.Tier {
	if tier == "" {
		return domain.TierFull
	}
	return tier
}

// runAll runs each gate in order, collects their results, and sets aside
// the findings of checks the config disabled.
func runAll(ctx context.Context, gates []port.Gate, in port.GateInput) (domain.Report, error) {
	if err := checkDisabled(in.Config, gates); err != nil {
		return domain.Report{}, err
	}
	report := domain.Report{Enabled: true, ChangedFiles: len(in.Changes.Files), LeftOut: in.Changes.LeftOut, NotRun: domain.ToolsNotRun(in.Config, in.Tier)}
	for _, g := range gates {
		report.Results = append(report.Results, runGate(ctx, g, in))
	}
	applyDisabled(&report, in.Config.Disabled)
	return report, nil
}

func withoutExcluded(cfg domain.Config, files []domain.ChangedFile) []domain.ChangedFile {
	kept := make([]domain.ChangedFile, 0, len(files))
	for _, f := range files {
		if !cfg.Excluded(f.Path) {
			kept = append(kept, f)
		}
	}
	return kept
}

// runGate runs one gate and converts an error or a panic into a blocking
// finding, so a broken gate blocks instead of passing. It times the gate,
// whatever it ended as.
func runGate(ctx context.Context, g port.Gate, in port.GateInput) (result domain.GateResult) {
	name := g.Name()
	start := time.Now()
	defer func() {
		if r := recover(); r != nil {
			result = gateFailed(name, fmt.Sprintf("panicked: %v", r))
		}
		result.DurationMs = time.Since(start).Milliseconds()
	}()
	findings, err := g.Run(ctx, in)
	if err != nil {
		return gateFailed(name, err.Error())
	}
	if rule, ok := undeclaredRule(g, findings); ok {
		return gateFailed(name, fmt.Sprintf("it reported the undeclared rule %q, an engine bug", rule))
	}
	return domain.GateResult{Gate: name, Findings: findings}
}

// undeclaredRule finds a finding whose rule the gate does not list; the list
// is what the config's disable entries are checked against.
func undeclaredRule(g port.Gate, findings []domain.Finding) (string, bool) {
	for _, f := range findings {
		if _, ok := findRule([]port.Gate{g}, g.Name(), f.Rule); !ok {
			return f.Rule, true
		}
	}
	return "", false
}

func gateFailed(gate, reason string) domain.GateResult {
	return domain.GateResult{Gate: gate, Findings: []domain.Finding{{
		Gate:    gate,
		Rule:    "gate-failed",
		Message: "the gate could not run, so the change is blocked: " + reason,
	}}}
}

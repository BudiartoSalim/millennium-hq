package usecase

import (
	"context"
	"fmt"
	"slices"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// MaxStopAttempts is how many times in a row an agent is sent back to fix
// failing gates before the user is told instead. The gates are not passed:
// the work stays not done, and the user decides.
const MaxStopAttempts = 3

// StopVerdict is what the stop hook does.
type StopVerdict struct {
	// Block sends the agent back to fix the findings.
	Block bool
	// Escalate lets the turn end but tells the user the work is not done.
	Escalate bool
	Attempt  int
	// Runs are the Stop's runs of the gates, one a repository it checked.
	Runs []StopRun
}

// StopRun is the fast tier's run in one repository a Stop checks: the
// project's, and the working directory's own when that is another one
// inside it (SR-24).
type StopRun struct {
	// Repository names the repository when the Stop checked more than
	// one, and is "" otherwise.
	Repository string
	Report     domain.Report
	// Problem is set when the gates could not run at all.
	Problem error
}

// passed reports whether the run lets the agent stop.
func (r StopRun) passed() bool {
	return r.Problem == nil && r.Report.Passed()
}

// StopCheck runs the fast tier when an agent wants to stop (Stop and
// SubagentStop hooks).
type StopCheck struct {
	gates *RunGates
}

// NewStopCheck returns the stop-check use-case.
func NewStopCheck(gates *RunGates) *StopCheck {
	return &StopCheck{gates: gates}
}

// Execute runs the fast tier over the working tree's changes. A repository
// that is not opted in passes; an error means the gates could not decide.
func (u *StopCheck) Execute(ctx context.Context) (domain.Report, error) {
	return u.gates.Execute(ctx, RunGatesInput{Config: ConfigOptional, Tier: domain.TierFast})
}

// StopAttempt is one Stop of an agent, counted.
type StopAttempt struct {
	key    string
	number int
}

// StopAttempts counts the Stops an agent makes in a row without passing.
type StopAttempts struct {
	store port.AttemptStore
}

// NewStopAttempts returns the Stop counter over store.
func NewStopAttempts(store port.AttemptStore) *StopAttempts {
	return &StopAttempts{store: store}
}

// Start counts a Stop of the agent identified by key as it starts, before
// anything that may hang or crash: a Stop that never answers (it hits the
// hook's budget, the harness kills it, the engine crashes) still counts, so
// the agent is let go, with the user told, after MaxStopAttempts Stops that
// did not pass (SR-22f).
func (s *StopAttempts) Start(key string) (StopAttempt, error) {
	number, err := s.store.Increment(key)
	if err != nil {
		return StopAttempt{}, fmt.Errorf("count stop attempts: %w", err)
	}
	return StopAttempt{key: key, number: number}, nil
}

// Finish decides the Stop attempt started, from its runs of the fast tier:
// when every run passed, the count is reset; anything else sends the agent
// back, up to MaxStopAttempts times in a row, and then lets it stop with
// the user told the work is not done.
func (s *StopAttempts) Finish(attempt StopAttempt, runs []StopRun) (StopVerdict, error) {
	verdict := StopVerdict{Runs: runs}
	if !slices.ContainsFunc(runs, func(r StopRun) bool { return !r.passed() }) {
		if err := s.store.Reset(attempt.key); err != nil {
			return StopVerdict{}, fmt.Errorf("reset stop attempts: %w", err)
		}
		return verdict, nil
	}
	verdict.Attempt = attempt.number
	verdict.Block = attempt.number <= MaxStopAttempts
	verdict.Escalate = !verdict.Block
	return verdict, nil
}

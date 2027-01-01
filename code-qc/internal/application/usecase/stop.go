package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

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
	// Uncounted says why a blocked Stop could not be counted, so that it
	// cannot escalate; nil when it was counted.
	Uncounted error
}

// StopRun is the fast tier's run in one repository a Stop checks: the
// project's, an enclosing one, or the working directory's own (SR-24).
type StopRun struct {
	// Repository names the repository when the Stop's answer must say
	// which it is (see CheckSession.Stop), and is "" otherwise.
	Repository string
	// Root is the absolute path of the repository the run checked, which
	// the measurement record of the run names as its project.
	Root   string
	Report domain.Report
	// Problem is set when the gates could not run at all.
	Problem error
	// Note follows the run's report when it did not pass: what the agent
	// and the user can do about it (SR-24f), or "".
	Note string
}

// passed reports whether the run lets the agent stop.
func (r StopRun) passed() bool {
	return r.Problem == nil && r.Report.Passed()
}

// optedIn reports whether the run is of a repository that is opted in, or
// of one that could not be checked, which may be: the runs a Stop's answer
// shows, and those for which a counter that fails holds the agent
// (SR-22f6).
func (r StopRun) optedIn() bool { return r.Problem != nil || r.Report.Enabled }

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

// StopAttempts counts the Stops an agent makes in a row without passing.
type StopAttempts struct {
	store port.AttemptStore
}

// NewStopAttempts returns the Stop counter over store.
func NewStopAttempts(store port.AttemptStore) *StopAttempts {
	return &StopAttempts{store: store}
}

// Begin starts counting a Stop of the agent identified by key. Nothing is
// written yet: a Stop is counted once it has run long enough that it may
// never answer (Count), or when it blocks (Decide), and a Stop that passes
// before either writes nothing (SR-22f, U-29).
func (s *StopAttempts) Begin(key string) *StopCount {
	return &StopCount{store: s.store, key: key}
}

// ErrCountInFlight and ErrNotCounted are why a Stop decided at its budget
// was not counted: its count was still being written, or it had not been
// counted yet.
var (
	ErrCountInFlight = errors.New("its count was still being written when its budget ran out, and the hook does not wait for that")
	ErrNotCounted    = errors.New("it was not counted before its budget ran out")
)

// StopCount is one Stop being counted. The timer's Count and the Stop's
// decision take one lock, so a Stop is counted at most once, a pass that
// finds a count being written waits for it and then resets it, and once
// the Stop is decided the timer writes nothing (SR-22f1).
type StopCount struct {
	store port.AttemptStore
	key   string

	mu      sync.Mutex
	decided bool
	counted bool
	number  int
	// err says why the Stop could not be counted, while it is not.
	err error
}

// Count counts the Stop unless it is counted or decided already: the hook
// calls it once the Stop has run long enough that the harness may kill it
// or its budget run out before it answers, so such Stops still escalate
// after MaxStopAttempts.
func (c *StopCount) Count() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.decided {
		c.count()
	}
}

// count adds the Stop to its agent's count, once; c.mu is held.
func (c *StopCount) count() {
	if c.counted {
		return
	}
	number, err := c.store.Increment(c.key)
	if err != nil {
		c.err = fmt.Errorf("count stop attempts: %w", err)
		return
	}
	c.number, c.counted, c.err = number, true, nil
}

// Decide decides the Stop from its runs of the fast tier: when every run
// passed, the count left by earlier Stops is reset; anything else counts
// the Stop, if it is not yet, and sends the agent back, up to
// MaxStopAttempts times in a row, then lets it stop with the user told the
// work is not done. A Stop that cannot be counted, or reset, is blocked
// with why, but only when a repository it checked is opted in, or could
// not be checked: elsewhere the counter is no reason to hold an agent
// (SR-22f6).
func (c *StopCount) Decide(runs []StopRun) StopVerdict {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.decided = true
	if !slices.ContainsFunc(runs, failed) {
		return c.pass(runs)
	}
	c.count()
	return c.block(runs)
}

// DecideNow is Decide at the hook's budget, when the Stop did not pass. It
// never waits for a count being written and writes nothing: a Stop not
// counted yet is blocked as one that could not be counted (SR-22f4).
func (c *StopCount) DecideNow(runs []StopRun) StopVerdict {
	if !c.mu.TryLock() {
		return StopVerdict{Runs: runs, Block: true, Uncounted: ErrCountInFlight}
	}
	defer c.mu.Unlock()
	c.decided = true
	if !c.counted && c.err == nil {
		c.err = ErrNotCounted
	}
	return c.block(runs)
}

// pass is the verdict of a Stop whose runs passed: the earlier count is
// reset; c.mu is held.
func (c *StopCount) pass(runs []StopRun) StopVerdict {
	err := c.err
	if resetErr := c.store.Reset(c.key); resetErr != nil {
		err = errors.Join(err, fmt.Errorf("reset stop attempts: %w", resetErr))
	}
	if err != nil && slices.ContainsFunc(runs, StopRun.optedIn) {
		return StopVerdict{Runs: runs, Block: true, Uncounted: err}
	}
	return StopVerdict{Runs: runs}
}

// block is the verdict of a Stop whose runs did not pass; c.mu is held.
func (c *StopCount) block(runs []StopRun) StopVerdict {
	if !c.counted {
		return StopVerdict{Runs: runs, Block: true, Uncounted: c.err}
	}
	verdict := StopVerdict{Runs: runs, Attempt: c.number, Block: c.number <= MaxStopAttempts}
	verdict.Escalate = !verdict.Block
	return verdict
}

// failed reports whether a run keeps the agent from stopping.
func failed(r StopRun) bool { return !r.passed() }

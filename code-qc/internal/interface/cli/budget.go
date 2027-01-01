package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

// hookBudgets are how long each hook may take (SR-22a). Each lies below
// the harness's timeout for the event (plugin/hooks/hooks.json, and
// pi/src/engine.ts for pi), by 10 s for the guard, 60 s for a Stop and
// 20 s for a briefing, so that the answer arrives before the harness gives
// up: Claude Code lets a call through when the guard times out on releases
// before 2.1.295, and lets the agent stop unchecked when a Stop does. An
// observe event (a PostToolUse) has no decision to protect — it answers 0
// whatever happens — so its margin is smaller: the watchdog still answers
// before the harness kills it.
var hookBudgets = map[string]time.Duration{
	"PreToolUse":    20 * time.Second,
	"Stop":          540 * time.Second,
	"SubagentStop":  540 * time.Second,
	"SessionStart":  100 * time.Second,
	"SubagentStart": 100 * time.Second,
	"PostToolUse":   6 * time.Second,
}

// otherBudget is the budget of an event the plugin does not wire, which
// the engine answers without checking anything: the smallest.
const otherBudget = 20 * time.Second

// answerTime is what a hook keeps of its budget for its own answer: every
// program's context ends this long before the budget, so a program that
// does not finish is stopped, its output waited for at most the starter's
// wait delay of 2 s, and the hook answers with what it found before its
// watchdog has to.
const answerTime = 5 * time.Second

// budgetOf is the budget of a hook event.
func (a *App) budgetOf(event string) time.Duration {
	if budget, ok := a.budgets[event]; ok {
		return budget
	}
	return otherBudget
}

// hookRun is one hook event being answered: when it started, its
// budget, its one answer, and for a Stop what the watchdog needs to answer
// as the Stop would.
type hookRun struct {
	event  string
	start  time.Time
	budget time.Duration
	answer *hookAnswer

	mu sync.Mutex
	// count is the Stop's count once it began, and runs its runs of the
	// gates once they ended.
	count *usecase.StopCount
	runs  []usecase.StopRun
}

func newHookRun(event string, budget time.Duration) *hookRun {
	return &hookRun{event: event, start: time.Now(), budget: budget, answer: &hookAnswer{watchdog: make(chan struct{})}}
}

// counting records the Stop's count.
func (r *hookRun) counting(count *usecase.StopCount) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count = count
}

// ran records the Stop's runs of the gates.
func (r *hookRun) ran(runs []usecase.StopRun) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs = runs
}

// stop is the Stop's count, nil before it began, and its runs so far.
func (r *hookRun) stop() (*usecase.StopCount, []usecase.StopRun) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.count, r.runs
}

// hookAnswer is a hook's one answer (SR-22a). The hook's own work and its
// watchdog each give one; the first to claim it writes it to the engine's
// stdout and stderr, and the other writes nothing.
type hookAnswer struct {
	mu      sync.Mutex
	claimed bool
	// watchdog is closed once the watchdog wrote its answer, whose exit
	// status code is.
	watchdog chan struct{}
	code     int
}

// claim reports whether the caller is the first to claim the answer.
func (h *hookAnswer) claim() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.claimed {
		return false
	}
	h.claimed = true
	return true
}

// give writes the hook's own answer, out, unless the watchdog claimed the
// answer first, and returns the exit status the hook ends with: its own,
// or the watchdog's once that answered.
func (h *hookAnswer) give(stdout, stderr io.Writer, out *hookOutput) int {
	if !h.claim() {
		<-h.watchdog
		return h.code
	}
	out.writeTo(stdout, stderr)
	return out.code
}

// given records that the watchdog wrote its answer, with exit status code.
func (h *hookAnswer) given(code int) {
	h.code = code
	close(h.watchdog)
}

// hookOutput is an answer made in memory: what goes to stdout and stderr,
// and the exit status.
type hookOutput struct {
	stdout, stderr bytes.Buffer
	code           int
}

// writeTo writes the answer to the engine's own stdout and stderr. A
// write that fails leaves the harness without an answer, which it takes
// as a failure: nothing else can be told.
func (o *hookOutput) writeTo(stdout, stderr io.Writer) {
	_, _ = o.stdout.WriteTo(stdout)
	_, _ = o.stderr.WriteTo(stderr)
}

// writingTo is the application with its output going to out.
func (a *App) writingTo(out *hookOutput) *App {
	copied := *a
	copied.stdout, copied.stderr = &out.stdout, &out.stderr
	return &copied
}

// watch starts the hook's watchdog: at the budget, unless stopped first,
// it claims the answer, kills every program the engine runs, gives the
// blocking answer of a hook out of budget, naming what was running, and
// exits, whatever the engine is doing then (SR-22a).
func (a *App) watch(run *hookRun) *time.Timer {
	return time.AfterFunc(run.budget, func() {
		if !run.answer.claim() {
			return
		}
		out := &hookOutput{}
		out.code = a.writingTo(out).overBudget(run, stillRunning(a.killAll()))
		out.writeTo(a.stdout, a.stderr)
		run.answer.given(out.code)
		a.exit(out.code)
	})
}

// stillRunning says what the watchdog found running at the budget.
func stillRunning(killed []domain.ProgramTimeout) error {
	if len(killed) == 0 {
		return errors.New("no program was running then, so the engine's own work did not finish: run the check again if the machine was busy, and otherwise report it as an engine bug")
	}
	messages := make([]string, len(killed))
	for i, program := range killed {
		messages[i] = program.Message()
	}
	return fmt.Errorf("still running then: %s", strings.Join(messages, "; "))
}

// budgetSpent reports whether the hook's context reached its deadline,
// answerTime before the budget.
func budgetSpent(ctx context.Context) bool {
	return errors.Is(ctx.Err(), context.DeadlineExceeded)
}

// budgetError is the problem of a hook whose budget ran out: cause is
// what it was doing then.
type budgetError struct {
	event  string
	budget time.Duration
	cause  error
}

func (e *budgetError) Error() string {
	message := fmt.Sprintf("the %s hook ran out of its budget of %s before it could decide", e.event, e.budget)
	if e.cause == nil {
		return message
	}
	return message + ": " + e.cause.Error()
}

func (e *budgetError) Unwrap() error { return e.cause }

// overBudget gives the blocking answer of a hook whose budget ran out,
// with cause, what it was doing then, and returns its exit status: the
// guard denies the call; a Stop is decided as one whose gates did not
// pass, with the runs it finished, so the agent is sent back or, after
// usecase.MaxStopAttempts, let go with the user told; an observe event
// answers 0 with no output, as one that finished does; any other event
// fails as it does on an engine failure.
func (a *App) overBudget(run *hookRun, cause error) int {
	problem := &budgetError{event: run.event, budget: run.budget, cause: cause}
	var err error = problem
	switch run.event {
	case "PreToolUse":
		err = a.deny("millennium-code-qc: " + problem.Error())
	case "Stop", "SubagentStop":
		err = a.stopOverBudget(run, problem)
	case "PostToolUse", "MessageEnd":
		// An observe event answers 0 with no output whatever happened to
		// it: measurements never block, and never noise a session (SR-2).
		err = nil
	}
	if err != nil {
		fmt.Fprintf(a.stderr, "millennium-code-qc: %v\n", err)
		return exitBlocked
	}
	return exitPass
}

// stopOverBudget answers a Stop out of budget as one whose gates did not
// pass, with a block in JSON, never a bare failure, which a harness takes
// as no answer (SR-22f4). It never waits for a count being written: a
// Stop not counted by then is blocked as one that could not be counted.
func (a *App) stopOverBudget(run *hookRun, problem error) error {
	count, runs := run.stop()
	runs = slices.Concat(runs, []usecase.StopRun{{Problem: problem}})
	verdict := usecase.StopVerdict{Runs: runs, Block: true, Uncounted: usecase.ErrNotCounted}
	if count != nil {
		verdict = count.DecideNow(runs)
	}
	return a.answerStop(verdict)
}

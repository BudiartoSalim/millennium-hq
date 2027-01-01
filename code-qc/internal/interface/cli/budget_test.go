package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

// testBudget is every hook's budget in these tests, testReserve what each
// keeps for its answer, and testCountAfter how long a Stop runs before it
// is counted: well before the budget, as 10 s is before 540 s.
const (
	testBudget     = 300 * time.Millisecond
	testReserve    = 150 * time.Millisecond
	testCountAfter = 50 * time.Millisecond
)

// stuck is a step of the engine's own work, outside any program, that
// never ends by itself, whatever its context says: it waits for release
// alone.
type stuck struct{ release chan struct{} }

func newStuck(t *testing.T) stuck {
	s := stuck{release: make(chan struct{})}
	t.Cleanup(s.free)
	return s
}

// free lets the step end, once.
func (s stuck) free() {
	select {
	case <-s.release:
	default:
		close(s.release)
	}
}

// deps is a DepsFactory stuck in the engine's own work: it builds nothing
// until the step is let end, whatever its context says.
func (s stuck) deps(context.Context, string) (Deps, error) {
	<-s.release
	return Deps{}, fmt.Errorf("wrapped: %w", ErrNoRepository)
}

// budgetRun is one hook event run with testBudget, and what its watchdog
// did.
type budgetRun struct {
	stdout, stderr bytes.Buffer
	start          time.Time
	// code is Run's exit status, exited the watchdog's, and kills how
	// often it killed every program.
	code, exited chan int
	kills        atomic.Int32
}

// startHook runs event in the background, with deps building the
// dependencies, attempts counting Stops, and killed what the watchdog
// finds running.
func startHook(t *testing.T, deps DepsFactory, attempts port.AttemptStore, event map[string]any, killed []domain.ProgramTimeout) *budgetRun {
	t.Helper()
	return startCountedHook(t, deps, attempts, event, killed, testCountAfter)
}

// startCountedHook is startHook with a Stop counted after countAfter.
func startCountedHook(t *testing.T, deps DepsFactory, attempts port.AttemptStore, event map[string]any, killed []domain.ProgramTimeout, countAfter time.Duration) *budgetRun {
	t.Helper()
	r := &budgetRun{code: make(chan int, 1), exited: make(chan int, 1), start: time.Now()}
	app := New("t", strings.NewReader(hookEvent(event)), &r.stdout, &r.stderr, deps).WithStopAttempts(usecase.NewStopAttempts(attempts))
	app.budgets = map[string]time.Duration{"PreToolUse": testBudget, "Stop": testBudget, "SessionStart": testBudget}
	app.reserve, app.countAfter = testReserve, countAfter
	app.WithWatchdog(func() []domain.ProgramTimeout { r.kills.Add(1); return killed }, func(code int) { r.exited <- code })
	go func() { r.code <- app.Run(context.Background(), []string{"hook"}) }()
	return r
}

// receive is the next value of c, failing the test past within.
func receive(t *testing.T, c chan int, within time.Duration, what string) int {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(within):
		t.Fatalf("no %s within %s", what, within)
		return 0
	}
}

// watchdogCase is a hook stuck in the engine's own work, and its answer.
type watchdogCase struct {
	name   string
	event  map[string]any
	before int
	// code is the exit status; key the answer's field, "" for text on
	// stderr; want what the answer says.
	code int
	key  string
	want []string
}

func watchdogCases() []watchdogCase {
	stop := map[string]any{"hook_event_name": "Stop", "cwd": "/r", "session_id": "s"}
	budget := "the %s hook ran out of its budget of 300ms before it could decide: no program was running then"
	return []watchdogCase{
		{name: "guard", event: map[string]any{"hook_event_name": "PreToolUse", "cwd": "/r", "tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}},
			key: "hookSpecificOutput", want: []string{`"permissionDecision":"deny"`, fmt.Sprintf(budget, "PreToolUse")}},
		{name: "first Stop", event: stop, key: "decision",
			want: []string{`"decision":"block"`, fmt.Sprintf(budget, "Stop"), "(attempt 1)"}},
		{name: "Stop after three that did not pass", event: stop, before: usecase.MaxStopAttempts, key: "systemMessage",
			want: []string{fmt.Sprintf(budget, "Stop"), "(attempt 4)", "the work is NOT done"}},
		{name: "briefing", event: map[string]any{"hook_event_name": "SessionStart", "cwd": "/r"},
			code: exitBlocked, want: []string{fmt.Sprintf(budget, "SessionStart")}},
	}
}

// At the budget, a hook stuck in the engine's own work, outside any
// program, still answers, once: the watchdog kills every program, gives
// the event's blocking answer, a Stop's as a Stop that did not pass, so
// the fourth escalates, and exits with its status. The hook's own work,
// ending later, writes nothing (SR-22a, SR-22f).
func TestWatchdogAnswersAHookStuckInTheEngine(t *testing.T) {
	for _, tt := range watchdogCases() {
		t.Run(tt.name, func(t *testing.T) {
			s := newStuck(t)
			attempts := &memoryAttempts{counts: map[string]int{"s/": tt.before}}
			r := startHook(t, s.deps, attempts, tt.event, nil)
			code := receive(t, r.exited, testBudget+2*time.Second, "answer from the watchdog")
			if took := time.Since(r.start); took < testBudget {
				t.Errorf("the watchdog answered after %s, before the budget", took)
			}
			answer := r.stdout.String() + r.stderr.String()
			assertWatchdogAnswer(t, tt, code, r.kills.Load(), r.stdout.String(), answer)
			s.free()
			if code := receive(t, r.code, 2*time.Second, "end of the hook"); code != tt.code {
				t.Errorf("Run = %d after the watchdog answered %d", code, tt.code)
			}
			if after := r.stdout.String() + r.stderr.String(); after != answer {
				t.Errorf("the hook answered again after the watchdog:\n%s", after)
			}
		})
	}
}

func assertWatchdogAnswer(t *testing.T, tt watchdogCase, code int, kills int32, stdout, answer string) {
	t.Helper()
	if code != tt.code || kills != 1 {
		t.Errorf("the watchdog exited %d after %d kills, want %d after 1", code, kills, tt.code)
	}
	if tt.key != "" {
		var out map[string]any
		if err := json.Unmarshal([]byte(stdout), &out); err != nil || out[tt.key] == nil {
			t.Errorf("the answer is not one JSON object with %s: %q (%v)", tt.key, stdout, err)
		}
	}
	for _, want := range tt.want {
		if !strings.Contains(answer, want) {
			t.Errorf("the answer lacks %q:\n%s", want, answer)
		}
	}
}

// The watchdog's answer names what was running at the budget as a
// timeout does: the program, its arguments and the special files where it
// reads (SR-22a, SR-22g).
func TestWatchdogNamesWhatWasRunning(t *testing.T) {
	s := newStuck(t)
	running := []domain.ProgramTimeout{{Program: "git", Args: []string{"rev-parse", "--show-toplevel"}, Deadline: time.Second,
		Special: []domain.SpecialFile{{Path: "/r/.git/HEAD", Kind: domain.SpecialNamedPipe}}}}
	r := startHook(t, s.deps, &memoryAttempts{},
		map[string]any{"hook_event_name": "PreToolUse", "cwd": "/r", "tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}}, running)
	receive(t, r.exited, testBudget+2*time.Second, "answer from the watchdog")
	for _, want := range []string{"still running then: ", `\"git\" \"rev-parse\" \"--show-toplevel\"`, `\"/r/.git/HEAD\" is a named pipe`} {
		if !strings.Contains(r.stdout.String(), want) {
			t.Errorf("the answer lacks %q:\n%s", want, r.stdout.String())
		}
	}
}

// untilTheDeadline builds no dependencies: it waits for its context to
// end, as git stopped at its deadline does, and fails with that.
func untilTheDeadline(ctx context.Context, _ string) (Deps, error) {
	<-ctx.Done()
	return Deps{}, fmt.Errorf("find repository root: git rev-parse: %w", ctx.Err())
}

// A hook whose programs reached their deadline, answerTime before the
// budget, answers itself, before the budget, with what stopped it: its
// watchdog kills nothing and does not exit (SR-22a).
func TestAHookAtItsDeadlineAnswersBeforeTheBudget(t *testing.T) {
	tests := []struct {
		name  string
		event map[string]any
		code  int
		want  []string
	}{
		{"guard", map[string]any{"hook_event_name": "PreToolUse", "cwd": "/r", "tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}}, exitPass,
			[]string{`"permissionDecision":"deny"`, "the PreToolUse hook ran out of its budget of 300ms before it could decide: find repository root: git rev-parse: context deadline exceeded"}},
		{"Stop", map[string]any{"hook_event_name": "Stop", "cwd": "/r", "session_id": "s"}, exitPass,
			[]string{`"decision":"block"`, "BLOCKED: find repository root: git rev-parse: context deadline exceeded", "BLOCKED: the Stop hook ran out of its budget of 300ms", "(attempt 1)"}},
		{"briefing", map[string]any{"hook_event_name": "SessionStart", "cwd": "/r"}, exitBlocked,
			[]string{"the SessionStart hook ran out of its budget of 300ms before it could decide: find repository root"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attempts := &memoryAttempts{}
			r := startHook(t, untilTheDeadline, attempts, tt.event, nil)
			code := receive(t, r.code, testBudget, "answer before the budget")
			if code != tt.code {
				t.Errorf("Run = %d, want %d", code, tt.code)
			}
			assertContainsAll(t, r.stdout.String()+r.stderr.String(), tt.want)
			time.Sleep(testBudget)
			if kills := r.kills.Load(); kills != 0 || len(r.exited) != 0 {
				t.Errorf("the watchdog acted too: %d kills, %d exits", kills, len(r.exited))
			}
			if count := attempts.counts["s/"]; tt.name == "Stop" && count != 1 {
				t.Errorf("the Stop counted %d attempts, want 1", count)
			}
		})
	}
}

// One answer: the first to claim it gives it, and the hook, beaten by the
// watchdog, ends with the watchdog's status and writes nothing.
func TestHookAnswerIsGivenOnce(t *testing.T) {
	answer := &hookAnswer{watchdog: make(chan struct{})}
	if !answer.claim() || answer.claim() {
		t.Fatal("claim must succeed once")
	}
	go answer.given(exitBlocked)
	own := &hookOutput{code: exitPass}
	own.stdout.WriteString("own answer")
	var stdout, stderr bytes.Buffer
	if code := answer.give(&stdout, &stderr, own); code != exitBlocked || stdout.Len() != 0 {
		t.Fatalf("give = %d, wrote %q; want the watchdog's status and nothing written", code, stdout.String())
	}
	first := &hookAnswer{watchdog: make(chan struct{})}
	if code := first.give(&stdout, &stderr, own); code != exitPass || stdout.String() != "own answer" || first.claim() {
		t.Fatalf("give = %d, wrote %q; want the hook's own answer, claimed", code, stdout.String())
	}
}

// Each hook's budget lies below the harness's timeout for it, in
// plugin/hooks/hooks.json and in pi's extension, by 10 s for the guard,
// 60 s for a Stop and 20 s for a briefing, so the answer arrives before
// the harness gives up; every event the plugin wires has one. An observe
// event (a PostToolUse) has no decision to protect — it answers 0
// whatever happens (SR-2) — so it keeps a smaller margin: its watchdog
// still answers before the harness kills it.
func TestBudgetsAreBelowTheHarnessTimeouts(t *testing.T) {
	margins := map[string]time.Duration{"PreToolUse": 10 * time.Second, "Stop": 60 * time.Second, "SubagentStop": 60 * time.Second,
		"SessionStart": 20 * time.Second, "SubagentStart": 20 * time.Second, "PostToolUse": 4 * time.Second}
	repository := filepath.Join("..", "..", "..", "..")
	for harness, timeouts := range map[string]map[string]time.Duration{
		"plugin/hooks/hooks.json": claudeTimeouts(t, filepath.Join(repository, "plugin", "hooks", "hooks.json")),
		"pi/src/engine.ts":        piTimeouts(t, filepath.Join(repository, "pi", "src", "engine.ts")),
	} {
		if len(timeouts) == 0 {
			t.Fatalf("%s: no timeouts found", harness)
		}
		for event, timeout := range timeouts {
			budget, ok := hookBudgets[event]
			if !ok || margins[event] == 0 || budget > timeout-margins[event] {
				t.Errorf("%s: %s times out after %s; its budget %s (set: %v) must be at most %s less", harness, event, timeout, budget, ok, margins[event])
			}
		}
	}
	if len(hookBudgets) != len(margins) {
		t.Errorf("budgets %v, want one for each of %v", hookBudgets, margins)
	}
}

// claudeTimeouts are the timeouts hooks.json gives each event's hooks,
// the shortest where it has several.
func claudeTimeouts(t *testing.T, p string) map[string]time.Duration {
	t.Helper()
	var config struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Timeout int `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	data, err := os.ReadFile(p)
	if err != nil || json.Unmarshal(data, &config) != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	each := map[string][]time.Duration{}
	for event, groups := range config.Hooks {
		for _, group := range groups {
			for _, hook := range group.Hooks {
				each[event] = append(each[event], time.Duration(hook.Timeout)*time.Second)
			}
		}
	}
	timeouts := map[string]time.Duration{}
	for event, all := range each {
		if timeouts[event] = slices.Min(all); timeouts[event] <= 0 {
			t.Fatalf("%s: a %s hook has no timeout", p, event)
		}
	}
	return timeouts
}

// piTimeouts are the timeouts pi's extension gives each event, from its
// `timeouts` object of milliseconds.
func piTimeouts(t *testing.T, p string) map[string]time.Duration {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	object := regexp.MustCompile(`export const timeouts = \{([^}]*)\}`).FindSubmatch(data)
	if object == nil {
		t.Fatalf("%s: no `export const timeouts = { ... }`", p)
	}
	timeouts := map[string]time.Duration{}
	for _, entry := range regexp.MustCompile(`(\w+): ([\d_]+)`).FindAllSubmatch(object[1], -1) {
		ms, err := strconv.Atoi(strings.ReplaceAll(string(entry[2]), "_", ""))
		if err != nil {
			t.Fatal(err)
		}
		timeouts[string(entry[1])] = time.Duration(ms) * time.Millisecond
	}
	return timeouts
}

// stuckAttempts is a Stop counter whose writes never end by themselves,
// as one on a file system that hangs: they wait for release alone.
type stuckAttempts struct{ stuck }

func (s stuckAttempts) Increment(string) (int, error) {
	<-s.release
	return 1, nil
}

func (s stuckAttempts) Reset(string) error {
	<-s.release
	return nil
}

// failingStop builds dependencies whose Stop fails at once.
func failingStop(context.Context, string) (Deps, error) {
	return Deps{Root: "/r", Stop: &fakeStop{report: projectFailing}}, nil
}

// SR-22f4: at the budget, a Stop that is not counted, or whose count is
// still being written, is blocked by the watchdog with the JSON answer and
// exit 0, within the budget, never with exit 2 alone, which Claude Code
// would show the agent without holding it to the work; the watchdog never
// waits for the count. A count still being written at the budget is a
// state folder that hangs, named, which only the user can fix (CR-2,
// round 5); one not counted yet is retried by stopping again.
func TestTheWatchdogNeverWaitsForAStopsCount(t *testing.T) {
	tests := []struct {
		name       string
		deps       func(*testing.T) DepsFactory
		countAfter time.Duration
		wants      []string
		unwants    string
	}{
		{"its count is being written", func(*testing.T) DepsFactory { return failingStop }, testCountAfter,
			[]string{"its count was still being written", `"/state/here" (MILLENNIUM_STATE_DIR), did not finish`, domain.UserOnlyFix}, "stopping again retries it"},
		{"it was not counted yet", func(t *testing.T) DepsFactory { return newStuck(t).deps }, time.Hour,
			[]string{"it was not counted before its budget ran out", "stopping again retries it"}, "state folder"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MILLENNIUM_STATE_DIR", "/state/here")
			attempts := stuckAttempts{newStuck(t)}
			r := startCountedHook(t, tt.deps(t), attempts, map[string]any{"hook_event_name": "Stop", "cwd": "/r", "session_id": "s"}, nil, tt.countAfter)
			code := receive(t, r.exited, testBudget+time.Second, "answer from the watchdog")
			assertUncountedAnswer(t, code, r.stdout.String(), tt.wants, tt.unwants)
		})
	}
}

// assertUncountedAnswer checks a Stop blocked by the watchdog without a
// count: one JSON block, exit 0, saying why and what to do (wants), and
// not unwants.
func assertUncountedAnswer(t *testing.T, code int, stdout string, wants []string, unwants string) {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || code != 0 || out["decision"] != "block" {
		t.Fatalf("exit %d, answer %q (%v); want one JSON block and exit 0", code, stdout, err)
	}
	assertSaysAll(t, fmt.Sprint(out["reason"]), append([]string{"this Stop could not be counted"}, wants...))
	if strings.Contains(fmt.Sprint(out["reason"]), unwants) {
		t.Fatalf("%q says %q, which is not what to do about why it was not counted (CR-5, CR-2 round 5)", out["reason"], unwants)
	}
}

// stuckMeasurements is a measurements store whose writes never end by
// themselves, as one on a file system that hangs: they wait for release
// alone.
type stuckMeasurements struct{ release chan struct{} }

func (s *stuckMeasurements) Append(domain.Measurement) error {
	<-s.release
	return nil
}

func (s *stuckMeasurements) Records(int, func(domain.Measurement)) {}

// SR-2: an observe hook stuck in the store — a file system that hangs — is
// answered 0 with no output by the watchdog before its budget, and exits
// 0: measurements never block, and never noise a session. The observe path
// builds no dependencies: it runs no gates and loads no config.
func TestWatchdogAnswersStuckObserveWithZero(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	depsCalls := 0
	deps := func(context.Context, string) (Deps, error) {
		depsCalls++
		return Deps{}, errors.New("the observe path must not build dependencies")
	}
	var stdout, stderr bytes.Buffer
	exited := make(chan int, 1)
	app := New("t", strings.NewReader(hookEvent(map[string]any{
		"hook_event_name": "PostToolUse", "cwd": "/r", "tool_name": "Bash", "duration_ms": 1,
	})), &stdout, &stderr, deps)
	app.budgets = map[string]time.Duration{"PostToolUse": testBudget}
	app.reserve = testReserve
	app.WithMeasurements(&stuckMeasurements{release: release})
	app.WithWatchdog(func() []domain.ProgramTimeout { return nil }, func(code int) { exited <- code })
	go func() { _ = app.Run(context.Background(), []string{"hook"}) }()
	if code := receive(t, exited, testBudget+2*time.Second, "answer from the watchdog"); code != exitPass {
		t.Errorf("the watchdog exited %d, want 0", code)
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("the watchdog answered %q %q, want nothing", stdout.String(), stderr.String())
	}
	if depsCalls != 0 {
		t.Errorf("the observe path built dependencies %d times", depsCalls)
	}
}

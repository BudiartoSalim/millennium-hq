package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

// SR-22f, U-29: a Stop that answers before countAfter writes no count: a
// pass only removes an earlier one, and the timer that would count it is
// set for what is left of countAfter and stopped.
func TestAShortStopWritesNoCount(t *testing.T) {
	timer := &fakeTimer{}
	attempts := &memoryAttempts{counts: map[string]int{}}
	h := &harness{stop: &fakeStop{report: passing}, attempts: attempts, timer: timer}
	if code, out := runHook(t, h, map[string]any{"hook_event_name": "Stop", "cwd": "/r", "session_id": "s"}); code != 0 || out != nil {
		t.Fatalf("exit %d, output %v; want a silent pass", code, out)
	}
	if attempts.increments != 0 || len(timer.delays) != 1 || !timer.stopped {
		t.Fatalf("%d counts written, timer %v (stopped %v); want none written and one timer, stopped", attempts.increments, timer.delays, timer.stopped)
	}
	if d := timer.delays[0]; d <= 9*time.Second || d > 10*time.Second {
		t.Fatalf("the timer is set for %s, want what is left of 10 s", d)
	}
}

// SR-22f2: a Stop counted by its timer that then passes removes the count,
// so the next Stop that fails is attempt 1, not one after the passing
// Stop's.
func TestAStopCountedByItsTimeThatPassesRemovesTheCount(t *testing.T) {
	timer := &fakeTimer{}
	stop := &fakeStop{report: passing, during: timer.elapse}
	attempts := &memoryAttempts{counts: map[string]int{"s/": 2}}
	h := &harness{stop: stop, attempts: attempts, timer: timer}
	event := map[string]any{"hook_event_name": "Stop", "cwd": "/r", "session_id": "s"}
	if code, out := runHook(t, h, event); code != 0 || out != nil || attempts.increments != 1 {
		t.Fatalf("exit %d, output %v, %d counts; want a pass after the Stop was counted once", code, out, attempts.increments)
	}
	stop.report, stop.during = domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "build", Findings: []domain.Finding{{Gate: "build", Rule: "vet"}}}}}, nil
	if _, out := runHook(t, h, event); !strings.Contains(fmt.Sprint(out["reason"]), "(attempt 1)") {
		t.Fatalf("output %v; want the next failing Stop to be attempt 1", out)
	}
}

// SR-22f6: a counter that cannot be written blocks a Stop only when a
// repository it checks is opted in (or could not be checked), saying why
// and that only the user can fix it; elsewhere the Stop passes.
func TestACounterThatCannotBeWrittenBlocksOnlyOptedInStops(t *testing.T) {
	tests := []struct {
		name   string
		report domain.Report
		block  bool
	}{
		{"not opted in", domain.Report{}, false},
		{"opted in, passing", passing, true},
		{"opted in, failing", projectFailing, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			timer := &fakeTimer{}
			attempts := &memoryAttempts{countErr: errors.New("read-only state folder")}
			h := &harness{stop: &fakeStop{report: tt.report, during: timer.elapse}, attempts: attempts, timer: timer}
			code, out := runHook(t, h, map[string]any{"hook_event_name": "Stop", "cwd": "/r", "session_id": "s"})
			if code != 0 || (out != nil) != tt.block {
				t.Fatalf("exit %d, output %v; want blocked: %v", code, out, tt.block)
			}
			if tt.block {
				assertSaysAll(t, fmt.Sprint(out["reason"]), []string{"this Stop could not be counted", "read-only state folder", "engine's state folder (MILLENNIUM_STATE_DIR",
					"only the user can fix this; an agent must not try, and should report it"})
			}
		})
	}
}

// SR-22f5: a Stop whose run panics is an engine bug answered as a run that
// could not decide: counted and blocked, three times, then escalated.
func TestAStopThatPanicsIsCountedAndEscalates(t *testing.T) {
	h := &harness{stop: &fakeStop{panics: "index out of range"}, attempts: &memoryAttempts{}}
	event := map[string]any{"hook_event_name": "Stop", "cwd": "/r", "session_id": "s"}
	for attempt := 1; attempt <= usecase.MaxStopAttempts; attempt++ {
		h.stdout.Reset()
		code, out := runHook(t, h, event)
		if code != 0 || out["decision"] != "block" {
			t.Fatalf("stop %d: exit %d, output %v", attempt, code, out)
		}
		assertSaysAll(t, fmt.Sprint(out["reason"]), []string{"an engine bug", "index out of range", fmt.Sprintf("(attempt %d)", attempt)})
	}
	h.stdout.Reset()
	if code, out := runHook(t, h, event); code != 0 || !strings.Contains(fmt.Sprint(out["systemMessage"]), "the work is NOT done") {
		t.Fatalf("the fourth Stop: exit %d, output %v; want it escalated", code, out)
	}
}

// CR-5 (MR-9), CR-2 (round 5): an uncounted Stop's advice follows its
// cause. A Stop whose budget ran out before it was counted is told that
// stopping again retries it. One whose count was still being written at
// the budget, a write that ran for minutes, is told that the state
// folder's file system may hang, with the folder named as the hook's
// environment sets it, and that only the user can fix it, not to stop
// again. A failing store gets the state folder's requirements, which only
// the user can fix.
func TestAnUncountedStopsAdviceFollowsItsCause(t *testing.T) {
	const stateFolder, retry, hung = "engine's state folder (MILLENNIUM_STATE_DIR", "stopping again retries it", "the file system there may be hung"
	tests := []struct {
		name           string
		cause          error
		stateDir, data string
		wants          []string
		unwants        string
	}{
		{"the store failed", fmt.Errorf("count stop attempts: %w", errors.New("read-only file system")), "", "", []string{stateFolder, domain.UserOnlyFix}, retry},
		{"not counted before the budget", usecase.ErrNotCounted, "/state", "", []string{retry}, "state folder"},
		{"its count still being written, MILLENNIUM_STATE_DIR set", usecase.ErrCountInFlight, "/state\n\x1b[2J", "/data",
			[]string{hung, `state folder, "/state\n\x1b[2J" (MILLENNIUM_STATE_DIR), did not finish`, domain.UserOnlyFix}, retry},
		{"its count still being written, in the plugin's data", usecase.ErrCountInFlight, "", "/data",
			[]string{hung, `within the plugin's data directory "/data" (CLAUDE_PLUGIN_DATA)`, domain.UserOnlyFix}, retry},
		{"its count still being written, neither set", usecase.ErrCountInFlight, "", "",
			[]string{hung, "millennium's folder in your user cache directory", domain.UserOnlyFix}, retry},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MILLENNIUM_STATE_DIR", tt.stateDir)
			t.Setenv("CLAUDE_PLUGIN_DATA", tt.data)
			message := uncountedMessage(usecase.StopVerdict{Block: true, Uncounted: tt.cause, Runs: []usecase.StopRun{{Report: projectFailing}}})
			assertSaysAll(t, message, append([]string{"this Stop could not be counted", tt.cause.Error()}, tt.wants...))
			if strings.Contains(message, tt.unwants) || strings.Contains(message, "\x1b") {
				t.Fatalf("%q: want it not to say %q, and every folder quoted", message, tt.unwants)
			}
		})
	}
}

// CR-4, SR-22f5: a panic before the Stop's counting began, here while the
// session is found, is an engine bug answered as a problem run: counted
// and blocked, three times, then escalated.
func TestAStopWhoseSessionLookupPanicsIsCountedAndEscalates(t *testing.T) {
	attempts := &memoryAttempts{}
	h := &harness{session: &fakeSession{panics: "nil map"}, attempts: attempts}
	event := map[string]any{"hook_event_name": "SubagentStop", "cwd": "/r", "session_id": "s", "agent_id": "a"}
	for attempt := 1; attempt <= usecase.MaxStopAttempts; attempt++ {
		h.stdout.Reset()
		code, out := runHook(t, h, event)
		if code != 0 || out["decision"] != "block" {
			t.Fatalf("stop %d: exit %d, output %v, stderr %q", attempt, code, out, h.stderr.String())
		}
		assertSaysAll(t, fmt.Sprint(out["reason"]), []string{"an engine bug", "nil map", fmt.Sprintf("(attempt %d)", attempt)})
	}
	h.stdout.Reset()
	if code, out := runHook(t, h, event); code != 0 || !strings.Contains(fmt.Sprint(out["systemMessage"]), "the work is NOT done") {
		t.Fatalf("the fourth Stop: exit %d, output %v; want it escalated", code, out)
	}
	if attempts.counts["s/a"] != usecase.MaxStopAttempts+1 {
		t.Fatalf("count %d, want %d", attempts.counts["s/a"], usecase.MaxStopAttempts+1)
	}
}

// panickingAttempts is a Stop counter whose every write panics.
type panickingAttempts struct{}

func (panickingAttempts) Increment(string) (int, error) { panic("counter store") }
func (panickingAttempts) Reset(string) error            { panic("counter store") }

// CR-4: a panic while the Stop is decided is recovered too; when deciding
// it again as an engine bug panics once more, the Stop is still blocked,
// uncounted, with both panics named, never let through.
func TestAStopWhoseCounterPanicsIsBlocked(t *testing.T) {
	var stdout, stderr strings.Builder
	app := New("1.2.3", strings.NewReader(`{"hook_event_name":"Stop","cwd":"/r","session_id":"s"}`), &stdout, &stderr, failingStop)
	app.WithStopAttempts(usecase.NewStopAttempts(panickingAttempts{}))
	if code := app.Run(t.Context(), []string{"hook"}); code != exitBlocked {
		t.Fatalf("exit %d, stdout %q; want the Stop blocked", code, stdout.String())
	}
	assertSaysAll(t, stderr.String(), []string{"an engine bug", "counter store", "and again while it answered"})
}

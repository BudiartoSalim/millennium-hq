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
				assertSaysAll(t, fmt.Sprint(out["reason"]), []string{"this Stop could not be counted", "read-only state folder", "only the user can do this"})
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

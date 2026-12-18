package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

// nestedFailing is a report of the nested repository's own gates that
// blocks.
var nestedFailing = domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "build", Findings: []domain.Finding{{Gate: "build", Rule: "gofmt", Message: "nested change"}}}}}

// SR-24: a Stop from a repository nested in the project checks the
// project's repository and, when the nested one is opted in, the nested
// one's too: either one blocking blocks, each report named by its
// repository, counted as one attempt. One not opted in, or no repository
// at all, adds nothing; one that cannot be opened blocks.
func TestStopHookChecksANestedRepositoryToo(t *testing.T) {
	projectFailing := domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "hygiene", Findings: []domain.Finding{{Gate: "hygiene", Rule: "secret", Message: "project change"}}}}}
	tests := []struct {
		name          string
		project       domain.Report
		nested        *nestedRepository
		key           string
		wants         []string
		nestedChecked bool
	}{
		{"the nested one not opted in", passing, &nestedRepository{stop: &fakeStop{}}, "", nil, true},
		{"the nested one fails", passing, &nestedRepository{stop: &fakeStop{report: nestedFailing}, root: "/p/n"},
			"decision", []string{`in the repository at "/p":`, "passed (gates: 1", `in the repository at "/p/n":`, "[build/gofmt] nested change"}, true},
		{"the project fails, the nested one not opted in", projectFailing, &nestedRepository{stop: &fakeStop{}, root: "/p/n"},
			"decision", []string{"[hygiene/secret] project change"}, true},
		{"the project fails, the nested one passes", projectFailing, &nestedRepository{stop: &fakeStop{report: passing}, root: "/p/n"},
			"decision", []string{`in the repository at "/p":`, "[hygiene/secret] project change", `in the repository at "/p/n":`}, true},
		{"the nested one cannot run its gates", passing, &nestedRepository{stop: &fakeStop{err: errors.New("config broken")}, root: "/p/n"},
			"decision", []string{`in the repository at "/p/n":`, "BLOCKED: config broken"}, true},
		{"the nested one cannot be opened", passing, &nestedRepository{err: errors.New("git timed out")},
			"decision", []string{`the working directory's own repository, inside the repository at "/p":`, "BLOCKED: git timed out"}, false},
		{"no nested repository after all", passing, &nestedRepository{err: fmt.Errorf("x: %w", ErrNoRepository)}, "", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &harness{root: "/p", stop: &fakeStop{report: tt.project}, nested: tt.nested, attempts: &memoryAttempts{}}
			code, out := runHook(t, h, map[string]any{"hook_event_name": "Stop", "cwd": "/p/n", "session_id": "s"})
			assertBothRan(t, code, h, tt.nestedChecked)
			assertStopOutput(t, out, tt.key, "")
			if tt.key != "" {
				assertSaysAll(t, fmt.Sprint(out["reason"]), tt.wants)
			}
			if count := h.attempts.counts["s/"]; (tt.key == "") != (count == 0) || count > 1 {
				t.Fatalf("attempts after the stop: %d; want one counted for a block, none after a pass", count)
			}
		})
	}
}

// assertBothRan fails unless the Stop exited 0 after the project's gates
// ran once and the nested repository was released once, its gates run
// once when nestedChecked.
func assertBothRan(t *testing.T, code int, h *harness, nestedChecked bool) {
	t.Helper()
	if code != 0 || h.stop.calls != 1 || h.nested.closed != 1 {
		t.Fatalf("exit %d after %d project runs, nested released %d times", code, h.stop.calls, h.nested.closed)
	}
	if nestedChecked && h.nested.stop.calls != 1 {
		t.Fatalf("the nested repository's gates ran %d times, want once", h.nested.stop.calls)
	}
}

// assertSaysAll fails unless text says each of wants.
func assertSaysAll(t *testing.T, text string, wants []string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%q does not say %q", text, want)
		}
	}
}

// SR-24: a tool call from a repository nested in the project is decided by
// the project's guard and the nested repository's: either denying denies,
// so an opted-in nested repository's rules stay protected. A nested
// repository that cannot be opened blocks; no repository at all adds
// nothing.
func TestGuardHookAsksANestedRepositorysGuardToo(t *testing.T) {
	deny := func(reason string) *fakeGuard {
		return &fakeGuard{decision: domain.GuardDecision{Deny: true, Reason: reason}}
	}
	tests := []struct {
		name        string
		project     *fakeGuard
		nested      *nestedRepository
		wantCode    int
		wantReason  string
		nestedAsked bool
	}{
		{"both allow", &fakeGuard{}, &nestedRepository{guard: &fakeGuard{}}, 0, "", true},
		{"the nested one denies", &fakeGuard{}, &nestedRepository{guard: deny("nested rules are protected")}, 0, "nested rules are protected", true},
		{"the project denies", deny("project rules are protected"), &nestedRepository{guard: &fakeGuard{}}, 0, "project rules are protected", false},
		{"the nested one cannot be opened", &fakeGuard{}, &nestedRepository{guard: &fakeGuard{}, err: errors.New("git timed out")}, 2, "", false},
		{"no nested repository after all", &fakeGuard{}, &nestedRepository{guard: &fakeGuard{}, err: fmt.Errorf("x: %w", ErrNoRepository)}, 0, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			skipUnixPaths(t)
			h := &harness{root: "/p", guard: tt.project, nested: tt.nested}
			code, out := runHook(t, h, map[string]any{"hook_event_name": "PreToolUse", "cwd": "/p/n", "tool_name": "Write", "tool_input": map[string]any{"file_path": "/p/n/f.go"}})
			reason := ""
			if specific, ok := out["hookSpecificOutput"].(map[string]any); ok {
				reason = fmt.Sprint(specific["permissionDecisionReason"])
			}
			if code != tt.wantCode || reason != tt.wantReason {
				t.Fatalf("exit %d, reason %q; want %d, %q (stderr %s)", code, reason, tt.wantCode, tt.wantReason, h.stderr.String())
			}
			if asked := tt.nested.guard.got.Tool != ""; asked != tt.nestedAsked {
				t.Fatalf("the nested repository's guard asked: %v, want %v", asked, tt.nestedAsked)
			}
			if wantClosed := map[bool]int{true: 0, false: 1}[tt.name == "the project denies"]; tt.nested.closed != wantClosed {
				t.Fatalf("the nested repository released %d times, want %d", tt.nested.closed, wantClosed)
			}
		})
	}
}

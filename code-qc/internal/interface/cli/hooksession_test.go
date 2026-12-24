package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

// ownFailing and projectFailing are reports of the working directory's own
// repository's gates, and the project's, that block.
var (
	ownFailing     = domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "build", Findings: []domain.Finding{{Gate: "build", Rule: "gofmt", Message: "own change"}}}}}
	projectFailing = domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "hygiene", Findings: []domain.Finding{{Gate: "hygiene", Rule: "secret", Message: "project change"}}}}}
)

// SR-24 (U-28): a Stop checks the project's repository and the working
// directory's own: either one blocking blocks, each report named by its
// repository, counted as one attempt. One not opted in, or no repository
// at all, adds nothing; one that cannot be opened blocks.
func TestStopHookChecksTheProjectAndTheOwnRepository(t *testing.T) {
	tests := []struct {
		name       string
		project    domain.Report
		own        *sessionRepository
		key        string
		wants      []string
		ownChecked bool
	}{
		{"the own one not opted in", passing, &sessionRepository{}, "", nil, true},
		{"the own one fails", passing, &sessionRepository{stop: &fakeStop{report: ownFailing}, root: "/p/n"},
			"decision", []string{`in the repository at "/p":`, "passed (gates: 1", `in the repository at "/p/n":`, "[build/gofmt] own change"}, true},
		{"the project fails, the own one not opted in", projectFailing, &sessionRepository{root: "/p/n"},
			"decision", []string{"[hygiene/secret] project change"}, true},
		{"the project fails, the own one passes", projectFailing, &sessionRepository{stop: &fakeStop{report: passing}, root: "/p/n"},
			"decision", []string{`in the repository at "/p":`, "[hygiene/secret] project change", `in the repository at "/p/n":`}, true},
		{"the own one cannot run its gates", passing, &sessionRepository{stop: &fakeStop{err: errors.New("config broken")}, root: "/p/n"},
			"decision", []string{`in the repository at "/p/n":`, "BLOCKED: config broken"}, true},
		{"the own one cannot be opened", passing, &sessionRepository{err: errors.New("git timed out"), root: "/p/n"},
			"decision", []string{"BLOCKED: git timed out"}, false},
		{"no own repository after all", passing, &sessionRepository{err: fmt.Errorf("x: %w", ErrNoRepository)}, "", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			project := &sessionRepository{stop: &fakeStop{report: tt.project}, root: "/p"}
			h := &harness{session: &fakeSession{project: []*sessionRepository{project}, own: tt.own}, attempts: &memoryAttempts{}}
			code, out := runHook(t, h, map[string]any{"hook_event_name": "Stop", "cwd": "/p/n", "session_id": "s"})
			if code != 0 || project.stop.calls != 1 || project.closed != 1 {
				t.Fatalf("exit %d after %d project runs (released %d times)", code, project.stop.calls, project.closed)
			}
			if tt.ownChecked && (tt.own.stop.calls != 1 || tt.own.closed != 1) {
				t.Fatalf("the own repository ran %d times, released %d times; want once each", tt.own.stop.calls, tt.own.closed)
			}
			assertStopOutput(t, out, tt.key, "")
			assertSaysAll(t, fmt.Sprint(out["reason"]), tt.wants)
			if count := h.attempts.counts["s/"]; (tt.key == "") != (count == 0) || count > 1 {
				t.Fatalf("attempts after the stop: %d; want one counted for a block, none after a pass", count)
			}
		})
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

// SR-24f (U-32): when the project's run blocks while the agent works
// outside its checkout, the answer heads it as the session's project,
// which every Stop checks, quoted and bounded, says what the agent does and
// gives the user's way out; three Stops block, the fourth escalates. An
// enclosing repository's failing run is named so too.
func TestStopHookNamesTheSessionsProject(t *testing.T) {
	hostile := "/p\n\x1b[2J" + strings.Repeat("x", 300)
	project := &sessionRepository{stop: &fakeStop{report: projectFailing}, root: hostile}
	h := &harness{session: &fakeSession{project: []*sessionRepository{project}, own: &sessionRepository{root: "/q"}, outside: true}, attempts: &memoryAttempts{}}
	event := map[string]any{"hook_event_name": "Stop", "cwd": "/q", "session_id": "s"}
	for attempt := 1; attempt <= usecase.MaxStopAttempts; attempt++ {
		code, out := runHook(t, h, event)
		reason := fmt.Sprint(out["reason"])
		if code != 0 || out["decision"] != "block" {
			t.Fatalf("stop %d: exit %d, output %v", attempt, code, out)
		}
		assertSaysAll(t, reason, []string{`in the session's project "/p\n\x1b[2Jxxx`, "(`CLAUDE_PROJECT_DIR`), which every Stop of this session checks:",
			"an agent whose task did not change these files must not change them: report them instead",
			"commit or stash the project's own changes, or start the session in the task's folder", fmt.Sprintf("(attempt %d)", attempt)})
		if strings.ContainsAny(reason, "\x1b") || strings.Contains(reason, strings.Repeat("x", 250)) {
			t.Fatalf("the project's folder is shown unquoted or whole: %q", reason)
		}
		h.stdout.Reset()
	}
	if code, out := runHook(t, h, event); code != 0 || !strings.Contains(fmt.Sprint(out["systemMessage"]), "the work is NOT done") {
		t.Fatalf("the fourth Stop: exit %d, output %v; want it escalated", code, out)
	}
	enclosing := &sessionRepository{stop: &fakeStop{report: projectFailing}, root: "/mono", role: domain.EnclosingRepository}
	h = &harness{session: &fakeSession{project: []*sessionRepository{{root: "/mono/svc"}, enclosing}}}
	_, out := runHook(t, h, event)
	assertSaysAll(t, fmt.Sprint(out["reason"]), []string{`in "/mono", an opted-in repository around the session's project`, "must not change them"})
}

// SEC-2 (round 5): the Stop's and the guard's headings name where the
// project's folder came from, CLAUDE_PROJECT_DIR or, as under pi, the
// hook's cwd, and a repository by its role: with the nearest left out,
// the first one listed is named as one around the project.
func TestHookHeadingsNameTheProjectsSourceAndRole(t *testing.T) {
	skipUnixPaths(t)
	tests := []struct {
		name    string
		source  domain.ProjectFolderSource
		role    domain.ProjectRole
		heading string
		unwants string
	}{
		{"CLAUDE_PROJECT_DIR set", domain.FromProjectDir, domain.NearestRepository, "in the session's project \"/p\" (`CLAUDE_PROJECT_DIR`)", "the hook's `cwd`"},
		{"CLAUDE_PROJECT_DIR not set", domain.FromHookCwd, domain.NearestRepository,
			"in the session's project \"/p\" (the hook's `cwd`, as under pi, which sets no `CLAUDE_PROJECT_DIR`)", "(`CLAUDE_PROJECT_DIR`)"},
		{"the nearest left out", domain.FromHookCwd, domain.EnclosingRepository, "in \"/p\", an opted-in repository around the session's project", "the session's project \"/p\""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deny := &fakeGuard{decision: domain.GuardDecision{Deny: true, Reason: "millennium-code-qc: project rules are protected"}}
			project := &sessionRepository{stop: &fakeStop{report: projectFailing}, guard: deny, root: "/p", role: tt.role}
			h := &harness{session: &fakeSession{project: []*sessionRepository{project}, outside: true, source: tt.source}}
			_, out := runHook(t, h, map[string]any{"hook_event_name": "Stop", "cwd": "/q", "session_id": "s"})
			assertHeaded(t, fmt.Sprint(out["reason"]), tt.heading, tt.unwants)
			h.stdout.Reset()
			_, out = runHook(t, h, map[string]any{"hook_event_name": "PreToolUse", "cwd": "/q", "tool_name": "Write", "tool_input": map[string]any{"file_path": "/q/f.go"}})
			specific, _ := out["hookSpecificOutput"].(map[string]any)
			assertHeaded(t, fmt.Sprint(specific["permissionDecisionReason"]), tt.heading, tt.unwants)
		})
	}
}

// assertHeaded fails unless text says heading and not unwants.
func assertHeaded(t *testing.T, text, heading, unwants string) {
	t.Helper()
	if !strings.Contains(text, heading) || strings.Contains(text, unwants) {
		t.Errorf("%q: want it headed %q, and not to say %q", text, heading, unwants)
	}
}

// SR-24c (U-33): a SubagentStop is decided as a Stop is: from a linked
// worktree of the project, the project and the worktree are both checked,
// every time, so the project's failing change blocks a subagent whose
// worktree passes, and the worktree's own failing change blocks it too.
func TestASubagentStopChecksTheProjectAndItsWorktree(t *testing.T) {
	tests := []struct {
		name, event  string
		project, own domain.Report
		wants        []string
	}{
		{"the project fails", "Stop", projectFailing, passing, []string{"[hygiene/secret] project change", "which every Stop of this session checks"}},
		{"the project fails", "SubagentStop", projectFailing, passing, []string{"[hygiene/secret] project change", "which every Stop of this session checks"}},
		{"the worktree fails", "Stop", passing, ownFailing, []string{"[build/gofmt] own change", `in the repository at "/p/.claude/worktrees/x":`}},
		{"the worktree fails", "SubagentStop", passing, ownFailing, []string{"[build/gofmt] own change", `in the repository at "/p/.claude/worktrees/x":`}},
	}
	for _, tt := range tests {
		t.Run(tt.name+", "+tt.event, func(t *testing.T) {
			project := &sessionRepository{stop: &fakeStop{report: tt.project}, root: "/p"}
			own := &sessionRepository{stop: &fakeStop{report: tt.own}, root: "/p/.claude/worktrees/x"}
			h := &harness{session: &fakeSession{project: []*sessionRepository{project}, own: own, outside: true}}
			code, out := runHook(t, h, map[string]any{"hook_event_name": tt.event, "cwd": own.root, "session_id": "s", "agent_id": "a"})
			if code != 0 || project.stop.calls != 1 || own.stop.calls != 1 || out["decision"] != "block" {
				t.Fatalf("exit %d, output %v; project checked %d times, worktree %d; want both checked once and the Stop blocked", code, out, project.stop.calls, own.stop.calls)
			}
			assertSaysAll(t, fmt.Sprint(out["reason"]), tt.wants)
		})
	}
}

// SR-24, SR-24d: a tool call is decided by the project's guard and the
// working directory's own repository's, never one in the other's place:
// either denying denies. The project's deny, while the agent works outside
// it, names the project. An own repository that cannot be opened blocks;
// no repository at all adds nothing.
func TestGuardHookAsksEveryRepositorysGuard(t *testing.T) {
	deny := func(reason string) *fakeGuard {
		return &fakeGuard{decision: domain.GuardDecision{Deny: true, Reason: reason}}
	}
	tests := []struct {
		name       string
		project    *sessionRepository
		own        *sessionRepository
		wantCode   int
		wantReason string
		ownAsked   bool
	}{
		{"both allow", &sessionRepository{guard: &fakeGuard{}}, &sessionRepository{guard: &fakeGuard{}}, 0, "", true},
		{"the own one denies", &sessionRepository{guard: &fakeGuard{}}, &sessionRepository{guard: deny("own rules are protected")}, 0, "own rules are protected", true},
		{"the project denies", &sessionRepository{guard: deny("millennium-code-qc: project rules are protected"), root: "/p"}, &sessionRepository{guard: &fakeGuard{}}, 0,
			"millennium-code-qc: in the session's project \"/p\" (`CLAUDE_PROJECT_DIR`), whose rules apply to every tool call of this session: project rules are protected", false},
		{"the own one cannot be opened", &sessionRepository{guard: &fakeGuard{}}, &sessionRepository{guard: &fakeGuard{}, err: errors.New("git timed out")}, 2, "", false},
		{"no own repository after all", &sessionRepository{guard: &fakeGuard{}}, &sessionRepository{guard: &fakeGuard{}, err: fmt.Errorf("x: %w", ErrNoRepository)}, 0, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			skipUnixPaths(t)
			h := &harness{session: &fakeSession{project: []*sessionRepository{tt.project}, own: tt.own, outside: true}}
			code, out := runHook(t, h, map[string]any{"hook_event_name": "PreToolUse", "cwd": "/q", "tool_name": "Write", "tool_input": map[string]any{"file_path": "/q/f.go"}})
			reason := ""
			if specific, ok := out["hookSpecificOutput"].(map[string]any); ok {
				reason = fmt.Sprint(specific["permissionDecisionReason"])
			}
			if code != tt.wantCode || reason != tt.wantReason {
				t.Fatalf("exit %d, reason %q; want %d, %q (stderr %s)", code, reason, tt.wantCode, tt.wantReason, h.stderr.String())
			}
			if asked := tt.own.guard.got.Tool != ""; asked != tt.ownAsked {
				t.Fatalf("the own repository's guard asked: %v, want %v", asked, tt.ownAsked)
			}
		})
	}
}

// SR-24f: a guard that cannot decide because of the project's own files,
// here a worktree record it cannot read, blocks naming the project and
// saying only the user can fix it.
func TestTheProjectsGuardFailureSaysOnlyTheUserCanFixIt(t *testing.T) {
	skipUnixPaths(t)
	project := &sessionRepository{root: "/p", err: errors.New(`the worktree record's file "/p/.git/worktrees/x/gitdir" is a named pipe`)}
	h := &harness{session: &fakeSession{project: []*sessionRepository{project}, outside: true}}
	code, _ := runHook(t, h, map[string]any{"hook_event_name": "PreToolUse", "cwd": "/q", "tool_name": "Write", "tool_input": map[string]any{"file_path": "/q/f.go"}})
	if code != exitBlocked {
		t.Fatalf("exit %d, want the call blocked", code)
	}
	assertSaysAll(t, h.stderr.String(), []string{`in the session's project "/p"`, `"/p/.git/worktrees/x/gitdir" is a named pipe`, "only the user can fix this"})
}

// SR-24a, SR-24b: the session's problem (CLAUDE_PROJECT_DIR that cannot be
// the project's, a project whose `.git` is missing) blocks every hook; a
// Stop is a run that could not decide, counted like any other, so it
// escalates.
func TestTheSessionsProblemBlocksEveryHook(t *testing.T) {
	problem := errors.New("CLAUDE_PROJECT_DIR is \"relative\", which is not an absolute path")
	h := &harness{session: &fakeSession{problem: problem}, attempts: &memoryAttempts{}}
	for _, event := range []string{"PreToolUse", "SessionStart"} {
		h.stderr.Reset()
		if code, _ := runHook(t, h, map[string]any{"hook_event_name": event, "cwd": "/r", "tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}}); code != exitBlocked || !strings.Contains(h.stderr.String(), "CLAUDE_PROJECT_DIR is") {
			t.Fatalf("%s: exit %d, stderr %q; want it blocked naming the variable", event, code, h.stderr.String())
		}
	}
	stop := map[string]any{"hook_event_name": "Stop", "cwd": "/r", "session_id": "s"}
	for attempt := 1; attempt <= usecase.MaxStopAttempts; attempt++ {
		h.stdout.Reset()
		if code, out := runHook(t, h, stop); code != 0 || !strings.Contains(fmt.Sprint(out["reason"]), "BLOCKED: CLAUDE_PROJECT_DIR is") {
			t.Fatalf("stop %d: exit %d, output %v", attempt, code, out)
		}
	}
	h.stdout.Reset()
	if code, out := runHook(t, h, stop); code != 0 || out["systemMessage"] == nil {
		t.Fatalf("the fourth Stop: exit %d, output %v; want it escalated", code, out)
	}
}

// CR-2, SR-22f: a Stop with no repository to check passes and never
// touches the counter, so one that cannot be written blocks nothing there.
func TestAStopWithNothingToCheckNeverTouchesTheCounter(t *testing.T) {
	attempts := &memoryAttempts{countErr: errors.New("read-only state folder"), resetErr: errors.New("read-only state folder")}
	h := &harness{session: &fakeSession{}, attempts: attempts}
	code, out := runHook(t, h, map[string]any{"hook_event_name": "Stop", "cwd": "/tmp", "session_id": "s"})
	if code != 0 || out != nil || attempts.calls != 0 {
		t.Fatalf("exit %d, output %v, %d counter calls, stderr %q; want a silent pass that never touches the counter", code, out, attempts.calls, h.stderr.String())
	}
}

// SessionStart briefs from the working directory's own repository when it
// is opted in, else from the project's.
func TestTheBriefingComesFromTheRepositoryAtHand(t *testing.T) {
	ownCfg := domain.Config{PythonTypeCheck: domain.PythonTypeCheckMypy}
	tests := []struct {
		name     string
		own      fakeConfig
		wantMypy bool
	}{
		{"the own one opted in", fakeConfig{cfg: ownCfg, enabled: true}, true},
		{"the own one not opted in", fakeConfig{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			project := &sessionRepository{config: fakeConfig{enabled: true}}
			h := &harness{session: &fakeSession{project: []*sessionRepository{project}, own: &sessionRepository{config: tt.own}}}
			code, out := runHook(t, h, map[string]any{"hook_event_name": "SessionStart", "cwd": "/q"})
			specific, _ := out["hookSpecificOutput"].(map[string]any)
			text := fmt.Sprint(specific["additionalContext"])
			if code != 0 || !strings.Contains(text, "millennium is active") || strings.Contains(text, "does not run mypy") != tt.wantMypy {
				t.Fatalf("exit %d, context %q; want mypy named: %v", code, text, tt.wantMypy)
			}
		})
	}
}

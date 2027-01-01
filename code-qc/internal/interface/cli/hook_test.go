package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

type fakeGuard struct {
	decision domain.GuardDecision
	got      domain.ToolCall
}

func (f *fakeGuard) Execute(_ context.Context, call domain.ToolCall) domain.GuardDecision {
	f.got = call
	return f.decision
}

// fakeStop is a Stop's run of the gates: during, when set, runs while
// the gates do, and panics, when set, is what they panic with.
type fakeStop struct {
	report domain.Report
	err    error
	calls  int
	during func()
	panics any
}

func (f *fakeStop) Execute(context.Context) (domain.Report, error) {
	f.calls++
	if f.during != nil {
		f.during()
	}
	if f.panics != nil {
		panic(f.panics)
	}
	return f.report, f.err
}

// memoryAttempts is an attempt store in memory, which fails as told, and
// counts how often it was called.
type memoryAttempts struct {
	counts             map[string]int
	countErr, resetErr error
	calls, increments  int
}

func (m *memoryAttempts) Increment(key string) (int, error) {
	m.calls++
	m.increments++
	if m.countErr != nil {
		return 0, m.countErr
	}
	if m.counts == nil {
		m.counts = map[string]int{}
	}
	m.counts[key]++
	return m.counts[key], nil
}

func (m *memoryAttempts) Reset(key string) error {
	m.calls++
	delete(m.counts, key)
	return m.resetErr
}

// memoryMeasurements is a measurements store in memory: it keeps the records it
// was given and the days it was asked for, and fails or panics as told,
// for the tests of what measurements must never change (SR-2).
type memoryMeasurements struct {
	records []domain.Measurement
	days    int
	err     error
	panics  bool
}

func (m *memoryMeasurements) Append(rec domain.Measurement) error {
	if m.panics {
		panic("the store is broken")
	}
	if m.err != nil {
		return m.err
	}
	m.records = append(m.records, rec)
	return nil
}

func (m *memoryMeasurements) Records(days int, visit func(domain.Measurement)) {
	m.days = days
	for _, rec := range m.records {
		visit(rec)
	}
}

type fakeScope struct {
	report domain.Report
	err    error
	got    usecase.ScopeInput
}

func (f *fakeScope) Execute(_ context.Context, in usecase.ScopeInput) (domain.Report, error) {
	f.got = in
	return f.report, f.err
}

func hookEvent(fields map[string]any) string {
	data, _ := json.Marshal(fields)
	return string(data)
}

func runHook(t *testing.T, h *harness, fields map[string]any) (int, map[string]any) {
	t.Helper()
	h.stdin.WriteString(hookEvent(fields))
	code := h.run(t, "hook")
	var out map[string]any
	if h.stdout.Len() > 0 {
		if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil {
			t.Fatalf("hook output is not JSON: %q", h.stdout.String())
		}
	}
	return code, out
}

// skipUnixPaths skips a test written with Unix paths on Windows, where
// "/r" is rooted but not absolute and the hook rightly refuses it (see
// joinToolPath). Windows paths have their own tests: TestJoinToolPath, and
// the end-to-end TestHookFollowsJunctionsOnWindows.
func skipUnixPaths(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("written with Unix paths, which are not absolute on Windows")
	}
}

func TestPreToolUseHook(t *testing.T) {
	skipUnixPaths(t)
	h := &harness{guard: &fakeGuard{decision: domain.GuardDecision{Deny: true, Reason: "protected"}}, root: "/repo", config: fakeConfig{enabled: true}}
	code, out := runHook(t, h, map[string]any{
		"hook_event_name": "PreToolUse", "cwd": "/repo/sub", "session_id": "s",
		"tool_name": "Edit", "tool_input": map[string]any{"file_path": "/repo/.millennium/config.json"},
		"agent_type": "millennium:software-engineer",
	})
	if code != 0 || h.gotDir != "/repo/sub" {
		t.Fatalf("exit %d, deps built in %q", code, h.gotDir)
	}
	specific, _ := out["hookSpecificOutput"].(map[string]any)
	if specific["permissionDecision"] != "deny" || specific["permissionDecisionReason"] != "protected" {
		t.Fatalf("output = %v", out)
	}
	got := h.guard.got
	if got.Role != "software-engineer" || got.Tool != "Edit" || !slices.Equal(got.Targets, []string{"/repo/.millennium/config.json"}) || !slices.Equal(got.Paths, []string{".millennium/config.json"}) {
		t.Fatalf("guard got %+v", got)
	}
}

// The hook works out only what the guard's rules read: nothing for a call
// no path rule applies to, the targets for a write, and the paths in the
// worktrees for a role rule.
func TestPreToolUsePaths(t *testing.T) {
	skipUnixPaths(t)
	tests := []struct {
		tool, role   string
		input        map[string]any
		targets, rel []string
	}{
		{"Read", "", map[string]any{"file_path": "/r/a.go"}, nil, nil},
		{"Grep", "", map[string]any{"pattern": "x"}, nil, nil},
		{"Read", "qa-tester", map[string]any{"file_path": "/r/a.go"}, []string{"/r/a.go"}, []string{"a.go"}},
		{"Grep", "millennium:qa-tester", map[string]any{"pattern": "x"}, []string{"/r"}, []string{""}},
		{"Glob", "qa-tester", map[string]any{"pattern": "*.go", "path": "src"}, []string{"/r/src"}, []string{"src"}},
		{"NotebookEdit", "", map[string]any{"notebook_path": "/r/n.ipynb"}, []string{"/r/n.ipynb"}, nil},
		{"Write", "qa-tester", map[string]any{"file_path": "/r/tests/acceptance/a_test.go"}, []string{"/r/tests/acceptance/a_test.go"}, nil},
		{"MultiEdit", "software-engineer", map[string]any{"file_path": "/r/x/y.go"}, []string{"/r/x/y.go"}, []string{"x/y.go"}},
		{"Bash", "qa-tester", map[string]any{"command": "ls"}, nil, nil},
		{"Edit", "", map[string]any{}, nil, nil},
	}
	for _, tt := range tests {
		h := &harness{root: "/r", config: fakeConfig{enabled: true}}
		event := map[string]any{"hook_event_name": "PreToolUse", "cwd": "/r", "tool_name": tt.tool, "tool_input": tt.input, "agent_type": tt.role}
		if code, out := runHook(t, h, event); code != 0 || out != nil {
			t.Fatalf("%s: exit %d, output %v", tt.tool, code, out)
		}
		if !slices.Equal(h.guard.got.Targets, tt.targets) || !slices.Equal(h.guard.got.Paths, tt.rel) {
			t.Errorf("%s by %q: targets %q, paths %q; want %q, %q", tt.tool, tt.role, h.guard.got.Targets, h.guard.got.Paths, tt.targets, tt.rel)
		}
	}
}

func TestStopHook(t *testing.T) {
	failing := domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "hygiene", Findings: []domain.Finding{{Gate: "hygiene", Rule: "secret", Message: "a key"}}}}}
	tests := []struct {
		name   string
		stop   *fakeStop
		before int
		key    string
		want   string
	}{
		{"pass", &fakeStop{report: passing}, 2, "", ""},
		{"not opted in", &fakeStop{}, 1, "", ""},
		{"block", &fakeStop{report: failing}, 0, "decision", "[hygiene/secret]"},
		{"escalate", &fakeStop{report: failing}, usecase.MaxStopAttempts, "systemMessage", "the work is NOT done"},
		{"problem", &fakeStop{err: errors.New("config removed")}, 1, "decision", "BLOCKED: config removed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &harness{stop: tt.stop, attempts: &memoryAttempts{counts: map[string]int{"s/a1": tt.before}}}
			code, out := runHook(t, h, map[string]any{"hook_event_name": "SubagentStop", "cwd": "/w", "session_id": "s", "agent_id": "a1"})
			if code != 0 || tt.stop.calls != 1 {
				t.Fatalf("exit %d after %d gate runs", code, tt.stop.calls)
			}
			assertStopOutput(t, out, tt.key, tt.want)
			if count := h.attempts.counts["s/a1"]; tt.key == "" && count != 0 || tt.key != "" && count != tt.before+1 {
				t.Fatalf("attempts after the stop: %d (before %d)", count, tt.before)
			}
		})
	}
}

// SR-22f: a Stop is counted before the dependencies are built, so a Stop
// whose repository cannot even be opened (git hangs until its deadline, a
// crash) counts like any other that does not pass: it is blocked, with the
// reason, and after usecase.MaxStopAttempts the agent is let go with the
// user told. Outside any repository a Stop passes and the count is reset.
func TestStopHookCountsStopsWhoseDependenciesFail(t *testing.T) {
	h := &harness{depsErr: errors.New("git rev-parse: timed out"), attempts: &memoryAttempts{}}
	event := map[string]any{"hook_event_name": "Stop", "cwd": "/r", "session_id": "s"}
	for attempt := 1; attempt <= usecase.MaxStopAttempts; attempt++ {
		code, out := runHook(t, h, event)
		if code != 0 || out["decision"] != "block" || !strings.Contains(fmt.Sprint(out["reason"]), "BLOCKED: git rev-parse: timed out") {
			t.Fatalf("stop %d: exit %d, output %v; want it blocked with the reason", attempt, code, out)
		}
		h.stdout.Reset()
	}
	code, out := runHook(t, h, event)
	if code != 0 || out["systemMessage"] == nil || !strings.Contains(fmt.Sprint(out["systemMessage"]), "the work is NOT done") {
		t.Fatalf("stop %d: exit %d, output %v; want it escalated", usecase.MaxStopAttempts+1, code, out)
	}
	h.stdout.Reset()
	h.depsErr = fmt.Errorf("wrapped: %w", ErrNoRepository)
	if code, out := runHook(t, h, event); code != 0 || out != nil || h.attempts.counts["s/"] != 0 {
		t.Fatalf("outside any repository: exit %d, output %v, count %d; want a silent pass that resets the count", code, out, h.attempts.counts["s/"])
	}
}

// assertStopOutput checks the hook's answer: nothing for a pass, otherwise
// the expected field carrying the expected text.
func assertStopOutput(t *testing.T, out map[string]any, key, want string) {
	t.Helper()
	if key == "" {
		if out != nil {
			t.Fatalf("a passing stop prints nothing, got %v", out)
		}
		return
	}
	text := fmt.Sprint(out["reason"], out["systemMessage"])
	if _, ok := out[key]; !ok || !strings.Contains(text, want) {
		t.Fatalf("output = %v, want %s containing %q", out, key, want)
	}
	if key == "decision" && out["decision"] != "block" {
		t.Fatalf("decision = %v", out["decision"])
	}
}

// AC-1: a Stop records one gate_run per repository it checked: the
// project, the session, the harness the event names, the fast tier, the
// outcome and the run's times. The default harness is Claude Code.
func TestStopHookRecordsGateRuns(t *testing.T) {
	tests := []struct {
		name        string
		event       map[string]any
		wantHarness string
	}{
		{"a Claude Code Stop", map[string]any{"hook_event_name": "Stop", "cwd": "/w", "session_id": "s"}, "claude-code"},
		{"a pi SubagentStop", map[string]any{"hook_event_name": "SubagentStop", "cwd": "/w", "session_id": "s", "harness": "pi"}, "pi"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report := domain.Report{Enabled: true, DurationMs: 42, Results: []domain.GateResult{{Gate: "hygiene", DurationMs: 42}}}
			h := &harness{
				session:      &fakeSession{project: []*sessionRepository{{root: "/repo", stop: &fakeStop{report: report}}}},
				measurements: &memoryMeasurements{},
			}
			if code, _ := runHook(t, h, tt.event); code != 0 {
				t.Fatalf("exit %d; stderr %q", code, h.stderr.String())
			}
			if len(h.measurements.records) != 1 {
				t.Fatalf("records = %+v, want one", h.measurements.records)
			}
			assertGateRunRecord(t, h.measurements.records[0], tt.wantHarness)
		})
	}
}

// assertGateRunRecord checks the gate_run record of a Stop: the run of the
// repository it checked, by the session and the harness the event names,
// of the fast tier, with the run's outcome and times.
func assertGateRunRecord(t *testing.T, rec domain.Measurement, wantHarness string) {
	t.Helper()
	if rec.Kind != domain.KindGateRun || rec.Project != "/repo" || rec.Session != "s" || rec.Harness != wantHarness {
		t.Fatalf("record = %+v, want the run of /repo by %s", rec, wantHarness)
	}
	if rec.Tier != domain.TierFast || rec.Outcome != domain.OutcomePass || rec.DurationMs != 42 {
		t.Errorf("record = %+v, want the fast tier, a pass, 42 ms", rec)
	}
	if len(rec.Gates) != 1 || rec.Gates[0].Gate != "hygiene" || rec.Gates[0].DurationMs != 42 {
		t.Errorf("record's gates = %+v, want hygiene at 42 ms", rec.Gates)
	}
}

// SEC-3: a Stop's gate_run project is bounded too: a repository path
// past maxPathBytes records "", never a fragment.
func TestStopGateRunProjectIsBounded(t *testing.T) {
	report := domain.Report{Enabled: true, DurationMs: 1, Results: []domain.GateResult{{Gate: "hygiene", DurationMs: 1}}}
	h := &harness{
		session:      &fakeSession{project: []*sessionRepository{{root: "/" + strings.Repeat("p", maxPathBytes), stop: &fakeStop{report: report}}}},
		measurements: &memoryMeasurements{},
	}
	if code, _ := runHook(t, h, map[string]any{"hook_event_name": "Stop", "cwd": "/w", "session_id": "s"}); code != 0 {
		t.Fatalf("exit %d; stderr %q", code, h.stderr.String())
	}
	if len(h.measurements.records) != 1 || h.measurements.records[0].Project != "" {
		t.Fatalf("record = %+v, want the over-long project dropped", h.measurements.records)
	}
}

// A Stop of a repository that is not opted in runs no gates and records
// nothing (SR-2's sibling: measurements follow the runs, not the events).
func TestStopHookRecordsNothingWhenNotOptedIn(t *testing.T) {
	h := &harness{
		session:      &fakeSession{project: []*sessionRepository{{root: "/repo", stop: &fakeStop{}}}},
		measurements: &memoryMeasurements{},
	}
	if code, _ := runHook(t, h, map[string]any{"hook_event_name": "Stop", "cwd": "/w", "session_id": "s"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(h.measurements.records) != 0 {
		t.Fatalf("records = %+v, want none", h.measurements.records)
	}
}

func TestSessionStartHook(t *testing.T) {
	h := &harness{config: fakeConfig{enabled: true}}
	code, out := runHook(t, h, map[string]any{"hook_event_name": "SessionStart", "cwd": "/r"})
	specific, _ := out["hookSpecificOutput"].(map[string]any)
	if code != 0 || !strings.Contains(fmt.Sprint(specific["additionalContext"]), "run `millennium-code-qc gate --tier full`") {
		t.Fatalf("exit %d, output %v", code, out)
	}
	if got := sessionContext("'/p/scripts/millennium-code-qc'"); !strings.Contains(got, "run `'/p/scripts/millennium-code-qc' gate --tier full`") {
		t.Fatalf("the context must name the launcher: %s", got)
	}
	quiet := &harness{config: fakeConfig{enabled: false}}
	if code, out := runHook(t, quiet, map[string]any{"hook_event_name": "SessionStart", "cwd": "/r"}); code != 0 || out != nil {
		t.Fatalf("not opted in: exit %d, output %v", code, out)
	}
}

func TestHookFailures(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		h        *harness
		wantCode int
	}{
		{"garbage", "not json", &harness{}, 2},
		{"no event", `{"cwd":"/r"}`, &harness{}, 2},
		{"outside any repository", `{"cwd":"/tmp","hook_event_name":"Stop"}`, &harness{depsErr: fmt.Errorf("wrapped: %w", ErrNoRepository)}, 0},
		{"broken dependencies", `{"cwd":"/r","hook_event_name":"PreToolUse"}`, &harness{depsErr: errors.New("packs broken")}, 2},
		{"stop without a counter", `{"cwd":"/r","hook_event_name":"Stop"}`, &harness{noAttempts: true}, 2},
		{"unknown event", `{"cwd":"/r","hook_event_name":"Notification"}`, &harness{}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.h.stdin.WriteString(tt.input)
			if code := tt.h.run(t, "hook"); code != tt.wantCode {
				t.Fatalf("exit %d, want %d; stderr %q", code, tt.wantCode, tt.h.stderr.String())
			}
		})
	}
	big := &harness{}
	big.stdin.WriteString(`{"cwd":"/r","hook_event_name":"Stop","pad":"` + strings.Repeat("x", maxHookInput) + `"}`)
	if code := big.run(t, "hook"); code != 2 {
		t.Fatalf("an oversized event must block, exit %d", code)
	}
}

func TestScopeCommand(t *testing.T) {
	h := &harness{scope: &fakeScope{report: passing}}
	if code := h.run(t, "scope", "--base", "main", "--allow", "svc/domain/**", "--allow", "svc/app/**"); code != 0 {
		t.Fatalf("exit %d; stderr %q", code, h.stderr.String())
	}
	if h.scope.got.Base != "main" || !slices.Equal(h.scope.got.Allow, []string{"svc/domain/**", "svc/app/**"}) {
		t.Fatalf("scope input = %+v", h.scope.got)
	}
	failing := &harness{scope: &fakeScope{err: errors.New("needs --allow")}}
	if code := failing.run(t, "scope"); code != 2 || !strings.Contains(failing.stderr.String(), "needs --allow") {
		t.Fatalf("exit %d stderr %q", code, failing.stderr.String())
	}
	if (&patternFlags{"a", "b"}).String() != "a,b" {
		t.Fatal("patternFlags.String")
	}
}

func TestPreToolUseDeniesWritesToLocalConfigs(t *testing.T) {
	skipUnixPaths(t)
	h := &harness{localDir: "/home/u/.config/millennium/projects"}
	code, out := runHook(t, h, map[string]any{
		"hook_event_name": "PreToolUse", "cwd": "/r", "tool_name": "Write",
		"tool_input": map[string]any{"file_path": "/home/u/.config/millennium/projects/ab/config.json"},
	})
	specific, _ := out["hookSpecificOutput"].(map[string]any)
	if code != 0 || specific["permissionDecision"] != "deny" || !strings.Contains(fmt.Sprint(specific["permissionDecisionReason"]), "local configs are protected") {
		t.Fatalf("exit %d, output %v", code, out)
	}
	read := &harness{localDir: "/home/u/.config/millennium/projects"}
	if code, out := runHook(t, read, map[string]any{"hook_event_name": "PreToolUse", "cwd": "/r", "tool_name": "Read",
		"tool_input": map[string]any{"file_path": "/home/u/.config/millennium/projects/ab/config.json"}}); code != 0 || out != nil {
		t.Fatalf("reading a local config is fine: exit %d, output %v", code, out)
	}
}

func briefedConfig(t *testing.T, guides ...string) domain.Config {
	t.Helper()
	cfg, err := domain.NewConfig(domain.ConfigInput{Version: ptr(1), Components: []domain.ComponentInput{
		{Paths: []string{"api"}, Languages: []string{"go"}, Conventions: []string{"flat"}},
		{Paths: []string{"tools"}, Languages: []string{"go"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Packs = domain.Catalog{}
	for i, guide := range guides {
		pack := samplePack(t)
		pack.Name, pack.Guide = domain.Convention([]string{"flat", "wide", "tall"}[i]), guide
		cfg.Packs[pack.Name] = pack
	}
	return cfg
}

func TestBriefingCarriesTheGuides(t *testing.T) {
	h := &harness{config: fakeConfig{enabled: true, cfg: briefedConfig(t, "Keep it flat.")}}
	code, out := runHook(t, h, map[string]any{"hook_event_name": "SubagentStart", "cwd": "/r", "agent_type": "millennium:qa-tester"})
	specific, _ := out["hookSpecificOutput"].(map[string]any)
	context := fmt.Sprint(specific["additionalContext"])
	if code != 0 || specific["hookEventName"] != "SubagentStart" {
		t.Fatalf("exit %d, output %v", code, out)
	}
	for _, want := range []string{"Conventions, by component: api: flat;", "<convention-guide name=\"flat\">\nKeep it flat.\n</convention-guide>"} {
		if !strings.Contains(context, want) {
			t.Errorf("context lacks %q:\n%s", want, context)
		}
	}
	if strings.Contains(context, "tools:") {
		t.Error("components without conventions are not listed")
	}
}

func TestBriefingNamesTheGuidesThatDoNotFit(t *testing.T) {
	long := strings.Repeat("x", domain.MaxGuideRunes)
	got := briefing("", briefedConfig(t, long, "Short.", long))
	if n := utf8.RuneCountInString(got); n > maxBriefingRunes {
		t.Fatalf("the briefing has %d characters, more than %d", n, maxBriefingRunes)
	}
	if !strings.Contains(got, "<convention-guide name=\"flat\">") || !strings.Contains(got, "<convention-guide name=\"wide\">") ||
		!strings.Contains(got, "The guides of tall did not fit here: read each with `millennium-code-qc convention show <name>`") {
		t.Fatalf("briefing:\n%.600s", got)
	}
	if plain := briefing("", domain.Config{}); strings.Contains(plain, "Conventions") {
		t.Fatalf("no conventions, no guides: %s", plain)
	}
}

// A passing Stop hook says nothing, so with python.typeCheck "mypy" the
// context of a new session or subagent says that the hooks do not run mypy
// and that the full gate, named with the engine's command, does, with
// guides or without; without mypy it says nothing of it (AC-11, CR-2).
func TestBriefingSaysTheHooksDoNotRunMypy(t *testing.T) {
	mypy := "mypy"
	for _, guides := range [][]string{nil, {"Keep it flat."}} {
		cfg, err := domain.NewConfig(domain.ConfigInput{Version: ptr(1), PythonTypeCheck: &mypy, Components: []domain.ComponentInput{
			{Paths: []string{"api"}, Languages: []string{"python"}, Conventions: []string{"flat"}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		cfg.Packs = domain.Catalog{}
		for _, guide := range guides {
			pack := samplePack(t)
			pack.Name, pack.Guide = "flat", guide
			cfg.Packs[pack.Name] = pack
		}
		h := &harness{config: fakeConfig{enabled: true, cfg: cfg}}
		_, out := runHook(t, h, map[string]any{"hook_event_name": "SessionStart", "cwd": "/r"})
		specific, _ := out["hookSpecificOutput"].(map[string]any)
		context := fmt.Sprint(specific["additionalContext"])
		for _, want := range []string{"The hooks run the fast tier, which does not run mypy", "`millennium-code-qc gate --tier full` runs it"} {
			if !strings.Contains(context, want) {
				t.Errorf("with %d guides, the context lacks %q:\n%s", len(guides), want, context)
			}
		}
	}
	if got := briefing("'/p/millennium-code-qc'", domain.Config{PythonTypeCheck: domain.PythonTypeCheckMypy}); !strings.Contains(got, "`'/p/millennium-code-qc' gate --tier full` runs it") {
		t.Errorf("the mypy note does not name the engine's command:\n%s", got)
	}
	if got := briefing("", briefedConfig(t, "Keep it flat.")); strings.Contains(got, "mypy") {
		t.Errorf("without mypy, the context names it:\n%s", got)
	}
}

// vanishedTree is a DepsFactory over a made-up directory tree: a directory
// missing reports does not exist, one in failing fails as given, and any
// other opens. It records the directories asked for and the releases.
type vanishedTree struct {
	missing func(dir string) bool
	failing map[string]error
	guard   *fakeGuard
	visited []string
	closed  int
}

func (v *vanishedTree) deps(_ context.Context, dir string) (Deps, error) {
	v.visited = append(v.visited, dir)
	release := func() { v.closed++ }
	if v.missing(dir) {
		return Deps{Close: release}, fmt.Errorf("%s: %w", dir, ErrNoDirectory)
	}
	if err := v.failing[dir]; err != nil {
		return Deps{Close: release}, err
	}
	return Deps{Guard: v.guard, Stop: &fakeStop{}, Config: fakeConfig{}, RepoPath: repoPath, ResolvePath: resolveAsNamed, ResolveLocation: locateAsNamed, OtherWorktrees: noWorktrees, Close: release}, nil
}

func noWorktrees(context.Context) ([]string, error) { return nil, nil }

func missingDirs(dirs ...string) func(string) bool {
	return func(dir string) bool { return slices.Contains(dirs, dir) }
}

func missingEverywhere(string) bool { return true }

// vanishedCase is one PreToolUse event in a cwd that may no longer exist.
type vanishedCase struct {
	name     string
	cwd      string
	missing  func(string) bool
	failing  map[string]error
	tool     string
	input    map[string]any
	deny     bool
	wantCode int
	visited  []string
	wantOut  string
}

// A hook event whose cwd was removed, such as a deleted worktree, is
// evaluated in the nearest parent that exists. The walk moves up only past
// a directory that does not exist, stops at the first one that does, and
// needs an absolute, clean cwd; anything else blocks.
func TestHookInAVanishedCwd(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	worktrees := filepath.Join(repo, ".claude", "worktrees")
	worktree := filepath.Join(worktrees, "agent")
	deep := filepath.Join(worktree, "src", "pkg")
	unclean := worktree + string(filepath.Separator) + ".." + string(filepath.Separator) + "other"
	relative := filepath.Join("repo", "gone")
	protected := filepath.Join(repo, ".millennium", "config.json")
	tests := []vanishedCase{
		{name: "an allowed command runs in the nearest existing parent", cwd: deep,
			missing: missingDirs(deep, filepath.Dir(deep), worktree),
			tool:    "Bash", input: map[string]any{"command": "cd " + repo},
			visited: []string{deep, filepath.Dir(deep), worktree, worktrees}},
		{name: "the guard still denies there", cwd: worktree, missing: missingDirs(worktree),
			tool: "Edit", input: map[string]any{"file_path": protected}, deny: true,
			visited: []string{worktree, worktrees}, wantOut: `"permissionDecision":"deny"`},
		{name: "a parent outside any repository passes", cwd: worktree, missing: missingDirs(worktree),
			failing: map[string]error{worktrees: fmt.Errorf("wrapped: %w", ErrNoRepository)},
			tool:    "Bash", visited: []string{worktree, worktrees}},
		{name: "the first existing parent decides", cwd: worktree, missing: missingDirs(worktree),
			failing: map[string]error{worktrees: errors.New("detected dubious ownership")},
			tool:    "Bash", wantCode: 2, visited: []string{worktree, worktrees}, wantOut: "dubious ownership"},
		{name: "any other failure does not walk", cwd: worktree, missing: missingDirs(),
			failing: map[string]error{worktree: errors.New("cannot change to it: Permission denied")},
			tool:    "Bash", wantCode: 2, visited: []string{worktree}, wantOut: "Permission denied"},
		{name: "a relative cwd does not walk", cwd: relative, missing: missingEverywhere,
			tool: "Bash", wantCode: 2, visited: []string{relative}, wantOut: "millennium-code-qc: the hook's cwd " + relative + " does not exist, and the engine looks for an existing parent only of an absolute path in clean form"},
		{name: "an unclean cwd does not walk", cwd: unclean, missing: missingEverywhere,
			tool: "Bash", wantCode: 2, visited: []string{unclean}, wantOut: "so the hook blocks: change to a directory that exists, such as the repository root\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertVanishedCwd(t, tt)
		})
	}
}

func assertVanishedCwd(t *testing.T, tt vanishedCase) {
	t.Helper()
	tree := &vanishedTree{missing: tt.missing, failing: tt.failing, guard: &fakeGuard{decision: domain.GuardDecision{Deny: tt.deny, Reason: "protected"}}}
	var stdout, stderr bytes.Buffer
	stdin := strings.NewReader(hookEvent(map[string]any{"hook_event_name": "PreToolUse", "cwd": tt.cwd, "tool_name": tt.tool, "tool_input": tt.input}))
	code := New("1.2.3", stdin, &stdout, &stderr, tree.deps).Run(t.Context(), []string{"hook"})
	if code != tt.wantCode || !slices.Equal(tree.visited, tt.visited) {
		t.Fatalf("exit %d (want %d), visited %q\nwant %q\nstderr %q", code, tt.wantCode, tree.visited, tt.visited, stderr.String())
	}
	out := stdout.String() + stderr.String()
	if tt.wantOut == "" && out != "" || !strings.Contains(out, tt.wantOut) {
		t.Fatalf("output %q, want %q", out, tt.wantOut)
	}
	if tree.closed != len(tree.visited) {
		t.Fatalf("released %d of %d dependency sets", tree.closed, len(tree.visited))
	}
	opened := tt.failing[tt.visited[len(tt.visited)-1]] == nil && !tt.missing(tt.visited[len(tt.visited)-1])
	if opened && tree.guard.got.Tool != tt.tool {
		t.Fatalf("the guard got %+v, want the %s call", tree.guard.got, tt.tool)
	}
}

// A cwd whose parents are all gone, up to the root, stops after a bounded
// number of steps and blocks.
func TestHookWalksABoundedNumberOfParents(t *testing.T) {
	cwd := t.TempDir()
	for range maxVanishedLevels + 5 {
		cwd = filepath.Join(cwd, "d")
	}
	tree := &vanishedTree{missing: missingEverywhere}
	var stdout, stderr bytes.Buffer
	stdin := strings.NewReader(hookEvent(map[string]any{"hook_event_name": "PreToolUse", "cwd": cwd, "tool_name": "Bash"}))
	code := New("1.2.3", stdin, &stdout, &stderr, tree.deps).Run(t.Context(), []string{"hook"})
	if code != 2 || len(tree.visited) != maxVanishedLevels+1 || !strings.Contains(stderr.String(), "nearest parents") {
		t.Fatalf("exit %d after %d directories, stderr %q", code, len(tree.visited), stderr.String())
	}
	if tree.closed != len(tree.visited) {
		t.Fatalf("released %d of %d dependency sets", tree.closed, len(tree.visited))
	}
}

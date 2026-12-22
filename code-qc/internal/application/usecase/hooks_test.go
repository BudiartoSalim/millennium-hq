package usecase

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// movedRepo is what Supported reports of a repository git takes from
// elsewhere.
var movedRepo = fmt.Errorf("git takes it from core.worktree: %w", port.ErrMovedRepository)

func TestGuardToolCall(t *testing.T) {
	cfg, err := domain.NewConfig(domain.ConfigInput{Version: ptr(1), Languages: []string{"go"}})
	if err != nil {
		t.Fatal(err)
	}
	edit := domain.ToolCall{Tool: "Edit", Paths: []string{".millennium/config.json"}}
	read := domain.ToolCall{Tool: "Read", Paths: []string{".millennium/config.json"}}
	tests := []struct {
		name   string
		source fakeSource
		repo   port.Repository
		call   domain.ToolCall
		deny   bool
	}{
		{"opted in: protected", fakeSource{cfg: cfg}, &fakeRepo{}, edit, true},
		{"not opted in: allowed", fakeSource{err: port.ErrConfigNotFound}, &fakeRepo{}, edit, false},
		{"broken config: writes blocked", fakeSource{err: errors.New("bad json")}, &fakeRepo{}, domain.ToolCall{Tool: "Write", Paths: []string{"main.go"}}, true},
		{"broken config: reads allowed", fakeSource{err: errors.New("bad json")}, &fakeRepo{}, read, false},
		// SR-23c: an opted-in repository git takes from elsewhere blocks
		// writes, saying where git takes it from; one not opted in does not.
		{"moved and opted in: writes blocked", fakeSource{cfg: cfg}, unsupportedRepo{&fakeRepo{tracked: true}, movedRepo}, domain.ToolCall{Tool: "Write", Paths: []string{"main.go"}}, true},
		{"moved and opted in: reads allowed", fakeSource{cfg: cfg}, unsupportedRepo{&fakeRepo{tracked: true}, movedRepo}, read, false},
		{"moved, not opted in: allowed", fakeSource{cfg: cfg}, unsupportedRepo{&fakeRepo{}, movedRepo}, edit, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NewGuardToolCall(NewLoadConfig(tt.source, tt.repo)).Execute(t.Context(), tt.call)
			if got.Deny != tt.deny {
				t.Fatalf("decision %+v, want deny %v", got, tt.deny)
			}
			if _, moved := tt.repo.(unsupportedRepo); moved && got.Deny && !strings.Contains(got.Reason, "until where git takes this repository from is fixed (only the user can fix this; an agent must not try, and should report it): this repository is opted in, but cannot be checked here: git takes it from core.worktree") {
				t.Fatalf("reason %q, want it to say where git takes the repository from", got.Reason)
			}
		})
	}
}

// memoryAttempts is an attempt store in memory, which fails as told. Its
// lock lets a Stop's timer and its decision run at once, as they do.
type memoryAttempts struct {
	mu         sync.Mutex
	counts     map[string]int
	err        error
	resetErr   error
	increments int
}

func (m *memoryAttempts) Increment(key string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.increments++
	if m.err != nil {
		return 0, m.err
	}
	m.counts[key]++
	return m.counts[key], nil
}

func (m *memoryAttempts) Reset(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.counts, key)
	return m.resetErr
}

// stop runs one Stop as the hook does: begun, then decided from the fast
// tier.
func stop(t *testing.T, check *StopCheck, attempts *StopAttempts, key string) StopVerdict {
	t.Helper()
	count := attempts.Begin(key)
	report, problem := check.Execute(t.Context())
	return count.Decide([]StopRun{{Report: report, Problem: problem}})
}

func TestStopCheckBlocksThenEscalates(t *testing.T) {
	repo := &fakeRepo{}
	failing := &fakeGate{name: "g", findings: []domain.Finding{{Gate: "g", Rule: "r", Message: "broken"}}}
	store := &memoryAttempts{counts: map[string]int{}}
	check, attempts := NewStopCheck(NewRunGates(NewLoadConfig(enabledSource(), repo), repo, []port.Gate{failing})), NewStopAttempts(store)
	var verdicts []string
	for range MaxStopAttempts + 1 {
		v := stop(t, check, attempts, "session/agent")
		verdicts = append(verdicts, map[bool]string{true: "block", false: "escalate"}[v.Block])
		if v.Escalate == v.Block || v.Uncounted != nil {
			t.Fatalf("a verdict either blocks or escalates, counted: %+v", v)
		}
	}
	if want := []string{"block", "block", "block", "escalate"}; !slices.Equal(verdicts, want) {
		t.Fatalf("verdicts = %q, want %q", verdicts, want)
	}
	if failing.got.Tier != domain.TierFast {
		t.Fatalf("the stop check must run the fast tier, ran %q", failing.got.Tier)
	}
	failing.findings = nil
	if v := stop(t, check, attempts, "session/agent"); v.Block || v.Escalate || store.counts["session/agent"] != 0 {
		t.Fatalf("a clean stop passes and resets the count: %+v, %v", v, store.counts)
	}
}

// SR-22f, U-29: a Stop counted by its timer counts even when it never
// answers (the hook's budget, a harness kill, a crash: no Decide), so the
// next one that answers escalates once MaxStopAttempts did not pass; a
// Stop already counted is not counted again when it blocks.
func TestStopAttemptsCountStopsThatNeverAnswer(t *testing.T) {
	store := &memoryAttempts{counts: map[string]int{}}
	attempts := NewStopAttempts(store)
	for range MaxStopAttempts {
		attempts.Begin("s/a").Count()
	}
	count := attempts.Begin("s/a")
	count.Count()
	count.Count()
	v := count.Decide([]StopRun{{Problem: errors.New("git timed out")}})
	if v.Block || !v.Escalate || v.Attempt != MaxStopAttempts+1 || len(v.Runs) != 1 || v.Runs[0].Problem.Error() != "git timed out" {
		t.Fatalf("after %d Stops that never answered: %+v; want it escalated", MaxStopAttempts, v)
	}
	if store.increments != MaxStopAttempts+1 {
		t.Fatalf("%d counts written, want each Stop counted once", store.increments)
	}
	attempts.Begin("s/other").Count()
	if store.counts["s/other"] != 1 {
		t.Fatalf("another agent's count is its own: %v", store.counts)
	}
}

// SR-22f6: a Stop that cannot be counted, or whose earlier count cannot be
// removed, is blocked uncounted with why when a repository it checked is
// opted in, or could not be checked; with none, it passes.
func TestStopCheckProblems(t *testing.T) {
	repo := &fakeRepo{tracked: true}
	broken := NewRunGates(NewLoadConfig(fakeSource{err: port.ErrConfigNotFound}, repo), repo, []port.Gate{&fakeGate{name: "g"}})
	v := stop(t, NewStopCheck(broken), NewStopAttempts(&memoryAttempts{counts: map[string]int{}}), "k")
	if !v.Block || len(v.Runs) != 1 || !strings.Contains(fmt.Sprint(v.Runs[0].Problem), "tracked at HEAD") {
		t.Fatalf("a gate run that cannot decide blocks with the problem: %+v", v)
	}
	opted := []StopRun{{Report: domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "g"}}}}}
	tests := []struct {
		name  string
		store *memoryAttempts
		runs  []StopRun
		want  string
	}{
		{"a failing Stop not counted", &memoryAttempts{err: errors.New("disk full")}, []StopRun{{Problem: errors.New("broken")}}, "disk full"},
		{"a passing Stop not reset", &memoryAttempts{counts: map[string]int{}, resetErr: errors.New("read-only")}, opted, "read-only"},
		{"a passing Stop counted by its timer", &memoryAttempts{err: errors.New("disk full")}, opted, "disk full"},
		{"not opted in", &memoryAttempts{err: errors.New("disk full"), resetErr: errors.New("read-only")}, []StopRun{{Report: domain.Report{}}}, ""},
	}
	for _, tt := range tests {
		count := NewStopAttempts(tt.store).Begin("k")
		count.Count()
		v := count.Decide(tt.runs)
		if tt.want == "" && (v.Block || v.Uncounted != nil) || tt.want != "" && (!v.Block || v.Escalate || !strings.Contains(fmt.Sprint(v.Uncounted), tt.want)) {
			t.Errorf("%s: %+v; want blocked uncounted for %q", tt.name, v, tt.want)
		}
	}
}

// SR-24: a Stop that checks two repositories, the project's and an opted-in
// one nested in it, passes only when both pass; either one failing, or
// unable to run, sends the agent back, counted once.
func TestStopAttemptsDecideEveryRun(t *testing.T) {
	passing := domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "g"}}}
	failing := domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "g", Findings: []domain.Finding{{Gate: "g", Rule: "r"}}}}}
	tests := []struct {
		name string
		runs []StopRun
		pass bool
	}{
		{"no repository checked", nil, true},
		{"both pass", []StopRun{{Repository: "p", Report: passing}, {Repository: "n", Report: passing}}, true},
		{"the nested one not opted in", []StopRun{{Repository: "p", Report: passing}, {Repository: "n"}}, true},
		{"the project fails", []StopRun{{Repository: "p", Report: failing}, {Repository: "n", Report: passing}}, false},
		{"the nested one fails", []StopRun{{Repository: "p", Report: passing}, {Repository: "n", Report: failing}}, false},
		{"the nested one cannot run", []StopRun{{Repository: "p", Report: passing}, {Repository: "n", Problem: errors.New("broken")}}, false},
	}
	for _, tt := range tests {
		store := &memoryAttempts{counts: map[string]int{}}
		v := NewStopAttempts(store).Begin("k").Decide(tt.runs)
		if v.Block == tt.pass || len(v.Runs) != len(tt.runs) || (store.counts["k"] == 0) != tt.pass {
			t.Errorf("%s: %+v, count %d; want passed %v", tt.name, v, store.counts["k"], tt.pass)
		}
		if tt.pass && store.increments != 0 {
			t.Errorf("%s: a pass wrote %d counts, want none", tt.name, store.increments)
		}
	}
}

func TestCheckScope(t *testing.T) {
	repo := &fakeRepo{changes: []domain.ChangedFile{
		{Path: "svc/internal/domain/user.go", Kind: domain.ChangeModified},
		{Path: "svc/internal/infrastructure/db.go", Kind: domain.ChangeModified},
		{Path: "tests/acceptance/login_test.go", Kind: domain.ChangeAdded},
		{Path: ".millennium/config.json", Kind: domain.ChangeModified},
	}}
	uc := NewCheckScope(NewLoadConfig(enabledSourceWithDefaults(t), repo), repo)
	report, err := uc.Execute(t.Context(), ScopeInput{Base: "main", Allow: []string{"svc/internal/domain/**"}})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	var got []string
	for _, f := range report.Findings() {
		got = append(got, f.Rule+" "+f.File)
	}
	want := []string{"out-of-scope svc/internal/infrastructure/db.go", "acceptance-test-changed tests/acceptance/login_test.go", "protected-path .millennium/config.json"}
	if !slices.Equal(got, want) || repo.gotBase != "main" {
		t.Fatalf("findings %q, want %q (base %q)", got, want, repo.gotBase)
	}
}

func TestCheckScopeFailures(t *testing.T) {
	repo := &fakeRepo{}
	uc := NewCheckScope(NewLoadConfig(enabledSourceWithDefaults(t), repo), repo)
	if _, err := uc.Execute(t.Context(), ScopeInput{}); err == nil || !strings.Contains(err.Error(), "--allow") {
		t.Fatalf("no allowed paths: %v", err)
	}
	if _, err := uc.Execute(t.Context(), ScopeInput{Allow: []string{"../x"}}); err == nil {
		t.Fatal("a bad pattern must be an error")
	}
	missing := NewCheckScope(NewLoadConfig(fakeSource{err: port.ErrConfigNotFound}, repo), repo)
	if _, err := missing.Execute(t.Context(), ScopeInput{Allow: []string{"x"}}); !errors.Is(err, ErrConfigRequired) {
		t.Fatalf("err = %v", err)
	}
	loadErr := errors.New("bad")
	broken := NewCheckScope(NewLoadConfig(fakeSource{err: loadErr}, repo), repo)
	if _, err := broken.Execute(t.Context(), ScopeInput{Allow: []string{"x"}}); !errors.Is(err, loadErr) {
		t.Fatalf("err = %v", err)
	}
	gitErr := errors.New("git failed")
	failingRepo := &fakeRepo{changesErr: gitErr}
	if _, err := NewCheckScope(NewLoadConfig(enabledSourceWithDefaults(t), failingRepo), failingRepo).Execute(t.Context(), ScopeInput{Allow: []string{"x"}}); !errors.Is(err, gitErr) {
		t.Fatalf("err = %v", err)
	}
}

func enabledSourceWithDefaults(t *testing.T) fakeSource {
	t.Helper()
	cfg, err := domain.NewConfig(domain.ConfigInput{Version: ptr(1), Languages: []string{"go"}})
	if err != nil {
		t.Fatal(err)
	}
	return fakeSource{cfg: cfg}
}

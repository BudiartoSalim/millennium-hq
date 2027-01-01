package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

// statsRecords are records of every kind, for the stats tests.
func statsRecords() []domain.Measurement {
	return []domain.Measurement{
		{Kind: domain.KindGateRun, Project: "/repo", DurationMs: 100, Gates: []domain.GateTiming{{Gate: "structure", DurationMs: 100}}},
		{Kind: domain.KindToolCall, Project: "/repo", DurationMs: 7, Tool: "Bash"},
		{Kind: domain.KindToolCall, Project: "/other", DurationMs: 5, Tool: "Edit"},
		{Kind: domain.KindLlmUsage, Project: "/repo", Model: "m", Tokens: &domain.Tokens{Total: 12, Input: 7, Output: 5}},
	}
}

// AC-5: the text report goes to stderr, exit 0: the counts and durations
// by kind, the per-gate table and the token totals.
func TestStatsCommandText(t *testing.T) {
	h := &harness{measurements: &memoryMeasurements{records: statsRecords()}}
	if code := h.run(t, "stats"); code != 0 {
		t.Fatalf("exit %d; stderr %q", code, h.stderr.String())
	}
	if h.stdout.Len() != 0 {
		t.Fatalf("the text report wrote to stdout: %q", h.stdout.String())
	}
	text := h.stderr.String()
	for _, want := range []string{"4 records", "last 30 days", "every project", "gate_run: 1, 100 ms", "tool_call: 2, 12 ms", "llm_usage: 1", `"structure": 1 runs, 100 ms total, 100 ms avg`, "tokens: 12 total (7 in, 5 out"} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q:\n%s", want, text)
		}
	}
}

// AC-5: the JSON report goes to stdout, and its numbers are the exact
// sums of the recorded lines.
func TestStatsCommandJSON(t *testing.T) {
	h := &harness{measurements: &memoryMeasurements{records: statsRecords()}}
	if code := h.run(t, "stats", "--format", "json"); code != 0 {
		t.Fatalf("exit %d; stderr %q", code, h.stderr.String())
	}
	var out statsJSON
	if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, h.stdout.String())
	}
	if out.Records != 4 || out.Days != 30 || out.Counts[domain.KindGateRun] != 1 || out.Durations[domain.KindGateRun] != 100 {
		t.Fatalf("out = %+v", out)
	}
	if out.Counts[domain.KindToolCall] != 2 || out.Durations[domain.KindToolCall] != 12 {
		t.Errorf("tool calls: %d over %d ms, want 2 over 12", out.Counts[domain.KindToolCall], out.Durations[domain.KindToolCall])
	}
	if len(out.Gates) != 1 || out.Gates[0].Gate != "structure" || out.Gates[0].TotalMs != 100 || out.Gates[0].AvgMs != 100 {
		t.Errorf("gates = %+v", out.Gates)
	}
	if out.Tokens.Total != 12 || out.Tokens.Input != 7 || out.Tokens.Output != 5 {
		t.Errorf("tokens = %+v", out.Tokens)
	}
}

// statsProjectPath resolves name the way the stats command resolves its
// --project argument — filepath.Abs and Clean against the working
// directory — so a test's records, argument and expected report line
// agree on every platform.
func statsProjectPath(t *testing.T, name string) string {
	t.Helper()
	abs, err := filepath.Abs(name)
	if err != nil {
		t.Fatalf("resolve %q: %v", name, err)
	}
	return filepath.Clean(abs)
}

// The project filter and the days reach the store: only the records of
// the project and of folders under it, over the days asked. The records,
// the argument and the expected scope line come from one base resolved
// the way the command resolves --project, so they agree on every platform.
func TestStatsCommandProjectAndDays(t *testing.T) {
	repo, other := statsProjectPath(t, "repo-under-test"), statsProjectPath(t, "other-under-test")
	records := []domain.Measurement{
		{Kind: domain.KindGateRun, Project: repo, DurationMs: 100, Gates: []domain.GateTiming{{Gate: "structure", DurationMs: 100}}},
		{Kind: domain.KindToolCall, Project: repo, DurationMs: 7, Tool: "Bash"},
		{Kind: domain.KindToolCall, Project: other, DurationMs: 5, Tool: "Edit"},
		{Kind: domain.KindLlmUsage, Project: repo, Model: "m", Tokens: &domain.Tokens{Total: 12, Input: 7, Output: 5}},
	}
	store := &memoryMeasurements{records: records}
	h := &harness{measurements: store}
	if code := h.run(t, "stats", "--project", repo, "--days", "7"); code != 0 {
		t.Fatalf("exit %d; stderr %q", code, h.stderr.String())
	}
	if store.days != 7 {
		t.Errorf("the store was asked for %d days, want 7", store.days)
	}
	if !strings.Contains(h.stderr.String(), "project "+repo) || !strings.Contains(h.stderr.String(), "3 records") {
		t.Errorf("the report lacks the filter or the count:\n%s", h.stderr.String())
	}
}

// Usage errors exit 2 like every other command: a days out of range, an
// unknown format, a stray argument, an empty project.
func TestStatsCommandUsage(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"zero days", []string{"--days", "0"}},
		{"days past the year", []string{"--days", "367"}},
		{"days that are not a number", []string{"--days", "abc"}},
		{"unknown format", []string{"--format", "xml"}},
		{"stray argument", []string{"extra"}},
		{"empty project", []string{"--project", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &harness{measurements: &memoryMeasurements{records: statsRecords()}}
			if code := h.run(t, append([]string{"stats"}, tt.args...)...); code != 2 {
				t.Fatalf("exit %d, want 2; stderr %q", code, h.stderr.String())
			}
		})
	}
}

// Without a store, stats reports an empty store and exits 0: measurements are
// advisory, and their absence changes no answer.
func TestStatsCommandNoStore(t *testing.T) {
	h := &harness{}
	if code := h.run(t, "stats"); code != 0 {
		t.Fatalf("exit %d; stderr %q", code, h.stderr.String())
	}
	if !strings.Contains(h.stderr.String(), "0 records") {
		t.Errorf("the report lacks the count:\n%s", h.stderr.String())
	}
}

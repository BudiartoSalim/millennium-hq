package usecase

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"millennium-code-qc/internal/domain"
)

// memoryMeasurements is a measurements store in memory: Records visits what it
// was seeded with and notes the days it was asked for; Append fails as
// told.
type memoryMeasurements struct {
	records []domain.Measurement
	days    int
	err     error
}

func (m *memoryMeasurements) Append(domain.Measurement) error { return m.err }

func (m *memoryMeasurements) Records(days int, visit func(domain.Measurement)) {
	m.days = days
	for _, rec := range m.records {
		visit(rec)
	}
}

// statsStore is a seeded store: two gate runs sharing a gate, a tool call,
// an agent run with tokens and a message's usage.
func statsStore() *memoryMeasurements {
	return &memoryMeasurements{records: []domain.Measurement{
		{Kind: domain.KindGateRun, DurationMs: 100, Gates: []domain.GateTiming{{Gate: "structure", DurationMs: 60}, {Gate: "tests", DurationMs: 40}}},
		{Kind: domain.KindGateRun, DurationMs: 50, Gates: []domain.GateTiming{{Gate: "structure", DurationMs: 50}, {Gate: "hygiene", DurationMs: 40}}},
		{Kind: domain.KindToolCall, DurationMs: 7},
		{Kind: domain.KindAgentRun, DurationMs: 90, Tokens: &domain.Tokens{Total: 300, Input: 200, Output: 100}},
		{Kind: domain.KindLlmUsage, Tokens: &domain.Tokens{Total: 12, Input: 7, Output: 5}},
	}}
}

// The aggregate counts and durations by kind, every kind present.
func TestStatsAggregatesCountsAndDurations(t *testing.T) {
	store := statsStore()
	result := NewStats(store).Execute(StatsInput{Days: 30})
	if store.days != 30 {
		t.Errorf("the store was asked for %d days, want 30", store.days)
	}
	if result.Records != 5 || result.Days != 30 {
		t.Fatalf("result = %+v, want 5 records over 30 days", result)
	}
	if result.Counts[domain.KindGateRun] != 2 || result.Durations[domain.KindGateRun] != 150 {
		t.Errorf("gate runs: %d over %d ms, want 2 over 150 ms", result.Counts[domain.KindGateRun], result.Durations[domain.KindGateRun])
	}
	if result.Counts[domain.KindToolCall] != 1 || result.Durations[domain.KindToolCall] != 7 {
		t.Errorf("tool calls: %d over %d ms, want 1 over 7 ms", result.Counts[domain.KindToolCall], result.Durations[domain.KindToolCall])
	}
	for _, kind := range domain.MeasurementKinds() {
		if _, ok := result.Counts[kind]; !ok {
			t.Errorf("counts hold no %q", kind)
		}
	}
}

// The per-gate time table is most time first, and a tie sorts by name.
func TestStatsGateTableIsMostTimeFirst(t *testing.T) {
	result := NewStats(statsStore()).Execute(StatsInput{Days: 30})
	want := []GateStat{
		{Gate: "structure", Count: 2, TotalMs: 110, AvgMs: 55},
		{Gate: "hygiene", Count: 1, TotalMs: 40, AvgMs: 40},
		{Gate: "tests", Count: 1, TotalMs: 40, AvgMs: 40},
	}
	if !slices.Equal(result.Gates, want) {
		t.Fatalf("gates = %+v, want %+v", result.Gates, want)
	}
}

// The token totals sum every record's counters.
func TestStatsTokenTotals(t *testing.T) {
	result := NewStats(statsStore()).Execute(StatsInput{Days: 30})
	if result.Tokens.Total != 312 || result.Tokens.Input != 207 || result.Tokens.Output != 105 {
		t.Errorf("tokens = %+v, want 312 total, 207 in, 105 out", result.Tokens)
	}
}

// The project filter keeps the records of the project and of folders
// under it, and nothing else: a record without a project matches no
// filter, and a longer name with the same prefix is not under it. The
// paths are joined from the root, so filter and records share the
// platform's separator, which matchesProject compares with.
func TestStatsProjectFilter(t *testing.T) {
	root := string(filepath.Separator)
	a := filepath.Join(root, "a")
	store := &memoryMeasurements{records: []domain.Measurement{
		{Kind: domain.KindToolCall, Project: a},
		{Kind: domain.KindToolCall, Project: filepath.Join(a, "b")},
		{Kind: domain.KindToolCall, Project: filepath.Join(root, "ab")},
		{Kind: domain.KindToolCall, Project: filepath.Join(root, "b")},
		{Kind: domain.KindToolCall},
	}}
	result := NewStats(store).Execute(StatsInput{Days: 30, Project: a})
	if result.Records != 2 {
		t.Fatalf("records = %d, want 2 (%s and its folder %s)", result.Records, a, filepath.Join(a, "b"))
	}
	all := NewStats(store).Execute(StatsInput{Days: 30})
	if all.Records != 5 {
		t.Fatalf("records without a filter = %d, want 5", all.Records)
	}
}

// An empty store aggregates to zeroes, every kind present.
func TestStatsEmptyStore(t *testing.T) {
	result := NewStats(&memoryMeasurements{}).Execute(StatsInput{Days: 30})
	if result.Records != 0 || len(result.Gates) != 0 || result.Tokens != (domain.Tokens{}) {
		t.Fatalf("result = %+v, want zeroes", result)
	}
	for _, kind := range domain.MeasurementKinds() {
		if result.Counts[kind] != 0 || result.Durations[kind] != 0 {
			t.Errorf("%q: %d records over %d ms, want zeroes", kind, result.Counts[kind], result.Durations[kind])
		}
	}
}

// SR-1: the stats use case performs no network I/O: every import of its
// source is on this allowlist, which holds no network package.
func TestStatsImportsNothingNetwork(t *testing.T) {
	allowed := map[string]bool{
		"cmp": true, "path/filepath": true, "slices": true, "strings": true,
		"millennium-code-qc/internal/application/port": true,
		"millennium-code-qc/internal/domain":           true,
	}
	source, err := parser.ParseFile(token.NewFileSet(), "stats.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range source.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		if !allowed[path] {
			t.Errorf("stats.go imports %q, which is not on the allowlist", path)
		}
	}
}

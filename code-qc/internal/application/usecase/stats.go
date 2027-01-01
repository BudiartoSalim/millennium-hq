package usecase

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// StatsInput selects what the stats command aggregates.
type StatsInput struct {
	// Project is an absolute, cleaned path: only records whose project
	// is it, or lies under it, count. Empty counts every project.
	Project string
	// Days is how many days back to read; positive.
	Days int
}

// GateStat is one gate's recorded times.
type GateStat struct {
	Gate    string
	Count   int
	TotalMs int64
	// AvgMs is TotalMs over Count.
	AvgMs int64
}

// StatsResult is what `stats` aggregates: counts and durations by kind,
// the per-gate time table and the token totals. The JSON numbers are the
// exact integer sums of the recorded lines.
type StatsResult struct {
	Days    int
	Project string
	// Records is how many records the aggregate covers, after the
	// project filter.
	Records int
	// Counts and DurationsMs are per kind, every kind present even at
	// zero: how many records, and the milliseconds they add up to.
	Counts     map[domain.MeasurementKind]int
	Durations  map[domain.MeasurementKind]int64
	Gates      []GateStat
	Tokens     domain.Tokens
	gateTotals map[string]GateStat
}

// Stats aggregates the measurements store for `stats`.
type Stats struct {
	store port.MeasurementStore
}

// NewStats returns the stats use-case over store.
func NewStats(store port.MeasurementStore) *Stats {
	return &Stats{store: store}
}

// Execute reads the store and aggregates what the filter keeps, record
// by record as the store streams them, so the aggregate never holds them
// all. It cannot fail: the store's Records degrades instead of failing
// (SR-3).
func (u *Stats) Execute(in StatsInput) StatsResult {
	result := StatsResult{Days: in.Days, Project: in.Project, Counts: map[domain.MeasurementKind]int{}, Durations: map[domain.MeasurementKind]int64{}, gateTotals: map[string]GateStat{}}
	for _, kind := range domain.MeasurementKinds() {
		result.Counts[kind] = 0
		result.Durations[kind] = 0
	}
	u.store.Records(in.Days, func(rec domain.Measurement) {
		if matchesProject(rec.Project, in.Project) {
			result.add(rec)
		}
	})
	result.Gates = sortedGateStats(result.gateTotals)
	return result
}

// add counts one record, and its gates and tokens.
func (r *StatsResult) add(rec domain.Measurement) {
	r.Records++
	r.Counts[rec.Kind]++
	r.Durations[rec.Kind] += rec.DurationMs
	if rec.Tokens != nil {
		r.Tokens = r.Tokens.Add(*rec.Tokens)
	}
	for _, gate := range rec.Gates {
		total := r.gateTotals[gate.Gate]
		total.Gate = gate.Gate
		total.Count++
		total.TotalMs += gate.DurationMs
		r.gateTotals[gate.Gate] = total
	}
}

// matchesProject reports whether a record's project is the filter's: the
// same path, or one under it. A record without a project matches no
// filter, and an empty filter matches every record.
func matchesProject(project, filter string) bool {
	if filter == "" {
		return true
	}
	return project == filter || strings.HasPrefix(project, filter+string(filepath.Separator))
}

// sortedGateStats is the per-gate time table, most time first: where the
// loop is slow shows before the details.
func sortedGateStats(totals map[string]GateStat) []GateStat {
	stats := make([]GateStat, 0, len(totals))
	for _, stat := range totals {
		stat.AvgMs = stat.TotalMs / int64(stat.Count)
		stats = append(stats, stat)
	}
	slices.SortFunc(stats, func(a, b GateStat) int {
		if order := cmp.Compare(b.TotalMs, a.TotalMs); order != 0 {
			return order
		}
		return cmp.Compare(a.Gate, b.Gate)
	})
	return stats
}

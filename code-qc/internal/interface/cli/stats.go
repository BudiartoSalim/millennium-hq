package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

// defaultStatsDays is how far back `stats` aggregates when told no days.
const defaultStatsDays = 30

// maxStatsDays is the most days back `stats` aggregates: a year.
const maxStatsDays = 366

// StatsRunner aggregates the telemetry store; usecase.Stats implements it.
type StatsRunner interface {
	Execute(in usecase.StatsInput) usecase.StatsResult
}

// stats reports what the engine measured: the telemetry store's records,
// aggregated by kind, per gate and in token totals (AC-5). It reads the
// store bounded and cannot fail on a corrupt store: the report degrades,
// the command exits 0. Usage errors exit 2 like every other command.
func (a *App) stats(ctx context.Context, args []string) int {
	flags := a.flagSet("stats")
	projectArg := flags.String("project", "", "only records of this project: its path, relative to the current directory or absolute")
	days := flags.Int("days", defaultStatsDays, "how many days back to aggregate")
	formatName := flags.String("format", "text", "report format: text or json")
	render, ok := a.statsFormat(flags, args, formatName)
	if !ok {
		return exitBlocked
	}
	var project string
	if *projectArg != "" {
		abs, err := filepath.Abs(*projectArg)
		if err != nil {
			fmt.Fprintf(a.stderr, "millennium-code-qc: --project: %v\n", err)
			return exitBlocked
		}
		project = filepath.Clean(abs)
	}
	if *days < 1 || *days > maxStatsDays {
		fmt.Fprintf(a.stderr, "millennium-code-qc: --days needs a number from 1 to %d\n", maxStatsDays)
		return exitBlocked
	}
	result := usecase.StatsResult{}
	if a.statsRun != nil {
		result = a.statsRun.Execute(usecase.StatsInput{Project: project, Days: *days})
	}
	render(result)
	return exitPass
}

// statsFormat parses the flags and picks the report writer: text goes to
// stderr, where the other text reports go, JSON to stdout.
func (a *App) statsFormat(flags *flag.FlagSet, args []string, formatName *string) (func(usecase.StatsResult), bool) {
	if err := flags.Parse(args); err != nil {
		return nil, false
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(a.stderr, "millennium-code-qc: unexpected argument %q\n", flags.Arg(0))
		return nil, false
	}
	if !a.valuesGiven(flags, "project") {
		return nil, false
	}
	switch *formatName {
	case "text":
		return func(r usecase.StatsResult) { writeStatsText(a.stderr, r) }, true
	case "json":
		return func(r usecase.StatsResult) { writeStatsJSON(a.stdout, r) }, true
	}
	fmt.Fprintf(a.stderr, "millennium-code-qc: unknown format %q: use text or json\n", *formatName)
	return nil, false
}

// writeStatsText is the text report: the scope, the counts and durations
// by kind, the per-gate time table and the token totals. Gate names are
// quoted, as left-out paths are in the gate report: a name holding a
// newline or an escape sequence cannot forge a report line.
func writeStatsText(w io.Writer, result usecase.StatsResult) {
	scope := "every project"
	if result.Project != "" {
		scope = "project " + result.Project
	}
	fmt.Fprintf(w, "millennium-code-qc stats: %d records, last %d days (%s)\n", result.Records, result.Days, scope)
	for _, kind := range domain.TelemetryKinds() {
		if count := result.Counts[kind]; count > 0 {
			fmt.Fprintf(w, "  %s: %d", kind, count)
			if ms := result.Durations[kind]; ms > 0 {
				fmt.Fprintf(w, ", %d ms", ms)
			}
			fmt.Fprintln(w)
		}
	}
	if len(result.Gates) > 0 {
		fmt.Fprintln(w, "  gates:")
		for _, gate := range result.Gates {
			fmt.Fprintf(w, "    %q: %d runs, %d ms total, %d ms avg\n", gate.Gate, gate.Count, gate.TotalMs, gate.AvgMs)
		}
	}
	if result.Tokens.Total > 0 {
		t := result.Tokens
		fmt.Fprintf(w, "  tokens: %d total (%d in, %d out, %d cache read, %d cache write)\n", t.Total, t.Input, t.Output, t.CacheRead, t.CacheWrite)
	}
}

// statsJSON is the machine-readable report. Its numbers are the exact
// integer sums of the recorded lines (AC-5).
type statsJSON struct {
	Records   int                            `json:"records"`
	Days      int                            `json:"days"`
	Project   string                         `json:"project,omitempty"`
	Counts    map[domain.TelemetryKind]int   `json:"counts"`
	Durations map[domain.TelemetryKind]int64 `json:"duration_ms"`
	Gates     []statsGateJSON                `json:"gates"`
	Tokens    domain.Tokens                  `json:"tokens"`
}

type statsGateJSON struct {
	Gate    string `json:"gate"`
	Count   int    `json:"count"`
	TotalMs int64  `json:"total_ms"`
	AvgMs   int64  `json:"avg_ms"`
}

func writeStatsJSON(w io.Writer, result usecase.StatsResult) {
	out := statsJSON{Records: result.Records, Days: result.Days, Project: result.Project, Counts: result.Counts, Durations: result.Durations, Gates: []statsGateJSON{}, Tokens: result.Tokens}
	for _, gate := range result.Gates {
		out.Gates = append(out.Gates, statsGateJSON{Gate: gate.Gate, Count: gate.Count, TotalMs: gate.TotalMs, AvgMs: gate.AvgMs})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	// Encoding these plain structs cannot fail; a write error has nowhere
	// better to go than the exit status, which already reflects the result.
	_ = enc.Encode(out)
}

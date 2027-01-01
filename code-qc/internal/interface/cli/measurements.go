package cli

import (
	"time"

	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

// harnessCLI is the harness of a direct command run: no hook stands
// between the engine and the terminal that ran it.
const harnessCLI = "cli"

// record appends one measurement record, best effort: a failure never
// changes an answer or a verdict (SR-2), and a panic — an engine bug — is
// recovered and dropped too, so measurements can never turn a Stop into a
// block or a gate run into a failure. A nil store, as in a test that does
// not need one, records nothing.
func (a *App) record(rec domain.Measurement) {
	if a.measurements == nil {
		return
	}
	defer func() { _ = recover() }()
	_ = a.measurements.Append(rec)
}

// recordStopRuns appends a gate_run record for every run of the Stop's
// gates that ran: one record per repository a Stop checked (AC-1). A run
// with no report — one that could not be checked at all — is not a run of
// gates, and is not recorded.
func (a *App) recordStopRuns(in hookInput, runs []usecase.StopRun) {
	for _, run := range runs {
		a.recordGateRun(run.Report, harnessOf(in.Harness), boundedString(in.SessionID, maxIDBytes), boundedString(run.Root, maxPathBytes), domain.TierFast)
	}
}

// recordGateRun appends the gate_run record of a run's report: the whole
// run's time and each gate's own, with the tier, the outcome and who ran
// it. A run that executed no gates — a repository that is not opted in —
// is not a run, and records nothing.
func (a *App) recordGateRun(report domain.Report, harness, session, project string, tier domain.Tier) {
	if !report.Enabled {
		return
	}
	outcome := domain.OutcomeBlock
	if report.Passed() {
		outcome = domain.OutcomePass
	}
	gates := make([]domain.GateTiming, 0, len(report.Results))
	for _, result := range report.Results {
		gates = append(gates, domain.GateTiming{Gate: result.Gate, DurationMs: result.DurationMs})
	}
	a.record(domain.Measurement{
		Kind: domain.KindGateRun, Ts: time.Now().UTC(), Harness: harness, Session: session, Project: project,
		Tier: tier, Outcome: outcome, DurationMs: report.DurationMs, Gates: gates,
	})
}

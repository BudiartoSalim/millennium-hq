package domain

import "time"

// MeasurementKind is what a measurement record measured. The kinds are an
// enumeration: MeasurementKinds lists them, and a record of any other kind
// is malformed and skipped when the store is read.
type MeasurementKind string

// The record kinds.
const (
	// KindGateRun is one run of the gates, direct or through a Stop hook.
	KindGateRun MeasurementKind = "gate_run"
	// KindToolCall is one completed tool call.
	KindToolCall MeasurementKind = "tool_call"
	// KindAgentRun is one subagent run, with its duration, tool count and
	// token counts.
	KindAgentRun MeasurementKind = "agent_run"
	// KindLlmUsage is one assistant message's token usage.
	KindLlmUsage MeasurementKind = "llm_usage"
)

// MeasurementKinds lists every measurement kind.
func MeasurementKinds() []MeasurementKind {
	return []MeasurementKind{KindGateRun, KindToolCall, KindAgentRun, KindLlmUsage}
}

// MeasurementOutcome is what a gate run ended as.
type MeasurementOutcome string

// The outcomes of a gate run.
const (
	// OutcomePass is a run every gate passed.
	OutcomePass MeasurementOutcome = "pass"
	// OutcomeBlock is a run with findings.
	OutcomeBlock MeasurementOutcome = "block"
)

// Tokens are the token counts of one run or message: numbers only, no
// content (SR-5). The four counters are the breakdown; Total is the
// record's own total, which a harness may give (Claude Code's subagent
// measurements count their final API request only) or the engine sums.
type Tokens struct {
	Total      int64 `json:"total_tokens,omitempty"`
	Input      int64 `json:"input_tokens,omitempty"`
	Output     int64 `json:"output_tokens,omitempty"`
	CacheRead  int64 `json:"cache_read_tokens,omitempty"`
	CacheWrite int64 `json:"cache_write_tokens,omitempty"`
}

// Sum is the sum of the four counters, Total apart: what a record's total
// is when the event named none.
func (t Tokens) Sum() int64 { return t.Input + t.Output + t.CacheRead + t.CacheWrite }

// Add returns the sum of two token counts.
func (t Tokens) Add(other Tokens) Tokens {
	return Tokens{
		Total:      t.Total + other.Total,
		Input:      t.Input + other.Input,
		Output:     t.Output + other.Output,
		CacheRead:  t.CacheRead + other.CacheRead,
		CacheWrite: t.CacheWrite + other.CacheWrite,
	}
}

// GateTiming is one gate's time within a gate run.
type GateTiming struct {
	Gate       string `json:"gate"`
	DurationMs int64  `json:"duration_ms"`
}

// Measurement is one measured event: a gate run, a tool call, a
// subagent run or a message's token usage. It is content-free (SR-5,
// AC-8): it carries a timestamp, the kind, harness, project path, session
// id, gate, tool and model names, durations, token counts and outcome,
// and no field that could hold prompts, tool arguments, tool results,
// command text or file contents. Handlers copy only bounded values of the
// named fields into it.
//
// Harness is a free label, not an allowlisted enumeration: it is a wire
// label for grouping, and normalizing an unknown harness to "unknown"
// would lose the data a measurement exists to keep.
type Measurement struct {
	Kind    MeasurementKind `json:"kind"`
	Ts      time.Time       `json:"ts"`
	Harness string          `json:"harness,omitempty"`
	Session string          `json:"session,omitempty"`
	Project string          `json:"project,omitempty"`

	// Tier, Outcome, DurationMs and Gates are the gate run's
	// (KindGateRun): DurationMs is the whole run, Gates each gate's own.
	Tier         Tier               `json:"tier,omitempty"`
	Outcome      MeasurementOutcome `json:"outcome,omitempty"`
	DurationMs   int64              `json:"duration_ms,omitempty"`
	Gates        []GateTiming       `json:"gates,omitempty"`
	Tool         string             `json:"tool,omitempty"`
	ToolUseID    string             `json:"tool_use_id,omitempty"`
	ToolUseCount int64              `json:"tool_use_count,omitempty"`
	Models       []string           `json:"models,omitempty"`
	Model        string             `json:"model,omitempty"`
	Tokens       *Tokens            `json:"tokens,omitempty"`
}

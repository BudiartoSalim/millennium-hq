package cli

import (
	"encoding/json"
	"strconv"
	"time"

	"millennium-code-qc/internal/domain"
)

// The bounds of the telemetry fields copied from a hook event: labels,
// ids and names are short. A value past its bound is dropped, not
// truncated, so no record holds a fragment of something longer; a
// counter is a whole, non-negative number past which it is a malformed
// value, dropped like the rest. A tool name gets the wider bound: an
// MCP tool (mcp__<server>__<tool>) is named by the server's and the
// user's own configuration, and a tool name past its bound drops the
// whole record, so the bound must leave room for realistic names.
const (
	maxHarnessBytes  = 64
	maxNameBytes     = 128
	maxToolNameBytes = 512
	maxIDBytes       = 200
	maxPathBytes     = 512
	maxModels        = 16
	maxCounterValue  = int64(1) << 50
)

// harnessClaudeCode is the harness of an event that names none: the hook
// protocol comes from Claude Code, and a harness that means something
// else says so in the event's harness field.
const harnessClaudeCode = "claude-code"

// observeEvent records one observe event — a PostToolUse or a MessageEnd —
// and answers 0 with no output: it runs no gates and loads no config, it
// appends one line and returns (AC-2). Whatever the store does —
// unwritable, missing or corrupt (SR-2) — the answer does not change.
func (a *App) observeEvent(in hookInput) error {
	if rec, ok := observeRecord(in); ok {
		a.record(rec)
	}
	return nil
}

// observeRecord is the record of one observe event, and whether the event
// carries anything worth recording: one with no tool name and no
// subagent counters, no model and no usage, records nothing. It copies
// only bounded values of the named fields — nothing else of the event, no
// tool input, no tool response beyond the counters named below, can reach
// a record (SR-5).
func observeRecord(in hookInput) (domain.TelemetryRecord, bool) {
	switch in.Event {
	case "PostToolUse":
		return postToolUseRecord(in)
	case "MessageEnd":
		return messageEndRecord(in)
	}
	return domain.TelemetryRecord{}, false
}

// postToolUseRecord is the record of a PostToolUse event: an agent_run
// when the event carries subagent telemetry — any counter of an Agent or
// Task tool_response — and a tool_call otherwise. A tool call is recorded
// when it completed successfully: Claude Code reports the failures as
// PostToolUseFailure, which the engine does not record.
func postToolUseRecord(in hookInput) (domain.TelemetryRecord, bool) {
	tool := boundedString(in.ToolName, maxToolNameBytes)
	duration, _ := rawCount(in.DurationMs)
	agent := agentTelemetryOf(objectFields(in.ToolResponse))
	switch {
	case agent.any():
		return agentRunRecord(in, tool, duration, agent), true
	case tool != "":
		rec := eventRecord(in, domain.KindToolCall)
		rec.Tool = tool
		rec.ToolUseID = rawString(in.ToolUseID, maxIDBytes)
		rec.DurationMs = duration
		return rec, true
	}
	return domain.TelemetryRecord{}, false
}

// agentRunRecord is the record of a subagent run: the tool that ran it,
// its wall-clock duration, its tool count, the models it used and its
// token counts. totalDurationMs is the run's own wall clock and wins over
// the event's duration_ms; totalTokens is the subagent's final API request
// only, as Claude Code reports it, and wins over the sum of the usage
// breakdown.
func agentRunRecord(in hookInput, tool string, eventDuration int64, agent agentTelemetry) domain.TelemetryRecord {
	rec := eventRecord(in, domain.KindAgentRun)
	rec.Tool = tool
	rec.DurationMs = eventDuration
	if agent.hasDuration {
		rec.DurationMs = agent.totalDurationMs
	}
	rec.ToolUseCount = agent.toolUseCount
	rec.Models = agent.models
	if agent.hasTokens || agent.tokens.Sum() > 0 {
		tokens := agent.tokens
		tokens.Total = tokens.Sum()
		if agent.hasTokens {
			tokens.Total = agent.totalTokens
		}
		rec.Tokens = &tokens
	}
	return rec
}

// messageEndRecord is the record of a MessageEnd event — a millennium
// event pi's extension emits, which Claude Code does not: the assistant
// message that ended, its model and its token usage. pi's usage carries a
// cost too; the record carries token counts only (AC-8).
func messageEndRecord(in hookInput) (domain.TelemetryRecord, bool) {
	model := rawString(in.Model, maxNameBytes)
	tokens := usageOf(objectFields(in.Usage), "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens")
	if model == "" && tokens == (domain.Tokens{}) {
		return domain.TelemetryRecord{}, false
	}
	tokens.Total = tokens.Sum()
	rec := eventRecord(in, domain.KindLlmUsage)
	rec.Model = model
	rec.Tokens = &tokens
	return rec, true
}

// eventRecord is a record of an observe event, with the event's harness,
// session and project, bounded as the fields above say.
func eventRecord(in hookInput, kind domain.TelemetryKind) domain.TelemetryRecord {
	return domain.TelemetryRecord{
		Kind: kind, Ts: time.Now().UTC(),
		Harness: harnessOf(in.Harness), Session: boundedString(in.SessionID, maxIDBytes), Project: boundedString(in.Cwd, maxPathBytes),
	}
}

// agentTelemetry is the subagent counters of a tool_response, the
// telemetry Claude Code's Agent and Task results carry. Only the counters
// named here are read: a tool_response also carries the subagent's prompt,
// description and report, which no record may hold (SR-5).
type agentTelemetry struct {
	totalTokens, totalDurationMs, toolUseCount int64
	hasTokens, hasDuration                     bool
	tokens                                     domain.Tokens
	models                                     []string
}

// any reports whether the event carries any subagent counter.
func (a agentTelemetry) any() bool {
	return a.hasTokens || a.hasDuration || a.toolUseCount > 0 || a.tokens != (domain.Tokens{}) || len(a.models) > 0
}

// agentTelemetryOf reads the subagent counters out of a tool_response's
// fields: the named counters only, each dropped when malformed.
func agentTelemetryOf(fields map[string]json.RawMessage) agentTelemetry {
	var agent agentTelemetry
	if fields == nil {
		return agent
	}
	agent.totalTokens, agent.hasTokens = rawCount(fields["totalTokens"])
	agent.totalDurationMs, agent.hasDuration = rawCount(fields["totalDurationMs"])
	agent.toolUseCount, _ = rawCount(fields["totalToolUseCount"])
	agent.tokens = usageOf(objectFields(fields["usage"]), "input_tokens", "output_tokens", "cache_read_input_tokens", "cache_creation_input_tokens")
	agent.models = modelsUsed(fields["modelsUsed"])
	return agent
}

// usageOf is the token counters of a usage object's fields, by the names
// each wire uses: Claude Code's tool_response usage names the cache
// counters cache_read_input_tokens and cache_creation_input_tokens, the
// MessageEnd usage cache_read_tokens and cache_write_tokens.
func usageOf(fields map[string]json.RawMessage, input, output, cacheRead, cacheWrite string) domain.Tokens {
	if fields == nil {
		return domain.Tokens{}
	}
	var tokens domain.Tokens
	tokens.Input, _ = rawCount(fields[input])
	tokens.Output, _ = rawCount(fields[output])
	tokens.CacheRead, _ = rawCount(fields[cacheRead])
	tokens.CacheWrite, _ = rawCount(fields[cacheWrite])
	return tokens
}

// modelsUsed is the models of a modelsUsed array, bounded: at most
// maxModels names of maxNameBytes bytes each; an array that is not one of
// strings, or holds one too long, yields nothing.
func modelsUsed(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return nil
	}
	if len(names) > maxModels {
		names = names[:maxModels]
	}
	for _, name := range names {
		if len(name) > maxNameBytes {
			return nil
		}
	}
	return names
}

// rawString is a JSON string field, bounded: "" when the field is absent,
// not a string, or past its bound. A malformed value is dropped, never an
// error: observe events answer 0 whatever they hold.
func rawString(raw json.RawMessage, max int) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || len(s) > max {
		return ""
	}
	return s
}

// rawCount is a JSON number field that is a whole, non-negative count: 0
// and false when the field is absent, negative, fractional or past its
// bound.
func rawCount(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, false
	}
	value, err := strconv.ParseInt(n.String(), 10, 64)
	if err != nil || value < 0 || value > maxCounterValue {
		return 0, false
	}
	return value, true
}

// objectFields is a JSON object field decoded key by key: nil when the
// field is absent or not an object, so every field inside it drops too.
func objectFields(raw json.RawMessage) map[string]json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil
	}
	return fields
}

// boundedString is a string the engine already parsed, bounded for a
// record: "" when it is past its bound, so no record holds a fragment of
// something longer.
func boundedString(s string, max int) string {
	if len(s) > max {
		return ""
	}
	return s
}

// harnessOf is the harness of an event: the harness field's bounded name,
// or claude-code when the event does not name one. It is a free label, not
// an allowlist: normalizing an unknown harness to "unknown" would lose the
// data a measurement exists to keep.
func harnessOf(raw json.RawMessage) string {
	if harness := rawString(raw, maxHarnessBytes); harness != "" {
		return harness
	}
	return harnessClaudeCode
}

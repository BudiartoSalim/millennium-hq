package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

// AC-2: a PostToolUse event appends one tool_call record and exits 0 with
// no output. The observe path builds no dependencies: it runs no gates and
// loads no config.
func TestPostToolUseHook(t *testing.T) {
	h := &harness{measurements: &memoryMeasurements{}}
	code, out := runHook(t, h, map[string]any{
		"hook_event_name": "PostToolUse", "cwd": "/repo", "session_id": "s",
		"tool_name": "Bash", "duration_ms": 12, "tool_use_id": "toolu_1",
	})
	if code != 0 || out != nil || h.stdout.Len() != 0 || h.stderr.Len() != 0 {
		t.Fatalf("exit %d, output %v %q %q", code, out, h.stdout.String(), h.stderr.String())
	}
	if h.gotDir != "" {
		t.Fatalf("the observe path built dependencies in %q", h.gotDir)
	}
	if len(h.measurements.records) != 1 {
		t.Fatalf("records = %+v, want one", h.measurements.records)
	}
	rec := h.measurements.records[0]
	if rec.Kind != domain.KindToolCall || rec.Tool != "Bash" || rec.DurationMs != 12 || rec.ToolUseID != "toolu_1" {
		t.Errorf("record = %+v, want the tool call with its duration and id", rec)
	}
	if rec.Harness != "claude-code" || rec.Session != "s" || rec.Project != "/repo" {
		t.Errorf("record = %+v, want the default harness, the session and the project", rec)
	}
}

// A MessageEnd event appends one llm_usage record: the model and the token
// counts, with the total summed from the counters.
func TestMessageEndHook(t *testing.T) {
	h := &harness{measurements: &memoryMeasurements{}}
	code, out := runHook(t, h, map[string]any{
		"hook_event_name": "MessageEnd", "cwd": "/repo", "session_id": "s", "harness": "pi",
		"model": "claude-x",
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "cache_read_tokens": 2, "cache_write_tokens": 1},
	})
	if code != 0 || out != nil || h.stdout.Len() != 0 || h.stderr.Len() != 0 {
		t.Fatalf("exit %d, output %v", code, out)
	}
	if len(h.measurements.records) != 1 {
		t.Fatalf("records = %+v, want one", h.measurements.records)
	}
	rec := h.measurements.records[0]
	tokens := rec.Tokens
	if rec.Kind != domain.KindLlmUsage || rec.Model != "claude-x" || rec.Harness != "pi" || tokens == nil {
		t.Fatalf("record = %+v, want the message's usage", rec)
	}
	if *tokens != (domain.Tokens{Total: 18, Input: 10, Output: 5, CacheRead: 2, CacheWrite: 1}) {
		t.Errorf("tokens = %+v, want the counters with their sum", *tokens)
	}
}

// A PostToolUse carrying subagent counters is an agent_run: the run's own
// wall clock wins over the event's duration, and totalTokens, the final
// API request only, wins over the usage breakdown's sum.
func TestPostToolUseAgentCounters(t *testing.T) {
	h := &harness{measurements: &memoryMeasurements{}}
	code, _ := runHook(t, h, map[string]any{
		"hook_event_name": "PostToolUse", "cwd": "/repo", "session_id": "s", "tool_name": "Task", "duration_ms": 100,
		"tool_response": map[string]any{
			"totalTokens": 500, "totalDurationMs": 9000, "totalToolUseCount": 3,
			"usage":      map[string]any{"input_tokens": 300, "output_tokens": 200, "cache_read_input_tokens": 50, "cache_creation_input_tokens": 20},
			"modelsUsed": []any{"m1", "m2"},
		},
	})
	if code != 0 || len(h.measurements.records) != 1 {
		t.Fatalf("exit %d, records = %+v", code, h.measurements.records)
	}
	rec := h.measurements.records[0]
	if rec.Kind != domain.KindAgentRun || rec.Tool != "Task" || rec.DurationMs != 9000 || rec.ToolUseCount != 3 {
		t.Fatalf("record = %+v, want the subagent run", rec)
	}
	if !slices.Equal(rec.Models, []string{"m1", "m2"}) {
		t.Errorf("models = %v", rec.Models)
	}
	want := domain.Tokens{Total: 500, Input: 300, Output: 200, CacheRead: 50, CacheWrite: 20}
	if rec.Tokens == nil || *rec.Tokens != want {
		t.Errorf("tokens = %+v, want %+v", rec.Tokens, want)
	}
}

// malformedCase is one event with malformed measurement fields, and what it
// records: nothing when it had nothing to record, and one record keeping
// the fields that parsed.
type malformedCase struct {
	name         string
	event        map[string]any
	wantRecorded bool
	wantKind     domain.MeasurementKind
	wantDuration int64
	wantHarness  string
	wantID       string
	wantModels   int
}

// Malformed measurement values drop the field, never answer an error: every
// case exits 0 with no output, and the record keeps what parsed. An event
// with nothing to record records nothing.
func TestObserveDropsMalformedFields(t *testing.T) {
	tests := []malformedCase{
		{"a duration that is not a count", map[string]any{"tool_name": "Bash", "duration_ms": "abc"}, true, domain.KindToolCall, 0, "claude-code", "", 0},
		{"a negative duration", map[string]any{"tool_name": "Bash", "duration_ms": -5}, true, domain.KindToolCall, 0, "claude-code", "", 0},
		{"a fractional duration", map[string]any{"tool_name": "Bash", "duration_ms": 1.5}, true, domain.KindToolCall, 0, "claude-code", "", 0},
		{"a tool_response that is not an object", map[string]any{"tool_name": "Bash", "tool_response": "nope"}, true, domain.KindToolCall, 0, "claude-code", "", 0},
		{"counters that are not counts", map[string]any{"tool_name": "Task", "tool_response": map[string]any{"totalTokens": "x"}}, true, domain.KindToolCall, 0, "claude-code", "", 0},
		{"a harness that is not a string", map[string]any{"tool_name": "Bash", "harness": 123}, true, domain.KindToolCall, 0, "claude-code", "", 0},
		{"a tool_use_id that is not a string", map[string]any{"tool_name": "Bash", "tool_use_id": 456}, true, domain.KindToolCall, 0, "claude-code", "", 0},
		{"models that are not names", map[string]any{"tool_name": "Task", "tool_response": map[string]any{"totalTokens": 5, "modelsUsed": []any{1}}}, true, domain.KindAgentRun, 0, "claude-code", "", 0},
		{"an event with nothing to record", map[string]any{"tool_name": ""}, false, "", 0, "", "", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &harness{measurements: &memoryMeasurements{}}
			tt.event["hook_event_name"] = "PostToolUse"
			tt.event["cwd"] = "/repo"
			code, out := runHook(t, h, tt.event)
			assertObserveAnswer(t, h, code, out)
			assertDroppedFields(t, h.measurements.records, tt)
		})
	}
}

// assertDroppedFields checks what an event with malformed fields records:
// nothing when it had nothing to record, and one record keeping the fields
// that parsed, in the kind the counters chose.
func assertDroppedFields(t *testing.T, records []domain.Measurement, tt malformedCase) {
	t.Helper()
	if !tt.wantRecorded {
		if len(records) != 0 {
			t.Fatalf("records = %+v, want none", records)
		}
		return
	}
	if len(records) != 1 {
		t.Fatalf("records = %+v, want one", records)
	}
	rec := records[0]
	if rec.Kind != tt.wantKind || rec.DurationMs != tt.wantDuration || rec.Harness != tt.wantHarness || rec.ToolUseID != tt.wantID || len(rec.Models) != tt.wantModels {
		t.Errorf("record = %+v, want kind %q, duration %d, harness %q, id %q, %d models", rec, tt.wantKind, tt.wantDuration, tt.wantHarness, tt.wantID, tt.wantModels)
	}
}

// QT-4: the tool name is bounded in bytes, not runes, and a name past
// the bound drops the whole record: the record is content-free without
// its tool name, and a fragment of a longer one is worse than nothing.
// These fail with the old 128-byte bound, which dropped every name
// past it and so lost the record of every long MCP tool name.
func TestObserveToolNameBound(t *testing.T) {
	tests := []struct {
		name         string
		tool         string
		wantRecorded bool
	}{
		{"a 512-byte name records in full", strings.Repeat("a", 512), true},
		{"a 513-byte name drops the record", strings.Repeat("a", 513), false},
		{"a 512-byte name of 3-byte characters records", strings.Repeat("日", 170) + "ab", true},
		{"one byte past the bound drops, measured in bytes not runes", strings.Repeat("日", 170) + "abc", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &harness{measurements: &memoryMeasurements{}}
			code, out := runHook(t, h, map[string]any{
				"hook_event_name": "PostToolUse", "cwd": "/repo", "tool_name": tt.tool,
			})
			assertObserveAnswer(t, h, code, out)
			assertToolNameOutcome(t, h.measurements.records, tt.wantRecorded, tt.tool)
		})
	}
}

// assertToolNameOutcome checks what a tool name's bound decides: one
// record with the full name, or no record at all.
func assertToolNameOutcome(t *testing.T, records []domain.Measurement, wantRecorded bool, tool string) {
	t.Helper()
	if !wantRecorded {
		if len(records) != 0 {
			t.Fatalf("records = %+v, want none", records)
		}
		return
	}
	if len(records) != 1 || records[0].Tool != tool {
		t.Fatalf("records = %+v, want one with the full tool name", records)
	}
}

// assertObserveAnswer checks an observe event's answer: exit 0, no output.
func assertObserveAnswer(t *testing.T, h *harness, code int, out map[string]any) {
	t.Helper()
	if code != 0 || out != nil || h.stdout.Len() != 0 || h.stderr.Len() != 0 {
		t.Fatalf("exit %d, output %v %q %q", code, out, h.stdout.String(), h.stderr.String())
	}
}

// SR-5: the records of full events carry none of the events' content: no
// prompts, tool arguments, tool results, command text or file contents —
// only the named fields, bounded.
func TestObserveRecordsCarryNoEventContent(t *testing.T) {
	secrets := []string{"SECRET_COMMAND", "SECRET_PROMPT", "SECRET_DESCRIPTION", "SECRET_CONTENT", "SECRET_AGENT_ID", "SECRET_RESOLVED", "SECRET_TRANSCRIPT", "SECRET_MESSAGE"}
	h := &harness{measurements: &memoryMeasurements{}}
	code, _ := runHook(t, h, map[string]any{
		"hook_event_name": "PostToolUse", "cwd": "/repo", "session_id": "s",
		"tool_name": "Task", "tool_use_id": "toolu_1", "duration_ms": 10,
		"tool_input":      map[string]any{"command": "SECRET_COMMAND", "prompt": "SECRET_PROMPT", "file_path": "/repo/.millennium/config.json"},
		"transcript_path": "/tmp/SECRET_TRANSCRIPT.jsonl",
		"tool_response": map[string]any{
			"prompt": "SECRET_PROMPT", "description": "SECRET_DESCRIPTION", "content": "SECRET_CONTENT",
			"agentId": "SECRET_AGENT_ID", "resolvedModel": "SECRET_RESOLVED", "status": "completed",
			"totalTokens": 100, "totalDurationMs": 200, "totalToolUseCount": 1,
			"usage":      map[string]any{"input_tokens": 60, "output_tokens": 40},
			"modelsUsed": []any{"m"},
		},
	})
	if code != 0 || len(h.measurements.records) != 1 {
		t.Fatalf("exit %d, records = %+v", code, h.measurements.records)
	}
	assertNoContent(t, h.measurements.records[0], secrets)

	end := &harness{measurements: &memoryMeasurements{}}
	code, _ = runHook(t, end, map[string]any{
		"hook_event_name": "MessageEnd", "cwd": "/repo", "session_id": "s",
		"model": "claude-x", "usage": map[string]any{"input_tokens": 3, "output_tokens": 2},
		"text": "SECRET_MESSAGE", "message": map[string]any{"content": "SECRET_CONTENT"},
	})
	if code != 0 || len(end.measurements.records) != 1 {
		t.Fatalf("exit %d, records = %+v", code, end.measurements.records)
	}
	assertNoContent(t, end.measurements.records[0], append(secrets, "SECRET_MESSAGE"))
}

// assertNoContent fails unless the record's serialization holds none of
// the secrets, and its fields are the allowed ones.
func assertNoContent(t *testing.T, rec domain.Measurement, secrets []string) {
	t.Helper()
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range secrets {
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("the record %s holds %q", data, secret)
		}
	}
	allowed := map[string]bool{"kind": true, "ts": true, "harness": true, "session": true, "project": true,
		"tier": true, "outcome": true, "duration_ms": true, "gates": true, "tool": true, "tool_use_id": true,
		"tool_use_count": true, "models": true, "model": true, "tokens": true}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for name := range fields {
		if !allowed[name] {
			t.Errorf("the record has field %q, outside the allowed list", name)
		}
	}
}

// SR-2: a store that fails every write, or panics, still answers 0 with no
// output: measurements never change an answer. These fail the moment an
// observe error is returned or a panic escapes.
func TestObserveAlwaysZeroWhenStoreFails(t *testing.T) {
	for _, store := range []*memoryMeasurements{{err: errors.New("disk full")}, {panics: true}} {
		h := &harness{measurements: store}
		code, out := runHook(t, h, map[string]any{
			"hook_event_name": "PostToolUse", "cwd": "/repo", "tool_name": "Bash", "duration_ms": 1,
		})
		if code != 0 || out != nil || h.stdout.Len() != 0 || h.stderr.Len() != 0 {
			t.Fatalf("exit %d, output %v %q %q", code, out, h.stdout.String(), h.stderr.String())
		}
	}
}

// PERF-1: an observe event the strict parse refuses — too large for the
// read cap, or malformed — still answers 0 with no output and records
// nothing: the observe path's fail-open promise covers the event's bytes,
// not only its parsed fields, so a tool whose response outgrows the cap
// does not noise the session on every completion. An event that decides
// something keeps the strict answer. PERF-3: the lenient read takes the
// event's own field only — a key planted at any depth, before or after
// the real one or the only one, or duplicated at the top level, takes the
// strict answer, and an occurrence inside a string value never counts
// against a legitimate oversized observe. These fail the moment the
// lenient read is removed: the refused observe event would block.
func TestRefusedObserveEventsAnswerZero(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  int
	}{
		{"an oversized PostToolUse", refusedEvent("PostToolUse"), exitPass},
		{"an oversized MessageEnd", refusedEvent("MessageEnd"), exitPass},
		{"an oversized Stop", refusedEvent("Stop"), exitBlocked},
		{"a broken PostToolUse", `{"hook_event_name":"PostToolUse","cwd":`, exitPass},
		{"a broken MessageEnd", `{"hook_event_name":"MessageEnd","cwd":`, exitPass},
		{"a broken Stop", `{"hook_event_name":"Stop","cwd":`, exitBlocked},
		{"a broken PreToolUse", `{"hook_event_name":"PreToolUse","cwd":`, exitBlocked},
		{"a planted key inside a string", `{"hook_event_name":"Stop","cwd":"/repo","pad":"\"hook_event_name\":\"PostToolUse\"`, exitBlocked},
		{"a nested planted key before the real one", `{"cwd":"/repo","tool_input":{"hook_event_name":"PostToolUse"},"hook_event_name":"PreToolUse","pad":"` + strings.Repeat("x", maxHookInput), exitBlocked},
		{"a nested planted key after the real one", `{"cwd":"/repo","hook_event_name":"PreToolUse","tool_input":{"hook_event_name":"PostToolUse"},"pad":"` + strings.Repeat("x", maxHookInput), exitBlocked},
		{"a nested planted key as the only occurrence", `{"cwd":"/repo","tool_input":{"hook_event_name":"PostToolUse"},"pad":"` + strings.Repeat("x", maxHookInput), exitBlocked},
		{"a duplicated top-level key", `{"hook_event_name":"Stop","hook_event_name":"PostToolUse","pad":"` + strings.Repeat("x", maxHookInput), exitBlocked},
		{"an oversized PostToolUse with an escaped planted key in a string value", `{"cwd":"/repo","hook_event_name":"PostToolUse","pad":"\"hook_event_name\":\"PostToolUse\"` + strings.Repeat("x", maxHookInput), exitPass},
		{"an oversized PostToolUse with an escaped quote before its own key", `{"tool_response":{"content":"a\"b"},"hook_event_name":"PostToolUse","pad":"` + strings.Repeat("x", maxHookInput), exitPass},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &harness{measurements: &memoryMeasurements{}}
			h.stdin.WriteString(tt.input)
			if code := h.run(t, "hook"); code != tt.want {
				t.Fatalf("exit %d, want %d; stderr %q", code, tt.want, h.stderr.String())
			}
			if tt.want == exitPass && (h.stdout.Len() != 0 || h.stderr.Len() != 0 || len(h.measurements.records) != 0) {
				t.Fatalf("the refused event answered %q %q and recorded %+v", h.stdout.String(), h.stderr.String(), h.measurements.records)
			}
		})
	}
}

// refusedEvent is an event of the given name too large for the strict
// parse: its core fields come first, then padding past the read cap, so
// the document breaks off mid-string.
func refusedEvent(name string) string {
	return `{"cwd":"/repo","hook_event_name":"` + name + `","pad":"` + strings.Repeat("x", maxHookInput)
}

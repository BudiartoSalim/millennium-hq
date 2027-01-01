package domain

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"
)

// fullRecord is a record with every field of every kind set, for the
// serialization tests.
func fullRecord(kind MeasurementKind) Measurement {
	return Measurement{
		Kind: kind, Ts: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Harness: "pi", Session: "s", Project: "/p",
		Tier: TierFull, Outcome: OutcomePass, DurationMs: 5, Gates: []GateTiming{{Gate: "g", DurationMs: 5}},
		Tool: "Bash", ToolUseID: "t", ToolUseCount: 2, Models: []string{"m"}, Model: "m",
		Tokens: &Tokens{Total: 3, Input: 1, Output: 1, CacheRead: 1},
	}
}

// The kinds are an enumeration: MeasurementKinds lists them.
func TestMeasurementEnumerations(t *testing.T) {
	if !slices.Equal(MeasurementKinds(), []MeasurementKind{KindGateRun, KindToolCall, KindAgentRun, KindLlmUsage}) {
		t.Errorf("MeasurementKinds = %v", MeasurementKinds())
	}
}

func TestTokensSumAndAdd(t *testing.T) {
	tokens := Tokens{Input: 2, Output: 3, CacheRead: 4, CacheWrite: 5}
	if tokens.Sum() != 14 {
		t.Errorf("Sum = %d, want 14", tokens.Sum())
	}
	want := Tokens{Total: 1, Input: 3, Output: 3, CacheRead: 4, CacheWrite: 5}
	if got := tokens.Add(Tokens{Total: 1, Input: 1}); got != want {
		t.Errorf("Add = %+v, want %+v", got, want)
	}
}

// SR-5, AC-8: a serialized record of every kind carries only the allowed
// fields — timestamps, kind, harness, project path, session id,
// gate/tool/model names, durations, token counts and outcome — so no
// field outside the list can hold prompts, tool arguments, tool results,
// command text or file contents.
func TestRecordSerializationIsContentFree(t *testing.T) {
	for _, kind := range MeasurementKinds() {
		t.Run(string(kind), func(t *testing.T) {
			assertSerializedRecordIsContentFree(t, kind)
		})
	}
}

// assertSerializedRecordIsContentFree checks one kind's serialized record:
// its fields, its gate entries and its token counters are the allowed
// ones, and nothing else.
func assertSerializedRecordIsContentFree(t *testing.T, kind MeasurementKind) {
	t.Helper()
	allowed := map[string]bool{"kind": true, "ts": true, "harness": true, "session": true, "project": true,
		"tier": true, "outcome": true, "duration_ms": true, "gates": true, "tool": true, "tool_use_id": true,
		"tool_use_count": true, "models": true, "model": true, "tokens": true}
	tokenAllowed := map[string]bool{"total_tokens": true, "input_tokens": true, "output_tokens": true, "cache_read_tokens": true, "cache_write_tokens": true}
	data, err := json.Marshal(fullRecord(kind))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for name := range fields {
		if !allowed[name] {
			t.Errorf("%s record has field %q, outside the allowed list", kind, name)
		}
	}
	gates, _ := fields["gates"].([]any)
	if len(gates) != 1 {
		t.Fatalf("%s record's gates = %v", kind, fields["gates"])
	}
	entry := gates[0].(map[string]any)
	if len(entry) != 2 || entry["gate"] != "g" || entry["duration_ms"] != float64(5) {
		t.Errorf("%s record's gate entry = %v, want the gate and its time only", kind, entry)
	}
	tokens, _ := fields["tokens"].(map[string]any)
	for name := range tokens {
		if !tokenAllowed[name] {
			t.Errorf("%s record has token field %q", kind, name)
		}
	}
}

// A record survives the JSONL round trip the store makes.
func TestRecordRoundTrip(t *testing.T) {
	rec := fullRecord(KindGateRun)
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	var got Measurement
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, rec) {
		t.Errorf("round trip = %+v, want %+v", got, rec)
	}
}

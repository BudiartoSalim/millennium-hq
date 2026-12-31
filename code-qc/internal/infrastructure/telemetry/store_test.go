package telemetry

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"millennium-code-qc/internal/domain"
)

// rec is a record of the tool-call kind, with the fields a test checks.
func rec(tool string, durationMs int64) domain.TelemetryRecord {
	return domain.TelemetryRecord{Kind: domain.KindToolCall, Ts: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Tool: tool, DurationMs: durationMs}
}

// A record is appended as one line to the per-day file, and read back.
func TestAppendAndRecords(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, domain.StateFolderChosen)
	if err := store.Append(rec("Bash", 12)); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(rec("Edit", 7)); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Now().UTC().Format(dayFormat) + ".jsonl"
	if len(entries) != 1 || entries[0].Name() != want {
		t.Fatalf("the store holds %v, want one file named %s", entries, want)
	}
	var got []domain.TelemetryRecord
	store.Records(30, func(rec domain.TelemetryRecord) { got = append(got, rec) })
	if len(got) != 2 || got[0].Tool != "Bash" || got[0].DurationMs != 12 || got[1].Tool != "Edit" || !got[0].Ts.Equal(rec("", 0).Ts) {
		t.Fatalf("Records = %+v, want the two records in order", got)
	}
}

// SMOKE-1: the window is the last N calendar days, today included. Day
// files for today, 1 day back, N-1 days back and N days back: --days 1
// sees only today, and --days N sees today through N-1 days back and not
// N days back. This fails without the midnight cutoff: a cutoff with a
// time of day drops the newest in-window day, so --days 1 saw nothing and
// --days N saw N-1 days.
func TestRecordsWindowIsTheLastDaysCalendarDays(t *testing.T) {
	const days = 3
	dir := t.TempDir()
	store := New(dir, domain.StateFolderChosen)
	today := time.Now().UTC()
	for _, offset := range []int{0, -1, -(days - 1), -days} {
		writeDayFile(t, dir, today.AddDate(0, 0, offset), strconv.Itoa(offset))
	}
	tests := []struct {
		name  string
		asked int
		want  []string
	}{
		{"one day sees only today", 1, []string{"0"}},
		{"three days see today through two days back", days, []string{"-2", "-1", "0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			store.Records(tt.asked, func(rec domain.TelemetryRecord) { got = append(got, rec.Tool) })
			if !slices.Equal(got, tt.want) {
				t.Fatalf("Records(%d) saw %v, want the days %v", tt.asked, got, tt.want)
			}
		})
	}
}

// writeDayFile writes one record naming offset into the day file of the
// day it names.
func writeDayFile(t *testing.T, dir string, day time.Time, tool string) {
	t.Helper()
	line, err := json.Marshal(rec(tool, 1))
	if err != nil {
		t.Fatal(err)
	}
	name := day.Format(dayFormat) + ".jsonl"
	if err := os.WriteFile(filepath.Join(dir, name), append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

// SR-3: malformed lines are skipped, and a file the store cannot read is
// skipped too; the report degrades to what it could read.
func TestRecordsSkipsMalformedLinesAndFiles(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, domain.StateFolderChosen)
	good, err := json.Marshal(rec("Bash", 12))
	if err != nil {
		t.Fatal(err)
	}
	name := time.Now().UTC().Format(dayFormat) + ".jsonl"
	content := string(good) + "\n" + "not json\n" + `{"kind":"bogus"}` + "\n" + `{"kind": "tool_call"` + "\n\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notadate.jsonl"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []domain.TelemetryRecord
	store.Records(30, func(rec domain.TelemetryRecord) { got = append(got, rec) })
	if len(got) != 1 || got[0].Tool != "Bash" {
		t.Fatalf("Records = %+v, want the one good record", got)
	}
}

// SR-3: reads are bounded. A file past the per-file bound is skipped, and
// once the total bound is reached no further file is read: a corrupt or
// huge store degrades the report, it never grows the engine's memory.
func TestRecordsBoundsReads(t *testing.T) {
	oldFile, oldTotal := maxFileBytes, maxTotalBytes
	maxFileBytes, maxTotalBytes = 1<<20, 100
	t.Cleanup(func() { maxFileBytes, maxTotalBytes = oldFile, oldTotal })
	dir := t.TempDir()
	store := New(dir, domain.StateFolderChosen)
	today := time.Now().UTC()
	// Two files of exactly the total bound, newline included: the first is
	// read and the bound reached, so the second is never read.
	for offset, tool := range map[int]string{-1: "first", 0: "second"} {
		name := today.AddDate(0, 0, offset).Format(dayFormat) + ".jsonl"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(exactLine(t, 99, tool)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var got []domain.TelemetryRecord
	store.Records(30, func(rec domain.TelemetryRecord) { got = append(got, rec) })
	if len(got) != 1 || got[0].Tool != "first" {
		t.Fatalf("Records = %+v, want only the first file's record", got)
	}
	// A file past the per-file bound is skipped entirely.
	for _, entry := range mustEntries(t, dir) {
		if err := os.Remove(filepath.Join(dir, entry)); err != nil {
			t.Fatal(err)
		}
	}
	maxTotalBytes = 1 << 20
	// A file past the per-file bound is skipped entirely: a valid record
	// hidden past the bound is never read, so it is never reported.
	hidden, err := json.Marshal(rec("hidden", 1))
	if err != nil {
		t.Fatal(err)
	}
	huge := strings.Repeat("x", int(maxFileBytes)) + "\n" + string(hidden) + "\n"
	if err := os.WriteFile(filepath.Join(dir, today.Format(dayFormat)+".jsonl"), []byte(huge), 0o600); err != nil {
		t.Fatal(err)
	}
	visits := 0
	store.Records(30, func(domain.TelemetryRecord) { visits++ })
	if visits != 0 {
		t.Fatalf("Records visited %d, want nothing from the huge file", visits)
	}
}

// PERF-2: a dense store aggregates exactly and completes: Records visits
// every record one at a time, so the aggregate never holds them all. The
// noise around the records — malformed lines, blank lines, a kind the
// engine does not write — drops as it always did.
func TestRecordsVisitsADenseStoreExactly(t *testing.T) {
	const records = 10000
	dir := t.TempDir()
	store := New(dir, domain.StateFolderChosen)
	name := time.Now().UTC().Format(dayFormat) + ".jsonl"
	var buf bytes.Buffer
	want := int64(0)
	for i := range records {
		line, err := json.Marshal(rec("Bash", int64(i%7)))
		if err != nil {
			t.Fatal(err)
		}
		want += int64(i % 7)
		buf.Write(line)
		buf.WriteByte('\n')
		if i%1000 == 0 {
			buf.WriteString("not json\n\n{\"kind\":\"bogus\"}\n")
		}
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var count int
	var total int64
	store.Records(30, func(rec domain.TelemetryRecord) {
		count++
		total += rec.DurationMs
	})
	if count != records || total != want {
		t.Fatalf("Records visited %d records over %d ms, want %d over %d", count, total, records, want)
	}
}

// SEC-2: the day-file listing is bounded. A folder holding more entries
// than the cap is not listed: the report degrades to no records and the
// retention skips, as every other unreadable part of the store does, and
// the listing never reads the mass into memory. The append still works.
func TestRecordsDegradesOnAnUntrustedListing(t *testing.T) {
	old := maxListEntries
	maxListEntries = 8
	t.Cleanup(func() { maxListEntries = old })
	dir := t.TempDir()
	store := New(dir, domain.StateFolderChosen)
	writeDayFile(t, dir, time.Now().UTC(), "first")
	for i := range maxListEntries + 1 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("junk-%02d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	visits := 0
	store.Records(30, func(domain.TelemetryRecord) { visits++ })
	if visits != 0 {
		t.Fatalf("Records visited %d, want none: the listing is past the cap", visits)
	}
	// The append still works: with no day file of today yet, the
	// retention listing is past the cap and skipped, and the record
	// lands.
	if err := os.Remove(filepath.Join(dir, time.Now().UTC().Format(dayFormat)+".jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(rec("Bash", 1)); err != nil {
		t.Fatal(err)
	}
}

// mustEntries lists dir's entries.
func mustEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// exactLine is a record line of exactly size bytes, naming the tool; the
// padding is an unknown field, which a record does not declare.
func exactLine(t *testing.T, size int, tool string) string {
	t.Helper()
	prefix := `{"kind":"tool_call","ts":"2026-01-02T03:04:05Z","tool":"` + tool + `","pad":"`
	suffix := `"}`
	pad := size - len(prefix) - len(suffix)
	if pad < 0 {
		t.Fatalf("a line of %d bytes cannot name %q", size, tool)
	}
	return prefix + strings.Repeat("p", pad) + suffix
}

// Retention: the first append of a day removes the day files older than
// the cap and keeps the rest, whatever else lies in the folder.
func TestRetentionRemovesOldDayFiles(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, domain.StateFolderChosen)
	today := time.Now().UTC()
	for _, day := range []time.Time{today.AddDate(0, 0, -maxKeepDays-1), today.AddDate(0, 0, -1)} {
		if err := os.WriteFile(filepath.Join(dir, day.Format(dayFormat)+".jsonl"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(rec("Bash", 1)); err != nil {
		t.Fatal(err)
	}
	kept := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		kept[entry.Name()] = true
	}
	old := today.AddDate(0, 0, -maxKeepDays-1).Format(dayFormat) + ".jsonl"
	recent := today.AddDate(0, 0, -1).Format(dayFormat) + ".jsonl"
	current := today.Format(dayFormat) + ".jsonl"
	if kept[old] || !kept[recent] || !kept[current] || !kept["notes.txt"] {
		t.Fatalf("the folder holds %v, want the recent days, today and notes.txt, and no %s", kept, old)
	}
}

// A folder that cannot be used fails the append with what failed; Records
// degrades instead, to nothing.
func TestAppendFailsWhenTheFolderCannotBeUsed(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	store := New(file, domain.StateFolderChosen)
	if err := store.Append(rec("Bash", 1)); err == nil || !strings.Contains(err.Error(), "telemetry") {
		t.Fatalf("Append = %v, want an error naming the telemetry folder", err)
	}
	visits := 0
	store.Records(30, func(domain.TelemetryRecord) { visits++ })
	if visits != 0 {
		t.Fatalf("Records visited %d, want nothing", visits)
	}
}

// SR-1: the telemetry package performs no network I/O: every import of
// its source is on this allowlist, which holds no network package.
func TestTelemetryImportsNothingNetwork(t *testing.T) {
	allowed := map[string]bool{
		"bytes": true, "encoding/json": true, "errors": true, "fmt": true, "io": true, "io/fs": true, "os": true,
		"slices": true, "strings": true, "syscall": true, "time": true,
		"millennium-code-qc/internal/domain":                    true,
		"millennium-code-qc/internal/infrastructure/statestore": true,
		"millennium-code-qc/internal/infrastructure/strictfile": true,
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if !allowed[path] {
				t.Errorf("%s imports %q, which is not on the allowlist", name, path)
			}
		}
	}
}

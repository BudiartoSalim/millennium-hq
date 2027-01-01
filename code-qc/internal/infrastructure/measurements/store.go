// Package measurements appends the engine's measurement records — gate runs,
// tool calls, subagent runs and token usage — to per-day files in the
// engine's private measurements folder, and reads them back for `stats`. The
// store is local only: it performs no network I/O (SR-1). Writes are
// best-effort — every failure is an error callers drop, and no verdict
// depends on one (SR-2) — and reads are bounded, skipping what they
// cannot parse, so a corrupt store degrades a report instead of crashing
// it (SR-3).
package measurements

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/statestore"
	"millennium-code-qc/internal/infrastructure/strictfile"
)

// dayFormat names the per-day files, by their UTC day.
const dayFormat = "2006-01-02"

// maxKeepDays is how long records are kept: the first append of a day
// removes the day files older than this, so the store cannot grow without
// bound. A day holds a few hundred kilobytes at most, so the age cap also
// caps the total size.
const maxKeepDays = 90

// maxDayFiles bounds the day files one listing is trusted with: the most
// recent are read, the older ones drop out of the report.
const maxDayFiles = 512

// maxListEntries bounds the day-file listing: a folder holding more
// entries than this is not listed at all, and its day files drop out of
// the report and the cleanup (SEC-2): the listing cannot grow the
// engine's memory, whatever the folder holds. Tests shrink it.
var maxListEntries = 8 * maxDayFiles

// The byte bounds of one read (SR-3): tests shrink them.
var (
	maxFileBytes  = int64(8) << 20
	maxTotalBytes = int64(64) << 20
)

// Store appends records to per-day JSONL files in the engine's private
// measurements folder, reached through the same trusted-directory rules as
// the state folder (SR-4).
type Store struct {
	dir   string
	place domain.StateFolderPlace
}

// New returns a store in dir, created on first use; place says whether dir
// is the fallback in the shared temporary directory, which is checked
// before it is used.
func New(dir string, place domain.StateFolderPlace) *Store {
	return &Store{dir: dir, place: place}
}

// Append appends one record as one JSON line to today's file, creating the
// folder and the file, and removes the day files older than maxKeepDays
// the first time it writes a day. Every failure — a folder that cannot be
// opened or trusted, a full disk — is returned as an error naming what
// failed. Callers drop it (SR-2): measurements never change a verdict, and
// nothing it does can make one fail.
func (s *Store) Append(rec domain.Measurement) error {
	root, err := statestore.Open(s.dir, s.place, statestore.CreateFolder)
	if err != nil {
		return fmt.Errorf("open the measurements folder: %w", err)
	}
	defer root.Close()
	now := time.Now().UTC()
	name := now.Format(dayFormat) + ".jsonl"
	if _, err := root.Stat(name); errors.Is(err, fs.ErrNotExist) {
		removeOldDays(root, now)
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode the measurement record: %w", err)
	}
	f, err := openAppend(root, name)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return fmt.Errorf("append to the measurements file %s: %w", name, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close the measurements file %s: %w", name, err)
	}
	return nil
}

// openAppend opens the day file for appending. The file must be a regular
// file or absent: a named pipe planted at its name would hold the open
// until a writer came, and a gate run hung in such an open ignores
// SIGTERM and SIGINT (SEC-1). It is opened non-blocking too, so a pipe
// swapped in between the look and the open cannot hold it either, and a
// look that fails for any other reason is left to the open, which
// refuses what it cannot open. A refusal is an error the caller drops
// (SR-2): the record is lost, and nothing else changes.
func openAppend(root *os.Root, name string) (*os.File, error) {
	if info, err := root.Lstat(name); err == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("open the measurements file %s: it is not a regular file", name)
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_APPEND|nonBlock, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the measurements file %s: %w", name, err)
	}
	return f, nil
}

// Records visits the records of the last days calendar days, today
// included, oldest first, one at a time: the store streams, so a huge
// store cannot grow the engine's memory. It cannot fail, and visits what
// it could read: a missing folder holds no records, and a malformed
// line, a file it cannot read or one past the byte bounds is skipped.
// That degradation is the designed behaviour for a corrupt store (SR-3),
// not an error swallowed: a report degrades to the records it could
// read, and the command never crashes on the store.
func (s *Store) Records(days int, visit func(domain.Measurement)) {
	root, err := statestore.Open(s.dir, s.place, statestore.ExistingFolder)
	if err != nil {
		return
	}
	defer root.Close()
	// Day files are named by their UTC midnight, so the cutoff must be
	// midnight too: one with a time of day drops the newest in-window day
	// (SMOKE-1).
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	cutoff := today.AddDate(0, 0, -(days - 1))
	used := int64(0)
	for _, name := range dayFiles(root, cutoff) {
		if used >= maxTotalBytes {
			break
		}
		data, err := strictfile.ReadRegularIn(root, name, min(maxFileBytes, maxTotalBytes-used))
		if err != nil {
			continue
		}
		used += int64(len(data))
		visitLines(data, visit)
	}
}

// removeOldDays removes the day files older than maxKeepDays, best
// effort: a failure loses nothing but the cleanup, and the next append
// tries again. A folder whose listing is not trusted is left alone
// (SEC-2).
func removeOldDays(root *os.Root, now time.Time) {
	entries, err := listDayEntries(root)
	if err != nil {
		return
	}
	cutoff := now.AddDate(0, 0, -maxKeepDays)
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		if day, ok := dayFileDate(entry.Name()); ok && day.Before(cutoff) {
			_ = root.Remove(entry.Name())
		}
	}
}

// listDayEntries lists the store folder through root, bounded: a folder
// holding more than maxListEntries entries is not listed at all, so a
// planted mass of files cannot grow the engine's memory (SEC-2). The
// entries come in directory order; the callers that need order sort them.
func listDayEntries(root *os.Root) ([]fs.DirEntry, error) {
	f, err := root.Open(".")
	if err != nil {
		return nil, fmt.Errorf("open the measurements folder: %w", err)
	}
	defer f.Close()
	entries, err := f.ReadDir(maxListEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("list the measurements folder: %w", err)
	}
	if len(entries) > maxListEntries {
		return nil, fmt.Errorf("the measurements folder holds more than %d entries", maxListEntries)
	}
	return entries, nil
}

// dayFiles are the day files at or after cutoff, oldest first: the day
// names sort into chronological order, and the most recent maxDayFiles
// are kept. A folder whose listing is not trusted holds no day files
// (SEC-2): the report degrades to none, as every other unreadable part
// of the store does (SR-3).
func dayFiles(root *os.Root, cutoff time.Time) []string {
	entries, err := listDayEntries(root)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		if day, ok := dayFileDate(entry.Name()); ok && !day.Before(cutoff) {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	if len(names) > maxDayFiles {
		names = names[len(names)-maxDayFiles:]
	}
	return names
}

// dayFileDate is the UTC day a day file's name names, and whether it is
// one.
func dayFileDate(name string) (time.Time, bool) {
	if !strings.HasSuffix(name, ".jsonl") {
		return time.Time{}, false
	}
	day, err := time.Parse(dayFormat, strings.TrimSuffix(name, ".jsonl"))
	if err != nil {
		return time.Time{}, false
	}
	return day, true
}

// visitLines parses one file's bytes, visiting each record it decodes and
// skipping the lines that are not records of a kind the engine writes
// (SR-3). Records are visited as they decode, never held: a huge file
// cannot grow the engine's memory.
func visitLines(data []byte, visit func(domain.Measurement)) {
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var rec domain.Measurement
		if err := json.Unmarshal(line, &rec); err != nil {
			continue
		}
		if !slices.Contains(domain.MeasurementKinds(), rec.Kind) {
			continue
		}
		visit(rec)
	}
}

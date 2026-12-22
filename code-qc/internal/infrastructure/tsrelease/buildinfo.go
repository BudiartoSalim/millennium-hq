package tsrelease

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"millennium-code-qc/internal/infrastructure/strictfile"
)

// buildInfoDir is the folder of a private place that holds the folders of
// tsc's build-info files, one for each run of tsc.
const buildInfoDir = "tsbuildinfo"

// buildInfoName is the file tsc writes its build information to.
const buildInfoName = "tsbuildinfo"

// runPrefix starts the name of each run's folder.
const runPrefix = "run-"

// staleAfter is how long a run's folder may stay before a later run
// removes it as one an engine left behind when it was killed before it
// could remove it (the hooks' watchdog, SIGKILL): longer than any run of
// tsc lasts, which the starter's cap of 10 minutes bounds (no hook's
// budget is longer), with a margin. A folder's time is when tsc last
// wrote in it, so a run still going is never this old.
const staleAfter = 15 * time.Minute

// maxBuildInfoEntries bounds the entries a new run lists to find stale
// folders: far more than the runs of tsc that go on at once, so that only
// stale folders that could not be removed, run after run, reach it.
const maxBuildInfoEntries = 256

// BuildInfoFile is a build-info file for one run of tsc, in a new folder of
// its own in the private place of the copy, readable by its owner only, so
// that tsc reads nothing an earlier run left: a check that rested on an
// earlier run's file could miss an error, as one does with
// assumeChangesOnlyAffectDirectDependencies. tsc runs with a build-info
// file all the same, because a composite project refuses to run without
// one, and turning composite off would change what tsc reports. remove
// removes the folder and what tsc wrote in it; call it once tsc is done.
// Before it makes the folder, it removes those of earlier runs that are
// stale (see removeStale).
func (c *Compiler) BuildInfoFile() (file string, remove func() error, err error) {
	base := filepath.Join(filepath.Dir(c.dir), buildInfoDir)
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", nil, fmt.Errorf("keep tsc's build-info file: %w", err)
	}
	if err := removeStale(base, time.Now()); err != nil {
		return "", nil, fmt.Errorf("keep tsc's build-info file: %w", err)
	}
	dir, err := os.MkdirTemp(base, runPrefix)
	if err != nil {
		return "", nil, fmt.Errorf("keep tsc's build-info file: %w", err)
	}
	remove = func() error {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("remove tsc's build-info file: %w", err)
		}
		return nil
	}
	return filepath.Join(dir, buildInfoName), remove, nil
}

// removeStale removes the folders of runs in base that are older than
// staleAfter at now, and nothing else: base is listed without following a
// link, at most maxBuildInfoEntries entries, and an entry that is not a
// folder, a link included, is passed over. Nothing is written where
// nothing is stale.
//
// A stale folder that cannot be removed is no error for this run, whose
// type check needs none of it: it stays stale, and every later run tries
// again, so one that something still held, as a process that outlived a
// killed run can on Windows, goes once it is let go. It is reported once
// such folders could make the place grow without bound: when base holds
// more than maxBuildInfoEntries entries, the run fails, saying which
// folder to empty.
func removeStale(base string, now time.Time) error {
	entries, err := strictfile.ReadDir(base, maxBuildInfoEntries)
	if errors.Is(err, strictfile.ErrTooManyEntries) {
		return fmt.Errorf("%w: these are folders of runs of tsc that ended without removing them, and that the engine could not remove since; "+
			"remove the %s* folders in it that are more than %s old", err, runPrefix, staleAfter)
	}
	if err != nil {
		return fmt.Errorf("look for folders earlier runs left: %w", err)
	}
	for _, entry := range entries {
		if stale(entry, now) {
			// A failure is reported only at the bound (see above).
			_ = os.RemoveAll(filepath.Join(base, entry.Name()))
		}
	}
	return nil
}

// stale reports whether entry, as the listing gives it, is the folder of
// a run older than staleAfter at now. Its time is read without following
// a link; one that cannot be read is not stale.
func stale(entry fs.DirEntry, now time.Time) bool {
	if !entry.IsDir() || !strings.HasPrefix(entry.Name(), runPrefix) {
		return false
	}
	info, err := entry.Info()
	return err == nil && now.Sub(info.ModTime()) > staleAfter
}

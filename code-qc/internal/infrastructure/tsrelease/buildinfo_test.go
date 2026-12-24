package tsrelease

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// placedCompiler is a compiler of testRelease whose copy is in the plugin's
// data directory; it returns the compiler and the folder of the place that
// holds the build-info folders.
func placedCompiler(t *testing.T) (*Compiler, string) {
	t.Helper()
	data, _ := privateEnv(t, true, false)
	c, _ := testCompiler(t)
	if err := c.place(testBytes()); err != nil {
		t.Fatal(err)
	}
	return c, filepath.Join(data, "typescript", "tsbuildinfo")
}

// assertOwnerOnly fails unless each of dirs has mode 0700 (but on Windows,
// which has no such modes).
func assertOwnerOnly(t *testing.T, dirs ...string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	for _, dir := range dirs {
		if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v, %v; want mode 0700", dir, info, err)
		}
	}
}

// buildInfoFile is BuildInfoFile of c, which must not fail.
func buildInfoFile(t *testing.T, c *Compiler) (string, func() error) {
	t.Helper()
	file, remove, err := c.BuildInfoFile()
	if err != nil {
		t.Fatal(err)
	}
	return file, remove
}

// SR-12, SR-12a: each run of tsc gets a build-info file that does not
// exist yet, in a new folder of its own in the private place of the copy,
// its owner's only; removing it leaves nothing of that run, and nothing of
// one run is in the folder of the next.
func TestBuildInfoFileIsNewForEachRun(t *testing.T) {
	c, base := placedCompiler(t)
	first, removeFirst := buildInfoFile(t, c)
	if filepath.Dir(filepath.Dir(first)) != base || filepath.Base(first) != "tsbuildinfo" {
		t.Fatalf("the build-info file is %s, want <%s>/<a folder of the run's>/tsbuildinfo", first, base)
	}
	assertOwnerOnly(t, base, filepath.Dir(first))
	if _, err := os.Lstat(first); !os.IsNotExist(err) {
		t.Fatalf("the build-info file is there before tsc ran: %v", err)
	}
	writeFile(t, first, "what tsc wrote")
	second, removeSecond := buildInfoFile(t, c)
	if filepath.Dir(second) == filepath.Dir(first) {
		t.Fatalf("the next run has the folder of the first, %s", filepath.Dir(first))
	}
	if entries, err := os.ReadDir(filepath.Dir(second)); err != nil || len(entries) != 0 {
		t.Fatalf("the next run's folder holds %v, %v; want nothing", entries, err)
	}
	if err := removeFirst(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Dir(first)); !os.IsNotExist(err) {
		t.Fatalf("the first run's folder was kept: %v", err)
	}
	if err := removeSecond(); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Fatalf("%s holds %v, %v after both runs; want nothing", base, entries, err)
	}
}

// A place where no build-info folder can be made, and one that cannot be
// removed, fail with what went wrong.
func TestBuildInfoFileThatCannotBeKept(t *testing.T) {
	c, base := placedCompiler(t)
	writeFile(t, base, "a file, not a folder")
	if _, _, err := c.BuildInfoFile(); err == nil || !strings.HasPrefix(err.Error(), "keep tsc's build-info file: ") {
		t.Fatalf("no folder for the build-info files: %v", err)
	}
	removeFile(t, base)
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	file, remove := buildInfoFile(t, c)
	writeFile(t, file, "what tsc wrote")
	if err := os.Chmod(base, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(base, 0o700) })
	if err := remove(); err == nil || !strings.HasPrefix(err.Error(), "remove tsc's build-info file: ") || !strings.Contains(err.Error(), filepath.Dir(file)) {
		t.Fatalf("a build-info folder that cannot be removed: %v", err)
	}
}

// makeAged makes the folder rel in base, with a file in it, last written
// age ago.
func makeAged(t *testing.T, base, rel string, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(base, rel)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "tsbuildinfo"), "what a killed run's tsc wrote")
	setAge(t, dir, age)
	return dir
}

// setAge sets the time p was last written to age ago, without following a
// link.
func setAge(t *testing.T, p string, age time.Duration) {
	t.Helper()
	when := time.Now().Add(-age)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
}

// CR-4: a new run removes the folders runs left more than 15 minutes ago,
// as an engine that was killed leaves them, and nothing else: not a
// younger run's folder, which may still be in use, not another folder or
// a file, and not what a link leads to.
func TestBuildInfoFileRemovesWhatKilledRunsLeft(t *testing.T) {
	c, base := placedCompiler(t)
	outside := makeAged(t, t.TempDir(), "elsewhere", time.Hour)
	stale := makeAged(t, base, "run-killed", 16*time.Minute)
	staleDeep := makeAged(t, base, "run-deep/a/b", time.Hour)
	setAge(t, filepath.Join(base, "run-deep"), time.Hour)
	young := makeAged(t, base, "run-going", 14*time.Minute)
	other := makeAged(t, base, "kept", time.Hour)
	writeFile(t, filepath.Join(base, "run-file"), "not a folder")
	setAge(t, filepath.Join(base, "run-file"), time.Hour)
	if err := os.Symlink(outside, filepath.Join(base, "run-link")); err != nil {
		t.Fatal(err)
	}
	file, remove := buildInfoFile(t, c)
	defer func() { _ = remove() }()
	for _, gone := range []string{stale, filepath.Dir(filepath.Dir(staleDeep))} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Errorf("%s, left more than 15 minutes ago, was kept: %v", gone, err)
		}
	}
	kept := []string{young, other, filepath.Join(base, "run-file"), filepath.Join(base, "run-link"), filepath.Join(outside, "tsbuildinfo"), filepath.Dir(file)}
	for _, p := range kept {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s was removed: %v", p, err)
		}
	}
}

// U-12: where nothing is stale, looking for stale folders writes nothing:
// the place is as it was.
func TestRemoveStaleWritesNothingWhenNothingIsStale(t *testing.T) {
	base := t.TempDir()
	makeAged(t, base, "run-going", time.Minute)
	makeAged(t, base, "kept", time.Hour)
	setAge(t, base, time.Hour)
	before, err := os.Stat(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := removeStale(base, time.Now()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(base)
	if err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("the place changed: %v, %v; was %v", after, err, before)
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 2 {
		t.Fatalf("the place holds %v, %v; want both entries", entries, err)
	}
}

// A place with more entries than the bound is not listed: the run fails,
// naming the place and saying what to remove, and makes no folder.
func TestBuildInfoFileWithTooManyLeftFolders(t *testing.T) {
	c, base := placedCompiler(t)
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range maxBuildInfoEntries + 1 {
		writeFile(t, filepath.Join(base, fmt.Sprintf("run-%d", i)), "")
	}
	_, _, err := c.BuildInfoFile()
	if err == nil || !strings.HasPrefix(err.Error(), "keep tsc's build-info file: "+base) || !strings.Contains(err.Error(), "remove the run-* folders in it that are more than 15m0s old") {
		t.Fatalf("too many entries: %v", err)
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != maxBuildInfoEntries+1 {
		t.Fatalf("the place holds %d entries, %v; want no new one", len(entries), err)
	}
}

// A place that is a link is not listed through: the run fails.
func TestBuildInfoFileRefusesALinkedPlace(t *testing.T) {
	c, base := placedCompiler(t)
	if err := os.Symlink(t.TempDir(), base); err != nil {
		t.Skipf("no symbolic link here: %v", err)
	}
	if _, _, err := c.BuildInfoFile(); err == nil || !strings.Contains(err.Error(), "look for folders earlier runs left: ") {
		t.Fatalf("a linked place: %v", err)
	}
}

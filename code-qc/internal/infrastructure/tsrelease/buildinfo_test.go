package tsrelease

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

// placedCompiler is a compiler of testRelease whose copy is in the plugin's
// data directory, which it returns.
func placedCompiler(t *testing.T) (*Compiler, string) {
	t.Helper()
	data, _ := privateEnv(t, true, false)
	c, _ := testCompiler(t)
	if err := c.place(testBytes()); err != nil {
		t.Fatal(err)
	}
	return c, filepath.Join(data, "typescript", "tsbuildinfo")
}

// ageAll sets the times of path, and of everything in it, to age ago.
func ageAll(t *testing.T, path string, age time.Duration) {
	t.Helper()
	when := time.Now().Add(-age)
	err := filepath.Walk(path, func(p string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, when, when)
	})
	if err != nil {
		t.Fatal(err)
	}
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

// SR-6, SR-12: tsc's build-info file is in the private place of the copy,
// in a folder of the project's own, its owner's only. The next run reuses
// it and writes nothing: the folder that holds the projects' folders is
// not changed.
func TestBuildInfoFileIsKeptPerProject(t *testing.T) {
	c, base := placedCompiler(t)
	first, err := c.BuildInfoFile("/repo/web")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(filepath.Dir(first)) != base || filepath.Base(first) != "tsbuildinfo" || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(filepath.Base(filepath.Dir(first))) {
		t.Fatalf("the build-info file is %s, want <%s>/<the project's folder>/tsbuildinfo", first, base)
	}
	assertOwnerOnly(t, base, filepath.Dir(first))
	other, err := c.BuildInfoFile("/repo/api")
	if err != nil || filepath.Dir(other) == filepath.Dir(first) {
		t.Fatalf("another project's build-info file: %s, %v; want a folder of its own", other, err)
	}
	ageAll(t, base, time.Hour)
	before, err := os.Stat(base)
	if err != nil {
		t.Fatal(err)
	}
	again, err := c.BuildInfoFile("/repo/web")
	if err != nil || again != first {
		t.Fatalf("the next run: %s, %v; want %s again", again, err, first)
	}
	if after, err := os.Stat(base); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("the next run changed %s: %v", base, err)
	}
}

// A project's first build-info folder removes the folders of others that
// tsc has not written for 30 days, and nothing else; reusing a folder
// removes nothing.
func TestBuildInfoFileRemovesStaleFolders(t *testing.T) {
	c, base := placedCompiler(t)
	stale := filepath.Join(base, strings.Repeat("a", 32))
	recent := filepath.Join(base, strings.Repeat("b", 32))
	foreign := filepath.Join(base, "not-a-project")
	written := filepath.Join(base, strings.Repeat("c", 32))
	writeTree(t, base, map[string]string{
		filepath.Base(stale) + "/tsbuildinfo":   "{}",
		filepath.Base(recent) + "/tsbuildinfo":  "{}",
		filepath.Base(foreign) + "/tsbuildinfo": "{}",
		filepath.Base(written) + "/tsbuildinfo": "{}",
		strings.Repeat("d", 32):                 "a file",
	})
	for _, dir := range []string{stale, foreign, written, filepath.Join(base, strings.Repeat("d", 32))} {
		ageAll(t, dir, 31*24*time.Hour)
	}
	ageAll(t, recent, 29*24*time.Hour)
	now := time.Now()
	if err := os.Chtimes(filepath.Join(written, "tsbuildinfo"), now, now); err != nil {
		t.Fatal(err)
	}
	file, err := c.BuildInfoFile("/repo/web")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("the stale folder was kept")
	}
	for _, kept := range []string{recent, foreign, written, filepath.Join(base, strings.Repeat("d", 32)), filepath.Dir(file)} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s was removed: %v", kept, err)
		}
	}
	writeTree(t, base, map[string]string{filepath.Base(stale) + "/tsbuildinfo": "{}"})
	ageAll(t, stale, 31*24*time.Hour)
	if _, err := c.BuildInfoFile("/repo/web"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); err != nil {
		t.Errorf("reusing a folder removed the stale one: %v", err)
	}
}

// A project's build-info folder that is not a folder, a link among them,
// and a place where none can be made, fail with what went wrong.
func TestBuildInfoFileThatCannotBeKept(t *testing.T) {
	c, base := placedCompiler(t)
	file, err := c.BuildInfoFile("/repo/web")
	if err != nil {
		t.Fatal(err)
	}
	removeFile(t, filepath.Dir(file))
	if err := os.Symlink(t.TempDir(), filepath.Dir(file)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BuildInfoFile("/repo/web"); err == nil || !strings.Contains(err.Error(), filepath.Dir(file)+" is not a folder") {
		t.Fatalf("a linked build-info folder: %v", err)
	}
	removeFile(t, base)
	writeFile(t, base, "a file, not a folder")
	if _, err := c.BuildInfoFile("/repo/web"); err == nil || !strings.HasPrefix(err.Error(), "keep tsc's build-info file: ") {
		t.Fatalf("no folder for the build-info files: %v", err)
	}
}

// pruneStale fails with the folder it cannot read, and says nothing of
// one another run removed first.
func TestPruneStaleErrors(t *testing.T) {
	if err := pruneStale(filepath.Join(t.TempDir(), "missing"), time.Now()); err == nil {
		t.Error("a missing folder was pruned")
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	base := t.TempDir()
	locked := filepath.Join(base, strings.Repeat("e", 32))
	mkdir(t, locked)
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	if err := pruneStale(base, time.Now()); err == nil || !strings.Contains(err.Error(), locked) {
		t.Errorf("a folder that cannot be read: %v", err)
	}
}

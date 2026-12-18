package tsrelease

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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

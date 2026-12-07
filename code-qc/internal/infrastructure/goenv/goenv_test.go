package goenv

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// dirEntries lists dir, failing the test if it cannot.
func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// The location is the go command's own answer, so a `go env -w` setting,
// which lives in the GOENV file with no variable set, counts: with HOME
// read-only and GOCACHE set only in a test-owned GOENV file, the check
// reads that location and finds it writable.
func TestGoCachesReadsTheGoEnvFile(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "go-cache")
	envFile := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(envFile, []byte("GOCACHE="+cache+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := os.Chmod(home, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(home, 0o755) })
	t.Setenv("GOENV", envFile)
	t.Setenv("GOCACHE", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", home)
	env := New(t.TempDir())
	caches, err := env.GoCaches(t.Context())
	if err != nil {
		t.Fatalf("GoCaches: %v", err)
	}
	if caches.Build != cache {
		t.Fatalf("GOCACHE = %q, want %q from the GOENV file", caches.Build, cache)
	}
	if caches.Modules == "" || caches.Path == "" {
		t.Fatalf("caches = %+v, want GOMODCACHE and GOPATH too", caches)
	}
	if err := env.ProbeWritable(caches.Build); err != nil {
		t.Fatalf("ProbeWritable(%s): %v", caches.Build, err)
	}
}

// An environment variable the user set is what go env reports.
func TestGoCachesReadsTheEnvironment(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "set")
	t.Setenv("GOCACHE", cache)
	caches, err := New(t.TempDir()).GoCaches(t.Context())
	if err != nil || caches.Build != cache {
		t.Fatalf("GoCaches = %+v, %v; want GOCACHE %q", caches, err, cache)
	}
}

// go env leaves out each name at its default when GOFLAGS holds -changed;
// a name missing from its output is an error naming it and -changed, never
// an empty location ("GOCACHE is not set").
func TestGoCachesRefusesOutputWithoutANameItAskedFor(t *testing.T) {
	t.Setenv("GOENV", "off")
	t.Setenv("GOCACHE", filepath.Join(t.TempDir(), "set"))
	t.Setenv("GOMODCACHE", "")
	t.Setenv("GOPATH", "")
	t.Setenv("GOFLAGS", "-changed")
	caches, err := New(t.TempDir()).GoCaches(t.Context())
	if err == nil || !strings.Contains(err.Error(), "go env left GOMODCACHE out") || !strings.Contains(err.Error(), "-changed") {
		t.Fatalf("GoCaches = %+v, %v; want an error naming GOMODCACHE and -changed", caches, err)
	}
}

// A go command that cannot run is an error, never a location.
func TestGoCachesFailsWithoutGo(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if caches, err := New(t.TempDir()).GoCaches(t.Context()); err == nil || !strings.Contains(err.Error(), "go env could not run") {
		t.Fatalf("GoCaches = %+v, %v; want an error saying go env could not run", caches, err)
	}
}

// A writable location passes and is left as it was: the probe file is
// removed, and a location that does not exist yet is probed in its
// nearest existing ancestor without being created.
func TestProbeWritableLeavesNothingBehind(t *testing.T) {
	tests := []struct {
		name  string
		probe func(base string) string
	}{
		{"an existing directory", func(base string) string { return base }},
		{"a directory that does not exist yet", func(base string) string { return filepath.Join(base, "a", "b", "go-build") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := t.TempDir()
			if err := New("").ProbeWritable(tt.probe(base)); err != nil {
				t.Fatalf("ProbeWritable: %v", err)
			}
			if left := dirEntries(t, base); len(left) != 0 {
				t.Fatalf("left %q behind in %s", left, base)
			}
		})
	}
}

// A location that cannot be a directory, or is not absolute, is not
// writable.
func TestProbeWritableRefusesWhatCannotBeACache(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, dir, want string
	}{
		{"a file", file, "is not a directory"},
		{"below a file", filepath.Join(file, "go-build"), file},
		{"off", "off", "not an absolute path"},
		{"empty", "", "not an absolute path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := New("").ProbeWritable(tt.dir); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ProbeWritable(%q) = %v, want an error mentioning %q", tt.dir, err, tt.want)
			}
		})
	}
}

// The probe file's name cannot be guessed, so no one can plant it first.
func TestRandomNameIsUnpredictable(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		name := randomName()
		if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(name) || seen[name] {
			t.Fatalf("randomName() = %q, want 128 fresh random bits in hex", name)
		}
		seen[name] = true
	}
}

// go env's output is bounded.
func TestLimitedBuffer(t *testing.T) {
	b := &limitedBuffer{limit: 4}
	if _, err := b.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte("de")); err == nil || !b.exceeded || b.buf.String() != "abc" {
		t.Fatalf("write past the limit: err %v, exceeded %v, kept %q", err, b.exceeded, b.buf.String())
	}
}

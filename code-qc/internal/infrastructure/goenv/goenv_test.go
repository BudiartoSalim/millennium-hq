package goenv

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/boundedio"
	"millennium-code-qc/internal/infrastructure/goenv/fakego"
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

// fakeGoEnv names what the fake go command, the test binary run as go,
// prints as go env's output: one of fakeOutputs.
const fakeGoEnv = "MILLENNIUM_TEST_FAKE_GO_ENV_OUTPUT"

// fakeOutputs are the go env outputs the fake plays.
var fakeOutputs = map[string]string{
	// A JSON object larger than the bound, holding every name asked for.
	"huge": `{"GOCACHE": "/c", "GOMODCACHE": "/m", "GOPATH": "/p", "GOFLAGS": "` + strings.Repeat("-a ", maxOutput) + `"}`,
	// Every name, at exactly the bound.
	"at-the-limit": func() string {
		head := `{"GOCACHE": "/c", "GOMODCACHE": "/m", "GOPATH": "/p", "GOFLAGS": "`
		return head + strings.Repeat("a", maxOutput-len(head)-2) + `"}`
	}(),
}

// TestMain lets the test binary stand in for the go command (see fakego).
func TestMain(m *testing.M) {
	if fakego.Running() {
		if code, ok := fakego.RecordEnvironment(); ok {
			os.Exit(code)
		}
		out, ok := fakeOutputs[os.Getenv(fakeGoEnv)]
		if !ok {
			os.Exit(3)
		}
		_, _ = os.Stdout.WriteString(out)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// go env's output is bounded: past the bound it is an error, never a parse
// of the part that fit; at the bound it is read.
func TestReadRefusesOutputPastTheLimit(t *testing.T) {
	fakego.Install(t)
	t.Setenv(fakeGoEnv, "huge")
	if env, err := Read(t.Context(), t.TempDir(), "GOCACHE"); err == nil || !errors.Is(err, boundedio.ErrLimit) || !strings.Contains(err.Error(), "go env printed more than") {
		t.Fatalf("Read = %q, %v; want the output limit", env, err)
	}
	if caches, err := New(t.TempDir()).GoCaches(t.Context()); err == nil || !errors.Is(err, boundedio.ErrLimit) {
		t.Fatalf("GoCaches = %+v, %v; want the output limit", caches, err)
	}
	t.Setenv(fakeGoEnv, "at-the-limit")
	if caches, err := New(t.TempDir()).GoCaches(t.Context()); err != nil || caches.Build != "/c" || len(caches.Flags.GoEnv) != maxOutput-len(`{"GOCACHE": "/c", "GOMODCACHE": "/m", "GOPATH": "/p", "GOFLAGS": "`)-2 {
		t.Fatalf("GoCaches = %.80v, %v; want the output at the limit read", caches, err)
	}
}

// go env runs with the engine's environment, unchanged.
func TestReadGetsTheEnginesEnvironmentUnchanged(t *testing.T) {
	out := fakego.InstallRecording(t)
	t.Setenv("GOFLAGS", "-tags=user")
	t.Setenv("GOENV", filepath.Join(t.TempDir(), "goenv"))
	_, _ = Read(t.Context(), t.TempDir(), "GOCACHE") // the fake prints nothing
	if got, want := fakego.Recorded(t, out), fakego.WithoutPWD(os.Environ()); !slices.Equal(got, want) {
		t.Fatalf("go env got the environment\n%q\nwant the engine's\n%q", got, want)
	}
}

// GOFLAGS is read from the environment and from go env, which reports the
// environment's value when it is set and the GOENV file's otherwise.
func TestGoCachesReadsGOFLAGS(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(envFile, []byte("GOFLAGS=-trimpath -race\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", envFile)
	tests := []struct {
		name, environment string
		want              domain.GoFlags
	}{
		{"the GOENV file's", "", domain.GoFlags{GoEnv: "-trimpath -race"}},
		{"the environment's", "-mod=vendor -v", domain.GoFlags{Environment: "-mod=vendor -v", GoEnv: "-mod=vendor -v"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GOFLAGS", tt.environment)
			caches, err := New(t.TempDir()).GoCaches(t.Context())
			if err != nil || caches.Flags != tt.want {
				t.Fatalf("GoCaches = %+v, %v; want flags %+v", caches, err, tt.want)
			}
		})
	}
}

// GOFLAGS applies go env's own flags to go env, but with -json on the
// command line -u and -w are refused, so a GOFLAGS holding them, in the
// environment or the GOENV file, cannot change the GOENV file: go env
// fails, the file stays byte-identical, and the environment's GOFLAGS is
// still reported, for the gate to name (SR-25). Real go.
func TestGoEnvCannotWriteTheGOENVFile(t *testing.T) {
	const content = "GOFLAGS=-trimpath\nGOPRIVATE=example.com\n"
	tests := []struct{ name, environment, file string }{
		{"-u in the environment", "-u", content},
		{"-w in the environment", "-w", content},
		{"--w=true in the environment", "--w=true", content},
		{"-u and -w in the environment", "-u -w", content},
		{"-w in the GOENV file", "", "GOFLAGS=-w\nGOPRIVATE=example.com\n"},
		{"-u in the GOENV file", "", "GOFLAGS=-u\nGOPRIVATE=example.com\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envFile := filepath.Join(t.TempDir(), "env")
			if err := os.WriteFile(envFile, []byte(tt.file), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOENV", envFile)
			t.Setenv("GOFLAGS", tt.environment)
			caches, err := New(t.TempDir()).GoCaches(t.Context())
			if err == nil || !strings.Contains(err.Error(), "cannot use -json with -") {
				t.Fatalf("GoCaches = %+v, %v; want go env to refuse", caches, err)
			}
			if caches.Flags.Environment != tt.environment {
				t.Fatalf("GoCaches reported GOFLAGS %q, want the environment's %q", caches.Flags.Environment, tt.environment)
			}
			if data, err := os.ReadFile(envFile); err != nil || string(data) != tt.file {
				t.Fatalf("the GOENV file is %q, %v; want it unchanged, %q", data, err, tt.file)
			}
		})
	}
}

package goenv

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/boundedio"
	"millennium-code-qc/internal/infrastructure/goenv/fakego"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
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
func TestGoSettingsReadsTheGoEnvFile(t *testing.T) {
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
	env := New(t.TempDir(), toolpathtest.Trusted())
	settings, err := env.GoSettings(t.Context())
	caches := settings.Caches
	if err != nil {
		t.Fatalf("GoSettings: %v", err)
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
func TestGoSettingsReadsTheEnvironment(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "set")
	t.Setenv("GOCACHE", cache)
	settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoSettings(t.Context())
	if err != nil || settings.Caches.Build != cache {
		t.Fatalf("GoSettings = %+v, %v; want GOCACHE %q", settings, err, cache)
	}
}

// go env leaves out each name at its default when GOFLAGS holds -changed;
// a name missing from its output is an error naming it and -changed, never
// an empty location ("GOCACHE is not set").
func TestGoSettingsRefusesOutputWithoutANameItAskedFor(t *testing.T) {
	t.Setenv("GOENV", "off")
	t.Setenv("GOCACHE", filepath.Join(t.TempDir(), "set"))
	t.Setenv("GOMODCACHE", "")
	t.Setenv("GOPATH", "")
	t.Setenv("GOFLAGS", "-changed")
	settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoSettings(t.Context())
	if err == nil || !strings.Contains(err.Error(), "go env left GOMODCACHE out") || !strings.Contains(err.Error(), "-changed") {
		t.Fatalf("GoSettings = %+v, %v; want an error naming GOMODCACHE and -changed", settings, err)
	}
}

// A go command that cannot run is an error, never a location.
func TestGoSettingsFailsWithoutGo(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoSettings(t.Context()); err == nil || !strings.Contains(err.Error(), "go env could not run") {
		t.Fatalf("GoSettings = %+v, %v; want an error saying go env could not run", settings, err)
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
			if err := New("", toolpathtest.Trusted()).ProbeWritable(tt.probe(base)); err != nil {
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
			if err := New("", toolpathtest.Trusted()).ProbeWritable(tt.dir); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ProbeWritable(%q) = %v, want an error mentioning %q", tt.dir, err, tt.want)
			}
		})
	}
}

// fakeGoEnv names what the fake go command, the test binary run as go,
// prints as go env's output: one of fakeOutputs.
const fakeGoEnv = "MILLENNIUM_TEST_FAKE_GO_ENV_OUTPUT"

// settingsHead is what GoSettings asks go env for, but the value of
// GOFLAGS, which comes last.
const settingsHead = `{"GOCACHE": "/c", "GOMODCACHE": "/m", "GOPATH": "/p", "GOVERSION": "go1.26.0", "GOSUMDB": "off", "GOPROXY": "direct", "GOFLAGS": "`

// fakeOutputs are the go env outputs the fake plays.
var fakeOutputs = map[string]string{
	// A JSON object larger than the bound, holding every name asked for.
	"huge": settingsHead + strings.Repeat("-a ", maxOutput) + `"}`,
	// Every name, at exactly the bound.
	"at-the-limit": settingsHead + strings.Repeat("a", maxOutput-len(settingsHead)-2) + `"}`,
}

// TestMain lets the test binary stand in for the go command (see fakego).
func TestMain(m *testing.M) {
	if fakego.Running() {
		os.Exit(playGo())
	}
	os.Exit(m.Run())
}

// playGo is the fake go command: it records the environment it got when
// asked to, then answers go env from fakeAnswers or plays one of
// fakeOutputs, and returns its exit status.
func playGo() int {
	code, recorded := fakego.RecordEnvironment()
	if answers := os.Getenv(fakeAnswers); answers != "" {
		return answer(answers, os.Args[1:])
	}
	if recorded {
		return code
	}
	out, ok := fakeOutputs[os.Getenv(fakeGoEnv)]
	if !ok {
		return 3
	}
	_, _ = os.Stdout.WriteString(out)
	return 0
}

// go env's output is bounded: past the bound it is an error, never a parse
// of the part that fit; at the bound it is read.
func TestReadRefusesOutputPastTheLimit(t *testing.T) {
	fakego.Install(t)
	t.Setenv("GOFLAGS", "")
	t.Setenv(fakeGoEnv, "huge")
	if env, err := Read(t.Context(), toolpathtest.Trusted(), t.TempDir(), "GOCACHE"); err == nil || !errors.Is(err, boundedio.ErrLimit) || !strings.Contains(err.Error(), "go env printed more than") {
		t.Fatalf("Read = %q, %v; want the output limit", env, err)
	}
	if settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoSettings(t.Context()); err == nil || !errors.Is(err, boundedio.ErrLimit) {
		t.Fatalf("GoSettings = %+v, %v; want the output limit", settings, err)
	}
	t.Setenv(fakeGoEnv, "at-the-limit")
	settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoSettings(t.Context())
	if err != nil || settings.Caches.Build != "/c" || len(settings.Flags.File) != maxOutput-len(settingsHead)-2 {
		t.Fatalf("GoSettings = %.80v, %v; want the output at the limit read", settings, err)
	}
	if want := (domain.GoTrusted{Version: "go1.26.0", SumDB: "off", Proxy: "direct"}); settings.Trusted != want {
		t.Fatalf("GoSettings reported the trusted go %+v, want %+v", settings.Trusted, want)
	}
}

// go env runs with the engine's environment, unchanged where agents write no
// folder on PATH (see toolpath, and buildtools for one they do), but for
// GOTOOLCHAIN=local, whatever the user set: go.mod's toolchain line starts
// no other go and downloads none.
func TestReadGetsTheEnginesEnvironmentWithGOTOOLCHAINLocal(t *testing.T) {
	_, out := fakego.InstallRecording(t)
	t.Setenv("GOFLAGS", "-tags=user")
	t.Setenv("GOENV", filepath.Join(t.TempDir(), "goenv"))
	t.Setenv("GOTOOLCHAIN", "go1.99.0+auto")
	_, _ = Read(t.Context(), toolpathtest.Trusted(), t.TempDir(), "GOCACHE") // the fake prints nothing
	if got, want := fakego.Recorded(t, out), environWith("GOTOOLCHAIN=local"); !slices.Equal(got, want) {
		t.Fatalf("go env got the environment\n%q\nwant the engine's with GOTOOLCHAIN=local\n%q", got, want)
	}
}

// environWith is the engine's environment, sorted and without PWD, with
// set in place of the variables they name.
func environWith(set ...string) []string {
	want := slices.Clone(set)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.ContainsFunc(set, func(s string) bool { return strings.HasPrefix(s, name+"=") }) {
			want = append(want, kv)
		}
	}
	return fakego.WithoutPWD(want)
}

// The GOENV file's GOFLAGS is read by a go env run with the engine's
// environment but GOFLAGS, empty, and GOTOOLCHAIN=local: the engine's own
// values are the last.
func TestTheGOENVFilesGOFLAGSIsReadWithGOFLAGSUnset(t *testing.T) {
	_, out := fakego.InstallRecording(t)
	t.Setenv("GOFLAGS", "-tags=user")
	t.Setenv("GOENV", filepath.Join(t.TempDir(), "goenv"))
	_, _ = New(t.TempDir(), toolpathtest.Trusted()).GoSettings(t.Context()) // the fake prints nothing
	if got, want := fakego.Recorded(t, out), environWith("GOFLAGS=", "GOTOOLCHAIN=local"); !slices.Equal(got, want) {
		t.Fatalf("go env got the environment\n%q\nwant the engine's with GOFLAGS empty\n%q", got, want)
	}
}

// GOFLAGS is read from the environment and from the GOENV file, also when
// the environment's hides the file's from the go command: unsetting the
// environment's would let the file's apply. Real go.
func TestGoSettingsReadsGOFLAGSInEveryPlace(t *testing.T) {
	tests := []struct {
		name, environment, file string
		want                    domain.GoFlags
	}{
		{"the GOENV file's", "", "GOFLAGS=-trimpath -race\n", domain.GoFlags{File: "-trimpath -race"}},
		{"both", "-mod=vendor -v", "GOFLAGS=-trimpath -race\n", domain.GoFlags{Environment: "-mod=vendor -v", File: "-trimpath -race"}},
		{"the environment's", "-mod=vendor -v", "GOPRIVATE=example.com\n", domain.GoFlags{Environment: "-mod=vendor -v"}},
		{"neither", "", "GOPRIVATE=example.com\n", domain.GoFlags{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envFile := filepath.Join(t.TempDir(), "env")
			if err := os.WriteFile(envFile, []byte(tt.file), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOENV", envFile)
			t.Setenv("GOFLAGS", tt.environment)
			settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoSettings(t.Context())
			if err != nil || settings.Flags != tt.want || settings.Caches.Build == "" {
				t.Fatalf("GoSettings = %+v, %v; want flags %+v and the caches", settings, err, tt.want)
			}
		})
	}
}

// GOFLAGS applies go env's own flags to go env, but with -json on the
// command line -u and -w are refused, so a GOFLAGS holding them, in the
// environment or the GOENV file, cannot change the GOENV file: go env
// fails, the file stays byte-identical, and the environment's GOFLAGS is
// still reported, for the gate to name (SR-25). This holds for the go env
// that reads the GOENV file's GOFLAGS with the environment's unset too.
// Real go.
func TestGoEnvCannotWriteTheGOENVFile(t *testing.T) {
	const content = "GOFLAGS=-trimpath\nGOPRIVATE=example.com\n"
	tests := []struct{ name, environment, file string }{
		{"-u in the environment", "-u", content},
		{"-w in the environment", "-w", content},
		{"--w=true in the environment", "--w=true", content},
		{"-u and -w in the environment", "-u -w", content},
		{"-w in the GOENV file", "", "GOFLAGS=-w\nGOPRIVATE=example.com\n"},
		{"-u in the GOENV file", "", "GOFLAGS=-u\nGOPRIVATE=example.com\n"},
		{"-w in the GOENV file, hidden by the environment", "-trimpath", "GOFLAGS=-w\nGOPRIVATE=example.com\n"},
		{"-w in both", "-w", "GOFLAGS=-w\nGOPRIVATE=example.com\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envFile := filepath.Join(t.TempDir(), "env")
			if err := os.WriteFile(envFile, []byte(tt.file), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOENV", envFile)
			t.Setenv("GOFLAGS", tt.environment)
			settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoSettings(t.Context())
			if err == nil || !strings.Contains(err.Error(), "cannot use -json with -") {
				t.Fatalf("GoSettings = %+v, %v; want go env to refuse", settings, err)
			}
			if settings.Flags.Environment != tt.environment {
				t.Fatalf("GoSettings reported GOFLAGS %q, want the environment's %q", settings.Flags.Environment, tt.environment)
			}
			if data, err := os.ReadFile(envFile); err != nil || string(data) != tt.file {
				t.Fatalf("the GOENV file is %q, %v; want it unchanged, %q", data, err, tt.file)
			}
		})
	}
}

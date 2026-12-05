package testrunner

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// fakeGoEnvOut names the file the test binary, run as a fake go command,
// writes the environment it got to.
const fakeGoEnvOut = "MILLENNIUM_TEST_FAKE_GO_ENV"

// TestMain lets the test binary stand in for the go command: run under the
// name go with fakeGoEnvOut set, it writes the environment it was given
// there and exits.
func TestMain(m *testing.M) {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if out := os.Getenv(fakeGoEnvOut); out != "" && name == "go" {
		if err := os.WriteFile(out, []byte(strings.Join(os.Environ(), "\x00")), 0o600); err != nil {
			os.Exit(3)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeGo puts a copy of the test binary first on PATH as go, and returns
// the file it writes its environment to.
func fakeGo(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := "go"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	src, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "env")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(fakeGoEnvOut, out)
	return out
}

// withoutPWD is env, sorted, without PWD, which exec sets to the directory
// a command runs in and is no Go variable.
func withoutPWD(env []string) []string {
	env = slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, "PWD=") })
	slices.Sort(env)
	return env
}

// The engine never sets, overrides or appends a variable: with GOCACHE,
// GOFLAGS and GOENV set by the user, go test gets an environment equal to
// the engine's.
func TestGoTestGetsTheEnginesEnvironmentUnchanged(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n"})
	out := fakeGo(t)
	t.Setenv("GOCACHE", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("GOFLAGS", "-tags=user")
	t.Setenv("GOENV", filepath.Join(t.TempDir(), "goenv"))
	_, _ = New(root, nil).GoTest(t.Context(), "") // the fake writes no coverage profile
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("the fake go did not run: %v", err)
	}
	got, want := withoutPWD(strings.Split(string(data), "\x00")), withoutPWD(os.Environ())
	if !slices.Equal(got, want) {
		t.Fatalf("go test got the environment\n%q\nwant the engine's\n%q", got, want)
	}
}

// The user's GOFLAGS reach go test: a build tag selects a failing test.
func TestGoTestHonoursGOFLAGS(t *testing.T) {
	root := repoWith(t, map[string]string{
		"go.mod":      "module m\n\ngo 1.25\n",
		"lib.go":      "package m\n\nfunc F() int { return 1 }\n",
		"lib_test.go": "//go:build user\n\npackage m\n\nimport \"testing\"\n\nfunc TestTagged(t *testing.T) { t.Fatal(\"the user's tag applies\") }\n",
	})
	t.Setenv("GOFLAGS", "-tags=user")
	result, err := New(root, nil).GoTest(t.Context(), "")
	if err != nil || !result.Failed || !strings.Contains(result.Summary, "TestTagged") {
		t.Fatalf("GoTest = %+v, %v; want TestTagged, which the user's tag selects, to fail", result, err)
	}
}

// A failing suite's summary names the go command's own errors, which say
// why a package's setup failed.
func TestGoSummary(t *testing.T) {
	tests := []struct {
		name, out string
		code      int
		want      string
	}{
		{"passed", "ok  \tm\t0.1s\n", 0, "all tests passed"},
		{"a failing test", "--- FAIL: TestX (0.00s)\nFAIL\tm\t0.1s\n", 1, "--- FAIL: TestX (0.00s); FAIL\tm\t0.1s"},
		{"a setup failure", "go: downloading x v1\ngo: writing go.mod cache: mkdir /c: permission denied\n# m\nm.go:3:8: mkdir /c: permission denied\nFAIL\tm [setup failed]\nFAIL\n", 1,
			"go: downloading x v1; go: writing go.mod cache: mkdir /c: permission denied; FAIL\tm [setup failed]; FAIL"},
		{"nothing recognisable", "boom\n", 2, "boom"},
	}
	for _, tt := range tests {
		if got := goSummary(tt.out, tt.code); got != tt.want {
			t.Errorf("%s: goSummary = %q, want %q", tt.name, got, tt.want)
		}
	}
}

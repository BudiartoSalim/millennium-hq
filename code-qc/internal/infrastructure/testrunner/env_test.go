package testrunner

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/goenv/fakego"
)

// TestMain lets the test binary stand in for the go command (see fakego):
// it records the environment it was given, or plays a suite that leaves a
// report (see playReport).
func TestMain(m *testing.M) {
	if fakego.Running() {
		if code, ok := fakego.RecordEnvironment(); ok {
			os.Exit(code)
		}
		os.Exit(playReport())
	}
	os.Exit(m.Run())
}

// go test runs the go command of the toolchain pinned in the module, by
// its absolute path, with the engine's environment, the user's PATH and Go
// variables included, and only GOTOOLCHAIN=local and that toolchain's
// GOROOT added: what the user set reaches it, and it switches to no other
// toolchain (SR-11e).
func TestGoTestRunsThePinnedGoWithTheEnginesEnvironment(t *testing.T) {
	root := repoWith(t, map[string]string{"svc/go.mod": "module m\n\ngo 1.25\n"})
	toolchain, out := fakego.InstallRecording(t)
	t.Setenv("GOCACHE", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("GOFLAGS", "-tags=user")
	t.Setenv("GOENV", filepath.Join(t.TempDir(), "goenv"))
	t.Setenv("GOTOOLCHAIN", "go1.99.0+auto")
	t.Setenv("GOROOT", filepath.Join(t.TempDir(), "another-goroot"))
	pinned := &fakego.Pinned{Toolchain: toolchain}
	_, _ = New(root, nil, pinned).GoTest(t.Context(), "svc", fakego.Run(t)) // the fake writes no coverage profile
	if want := []string{filepath.Join(root, "svc")}; !slices.Equal(pinned.Asked, want) {
		t.Fatalf("asked for the toolchain of %q, want %q", pinned.Asked, want)
	}
	if got := fakego.RecordedArgv0(t, out); got != toolchain.Command {
		t.Errorf("go test ran %q, want the pinned toolchain's go, %q", got, toolchain.Command)
	}
	if got, want := fakego.Recorded(t, out), pinnedEnviron(toolchain); !slices.Equal(got, want) {
		t.Fatalf("go test got the environment\n%q\nwant the engine's, pinned\n%q", got, want)
	}
}

// pinnedEnviron is the engine's environment, sorted and without PWD, with
// GOTOOLCHAIN=local and toolchain's GOROOT in place of the engine's.
func pinnedEnviron(toolchain domain.GoToolchain) []string {
	want := []string{"GOTOOLCHAIN=local", "GOROOT=" + toolchain.Root}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GOTOOLCHAIN=") && !strings.HasPrefix(kv, "GOROOT=") {
			want = append(want, kv)
		}
	}
	return fakego.WithoutPWD(want)
}

// go test does not run without a pinned toolchain: when the pick refused
// the folder, its error is go test's, and no go runs.
func TestGoTestDoesNotRunWithoutAPinnedToolchain(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n"})
	toolchain, out := fakego.InstallRecording(t)
	refused := errors.New("no verified go1.99.0")
	for _, runner := range []*Runner{New(root, nil, nil), New(root, nil, &fakego.Pinned{Toolchain: toolchain, Err: refused})} {
		if _, err := runner.GoTest(t.Context(), "", fakego.Run(t)); err == nil || runner.toolchains != nil && !errors.Is(err, refused) {
			t.Errorf("GoTest: %v; want the pick's error, or one without a pick", err)
		}
	}
	if _, err := os.Stat(out); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a go ran: %v", err)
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
	result, err := goRunner(t, root).GoTest(t.Context(), "", trustedRun(t, root))
	if err != nil || !result.Failed || !strings.Contains(result.Summary, "TestTagged") {
		t.Fatalf("GoTest = %+v, %v; want TestTagged, which the user's tag selects, to fail", result, err)
	}
}

// Fail closed: a failing test fails the suite whatever GOFLAGS says. With
// -json go test would print JSON, and with -n, -c or -list it would run no
// test and exit 0, unless the command line turns them off.
func TestGoTestRunsTheTestsWhateverGOFLAGSSays(t *testing.T) {
	root := repoWith(t, map[string]string{
		"go.mod":      "module m\n\ngo 1.25\n",
		"lib.go":      "package m\n\nfunc F() int { return 1 }\n",
		"lib_test.go": "package m\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { t.Fatal(\"F ran\") }\n",
	})
	for _, goflags := range []string{"-json", "-n", "-c", "-list=.", "-json -n=true -c=true -list=TestF"} {
		t.Run(goflags, func(t *testing.T) {
			t.Setenv("GOFLAGS", goflags)
			result, err := goRunner(t, root).GoTest(t.Context(), "", trustedRun(t, root))
			if err != nil || !result.Failed || !strings.HasPrefix(result.Summary, "--- FAIL: TestF") {
				t.Fatalf("GoTest = %+v, %v; want TestF to run and fail with GOFLAGS=%s, and the summary to start with it", result, err, goflags)
			}
		})
	}
}

// setupFailure is go1.26.10's go test output for a module whose package a
// imports a module it cannot download into a read-only GOMODCACHE, and
// whose package b does not compile (the temporary directory shortened).
const setupFailure = `go: downloading example.com/dep v1.0.0
# example.com/m/a
a/a.go:3:8: mkdir /tmp/x/mod/cache: permission denied
FAIL	example.com/m/a [setup failed]
# example.com/m/b
b/b.go:3:174: cannot use "x" (untyped string constant) as int value in return statement
# example.com/m/b [example.com/m/b.test]
b/b.go:3:174: cannot use "x" (untyped string constant) as int value in return statement
FAIL	example.com/m/b [build failed]
FAIL
`

// A failing suite's summary names the failing tests and packages, the go
// command's own errors, and why a package's setup failed: the lines under
// its header, at most five of them.
func TestGoSummary(t *testing.T) {
	sixErrors := "# example.com/m/a\na.go:1:1: e1\na.go:2:1: e2\na.go:3:1: e3\na.go:4:1: e4\na.go:5:1: e5\na.go:6:1: e6\nFAIL\texample.com/m/a [setup failed]\n"
	tests := []struct {
		name, out string
		code      int
		want      string
	}{
		{"passed", "ok  \tm\t0.1s\n", 0, "all tests passed"},
		{"a failing test", "--- FAIL: TestX (0.00s)\nFAIL\tm\t0.1s\n", 1, "--- FAIL: TestX (0.00s); FAIL\tm\t0.1s"},
		{"a setup failure beside a build failure", setupFailure, 1,
			"go: downloading example.com/dep v1.0.0; a/a.go:3:8: mkdir /tmp/x/mod/cache: permission denied; FAIL\texample.com/m/a [setup failed]; FAIL\texample.com/m/b [build failed]; FAIL"},
		{"a setup failure with many errors", sixErrors, 1, "a.go:1:1: e1; a.go:2:1: e2; a.go:3:1: e3; a.go:4:1: e4; a.go:5:1: e5; FAIL\texample.com/m/a [setup failed]"},
		{"a setup failure without a header", "FAIL\texample.com/m/a [setup failed]\n", 1, "FAIL\texample.com/m/a [setup failed]"},
		{"nothing recognisable", "boom\n", 2, "boom"},
	}
	for _, tt := range tests {
		if got := goSummary(tt.out, tt.code); got != tt.want {
			t.Errorf("%s: goSummary = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// The GOFLAGS the engine allows (domain.GoFlags) are flags the go command
// reads as the engine does: with each, in its "-" and "--" form, go test
// still runs the tests, which fail as written, and writes the coverage
// profile (with -count, -timeout and the rest set by GOFLAGS, not only the
// command line). -a=true rebuilds the standard library, so -a=false stands
// for it.
func TestGoTestRunsWithEveryAllowedGOFLAGS(t *testing.T) {
	root := repoWith(t, map[string]string{
		"go.mod":      "module m\n\ngo 1.25\n",
		"lib.go":      "package m\n\nfunc F() int { return 1 }\n",
		"lib_test.go": "package m\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { F(); t.Fatal(\"F ran\") }\n",
	})
	allowed := []string{"-mod=readonly", "-mod=vendor", "-tags=a,b.c_1", "-trimpath", "-trimpath=false", "-buildvcs=false",
		"-buildvcs=auto", "-modcacherw", "-count=2", "-p=2", "-a=false", "-timeout=1m30s"}
	for _, word := range allowed {
		allowed = append(allowed, "-"+word)
	}
	for _, goflags := range allowed {
		if problems := (domain.GoFlags{Environment: goflags}).Problems(); len(problems) != 0 {
			t.Fatalf("GOFLAGS=%s is refused: %q", goflags, problems)
		}
		t.Run(goflags, func(t *testing.T) {
			t.Setenv("GOFLAGS", goflags)
			result, err := goRunner(t, root).GoTest(t.Context(), "", trustedRun(t, root))
			if err != nil || !result.Failed || !strings.HasPrefix(result.Summary, "--- FAIL: TestF") || len(result.Coverage) == 0 {
				t.Fatalf("GoTest = %+v, %v; want TestF to run and fail, with coverage, under GOFLAGS=%s", result, err, goflags)
			}
		})
	}
}

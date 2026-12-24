package buildtools

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/boundedio"
	"millennium-code-qc/internal/infrastructure/goenv/fakego"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
	"millennium-code-qc/internal/infrastructure/tsrelease/tsreleasetest"
)

const (
	// fakeGoVet names the go vet the test binary, run as a fake go
	// command, plays: one of fakeVets.
	fakeGoVet = "MILLENNIUM_TEST_FAKE_GO_VET"
	// fakeGoHuge makes the fake print more than any parsed output may hold.
	fakeGoHuge = "MILLENNIUM_TEST_FAKE_GO_HUGE"
)

// vetIssue is a line of go vet's output, as Go 1.26 prints it.
const vetIssue = "v.go:5:24: fmt.Printf format %d has arg \"x\" of wrong type string\n"

// fakeVet is what a fake go vet prints to stderr and its exit status, with
// -fix=false on its command line and without.
type fakeVet struct {
	fixOff, plain         string
	fixOffCode, plainCode int
}

// fakeVets are the go vets the fake plays.
var fakeVets = map[string]fakeVet{
	// A go vet older than Go 1.26 refuses -fix=false before reading any
	// package, as Go's flag package words it, and reports the issue
	// without it.
	"go1.25": {fixOff: "flag provided but not defined: -fix\nusage: go vet [build flags] [-vettool prog] [vet flags] [packages]\n", fixOffCode: 2, plain: vetIssue, plainCode: 1},
	// A Go 1.26 go vet that reports an issue followed by a line reading
	// like the refusal (what a repository makes the go command print is
	// the repository's to choose), and that prints nothing without
	// -fix=false, as with -fix in GOFLAGS.
	"quoting": {fixOff: vetIssue + "flag provided but not defined: -fix\n", fixOffCode: 1},
}

// TestMain lets the test binary stand in for the go command (see
// fakego): it records the environment it was given, or plays a go vet.
// Otherwise it runs the tests, with the TypeScript copies they make in a
// folder of their own.
func TestMain(m *testing.M) {
	if fakego.Running() {
		os.Exit(playGo())
	}
	os.Exit(tsreleasetest.Run(m))
}

// playGo is the fake go command, and returns its exit status.
func playGo() int {
	if code, ok := fakego.RecordEnvironment(); ok {
		return code
	}
	if os.Getenv(fakeGoHuge) == "1" {
		_, _ = os.Stdout.WriteString(`{"GOFLAGS": "` + strings.Repeat("-a ", 1<<20) + `"}`)
		return 0
	}
	vet, ok := fakeVets[os.Getenv(fakeGoVet)]
	if !ok {
		return 3
	}
	stderr, code := vet.plain, vet.plainCode
	if slices.Contains(os.Args, "-fix=false") {
		stderr, code = vet.fixOff, vet.fixOffCode
	}
	_, _ = os.Stderr.WriteString(stderr)
	return code
}

// go vet runs the go command of the toolchain pinned in the module, by its
// absolute path, with the environment of a trusted tool, the engine's but
// for the PATH folders agents can write, and GOTOOLCHAIN=local and that
// toolchain's GOROOT added; go env runs the trusted go with
// GOTOOLCHAIN=local added. Every other variable the user set, GOCACHE,
// GOFLAGS and GOENV included, reaches both unchanged (SR-3, SR-11e).
func TestGoToolsGetEveryVariableButPathAndToolchain(t *testing.T) {
	root := repoWith(t, map[string]string{"svc/go.mod": "module m\n\ngo 1.25\n"})
	for _, tt := range []struct {
		name   string
		pinned bool
		run    func(tools *Tools) error
	}{
		{"go vet", true, func(tools *Tools) error { _, err := tools.GoVet(t.Context(), "svc", fakego.Run(t)); return err }},
		{"go env", false, func(tools *Tools) error { _, err := tools.GoEnv(t.Context(), "svc"); return err }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			trusted, out := fakego.InstallRecording(t)
			toolchain := fakego.Toolchain(t)
			t.Setenv("GOCACHE", filepath.Join(t.TempDir(), "cache"))
			t.Setenv("GOFLAGS", "-tags=user")
			t.Setenv("GOENV", filepath.Join(t.TempDir(), "goenv"))
			t.Setenv("GOTOOLCHAIN", "go1.99.0+auto")
			bin := filepath.Join(root, "node_modules", ".bin")
			toolpathtest.FirstOnPath(t, bin)
			pinned := &fakego.Pinned{Toolchain: toolchain}
			_ = tt.run(newToolsPinning(t, root, toolpathtest.Trusted(root), pinned)) // the fake prints nothing a tool would
			added := []string{"GOTOOLCHAIN=local"}
			wantArgv0, wantAsked := trusted.Command, []string(nil)
			if tt.pinned {
				added, wantArgv0, wantAsked = append(added, "GOROOT="+toolchain.Root), toolchain.Command, []string{filepath.Join(root, "svc")}
			}
			if got := fakego.RecordedArgv0(t, out); got != wantArgv0 || !slices.Equal(pinned.Asked, wantAsked) {
				t.Errorf("%s ran %q, asked for the toolchains of %q; want %q and %q", tt.name, got, pinned.Asked, wantArgv0, wantAsked)
			}
			if got, want := fakego.Recorded(t, out), userEnviron(t, bin, added...); !slices.Equal(got, want) {
				t.Fatalf("%s got the environment\n%q\nwant the engine's without %s on PATH, with %q\n%q", tt.name, got, bin, added, want)
			}
		})
	}
}

// go vet does not run without a pinned toolchain: when the pick refused
// the module, its error is go vet's, and no go runs.
func TestGoVetDoesNotRunWithoutAPinnedToolchain(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n"})
	toolchain, out := fakego.InstallRecording(t)
	refused := errors.New("no verified go1.99.0")
	pinned := &fakego.Pinned{Toolchain: toolchain, Err: refused}
	run := fakego.Run(t)
	if _, err := newToolsPinning(t, root, toolpathtest.Trusted(), pinned).GoVet(t.Context(), "", run); !errors.Is(err, refused) || len(pinned.Runs) != 1 || pinned.Runs[0] != run {
		t.Errorf("GoVet: %v, picking with %+v; want the pick's error, picked with the run given", err, pinned.Runs)
	}
	if _, err := New(root, toolpathtest.Trusted(), nil, nil).GoVet(t.Context(), "", run); err == nil || !strings.Contains(err.Error(), "no Go toolchain was pinned") {
		t.Errorf("GoVet without toolchains: %v; want it refused", err)
	}
	if _, err := os.Stat(out); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a go ran: %v", err)
	}
}

// The user's GOFLAGS reach go vet (a build tag selects the file with the
// problem), while -mod=readonly on the command line still wins over a
// GOFLAGS -mod=mod, so go vet never changes go.mod.
func TestGoVetHonoursGOFLAGSButNeverChangesGoMod(t *testing.T) {
	t.Setenv("GOFLAGS", "-tags=user -mod=mod")
	tagged := repoWith(t, map[string]string{
		"go.mod":    "module m\n\ngo 1.25\n",
		"tagged.go": "//go:build user\n\npackage m\n\nimport \"fmt\"\n\nfunc V() { fmt.Printf(\"%d\", \"x\") }\n",
	})
	issues, err := newTools(t, tagged, toolpathtest.Trusted()).GoVet(t.Context(), "", trustedRun(t, tagged, toolpathtest.Trusted()))
	if err != nil || !slices.ContainsFunc(issues, func(i domain.LintIssue) bool { return i.File == "tagged.go" && strings.Contains(i.Message, "Printf") }) {
		t.Fatalf("issues = %+v, %v; want the Printf problem of the file the user's tag selects", issues, err)
	}
	// With -mod=mod, go would add the missing requirement to go.mod.
	goMod := "module m\n\ngo 1.25\n\nreplace example.com/dep => ./dep\n"
	unrequired := repoWith(t, map[string]string{
		"go.mod":       goMod,
		"dep/go.mod":   "module example.com/dep\n\ngo 1.25\n",
		"dep/dep.go":   "package dep\n\nfunc F() {}\n",
		"uses/uses.go": "package uses\n\nimport \"example.com/dep\"\n\nfunc G() { dep.F() }\n",
	})
	if issues, err := newTools(t, unrequired, toolpathtest.Trusted()).GoVet(t.Context(), "", trustedRun(t, unrequired, toolpathtest.Trusted())); err != nil || len(issues) == 0 {
		t.Fatalf("GoVet = %+v, %v; want the missing requirement reported", issues, err)
	}
	data, err := os.ReadFile(filepath.Join(unrequired, "go.mod"))
	if err != nil || string(data) != goMod {
		t.Fatalf("go.mod = %q, %v; want it unchanged", data, err)
	}
}

// go env's output is parsed, so past its bound it is an error, never a
// parse of the part that fit.
func TestGoEnvRefusesOutputPastTheLimit(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n"})
	fakego.Install(t)
	t.Setenv(fakeGoHuge, "1")
	if env, err := newTools(t, root, toolpathtest.Trusted()).GoEnv(t.Context(), ""); err == nil || !errors.Is(err, boundedio.ErrLimit) {
		t.Fatalf("GoEnv = %.80v, %v; want the output limit", env, err)
	}
}

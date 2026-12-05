package buildtools

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

const (
	// fakeGoEnvOut names the file the test binary, run as a fake go
	// command, writes the environment it got to.
	fakeGoEnvOut = "MILLENNIUM_TEST_FAKE_GO_ENV"
	// fakeGoVet names the go vet the test binary, run as a fake go
	// command, plays: one of fakeVets.
	fakeGoVet = "MILLENNIUM_TEST_FAKE_GO_VET"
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

// TestMain lets the test binary stand in for the go command: run under the
// name go with fakeGoEnvOut set, it writes the environment it was given
// there and exits; with fakeGoVet set, it plays that go vet.
func TestMain(m *testing.M) {
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "go" {
		os.Exit(playGo())
	}
	os.Exit(m.Run())
}

// playGo is the fake go command, and returns its exit status.
func playGo() int {
	if out := os.Getenv(fakeGoEnvOut); out != "" {
		if err := os.WriteFile(out, []byte(strings.Join(os.Environ(), "\x00")), 0o600); err != nil {
			return 3
		}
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

// fakeGo puts a copy of the test binary first on PATH as go, and returns
// the file it writes its environment to.
func fakeGo(t *testing.T) string {
	t.Helper()
	installFakeGo(t)
	out := filepath.Join(t.TempDir(), "env")
	t.Setenv(fakeGoEnvOut, out)
	return out
}

// installFakeGo puts a copy of the test binary first on PATH as go.
func installFakeGo(t *testing.T) {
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
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// withoutPWD is env, sorted, without PWD, which exec sets to the directory
// a command runs in and is no Go variable.
func withoutPWD(env []string) []string {
	env = slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, "PWD=") })
	slices.Sort(env)
	return env
}

// The engine never sets, overrides or appends a variable: with GOCACHE,
// GOFLAGS and GOENV set by the user, go vet and go env get an environment
// equal to the engine's.
func TestGoToolsGetTheEnginesEnvironmentUnchanged(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n"})
	tools := New(root, "")
	for _, tt := range []struct {
		name string
		run  func() error
	}{
		{"go vet", func() error { _, err := tools.GoVet(t.Context(), ""); return err }},
		{"go env", func() error { _, err := tools.GoEnv(t.Context(), ""); return err }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out := fakeGo(t)
			t.Setenv("GOCACHE", filepath.Join(t.TempDir(), "cache"))
			t.Setenv("GOFLAGS", "-tags=user")
			t.Setenv("GOENV", filepath.Join(t.TempDir(), "goenv"))
			_ = tt.run() // the fake prints nothing a tool would
			data, err := os.ReadFile(out)
			if err != nil {
				t.Fatalf("the fake go did not run: %v", err)
			}
			got, want := withoutPWD(strings.Split(string(data), "\x00")), withoutPWD(os.Environ())
			if !slices.Equal(got, want) {
				t.Fatalf("%s got the environment\n%q\nwant the engine's\n%q", tt.name, got, want)
			}
		})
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
	issues, err := New(tagged, "").GoVet(t.Context(), "")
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
	if issues, err := New(unrequired, "").GoVet(t.Context(), ""); err != nil || len(issues) == 0 {
		t.Fatalf("GoVet = %+v, %v; want the missing requirement reported", issues, err)
	}
	data, err := os.ReadFile(filepath.Join(unrequired, "go.mod"))
	if err != nil || string(data) != goMod {
		t.Fatalf("go.mod = %q, %v; want it unchanged", data, err)
	}
}

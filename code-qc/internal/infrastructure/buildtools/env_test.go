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

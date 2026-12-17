package buildtools

import (
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/goenv/fakego"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// Fail closed: a vet issue blocks whatever GOFLAGS the environment carries.
// Since the engine stopped replacing GOFLAGS, a `go env -w GOFLAGS=-json`
// (or GOFLAGS=-json in the environment) would make go vet print its issues
// as JSON and exit 0, -n would make it print commands and run none, and
// -fix would make it apply fixes and print nothing: each read as a clean
// module unless the command line turns it off. Each module is new to the
// build cache: go vet -n replays a cached result.
func TestGoVetReportsIssuesWhateverGOFLAGSSays(t *testing.T) {
	for _, goflags := range []string{"-json", "-n", "-fix", "-json=true -n=true -fix=true"} {
		t.Run(goflags, func(t *testing.T) {
			root := repoWith(t, map[string]string{
				"go.mod": "module m\n\ngo 1.22\n",
				"v.go":   "package m\n\nimport \"fmt\"\n\n// F is vetted with GOFLAGS=" + goflags + " in " + t.TempDir() + ".\nfunc F() { fmt.Printf(\"%d\", \"x\") }\n",
			})
			t.Setenv("GOFLAGS", goflags)
			issues, err := newTools(t, root, toolpathtest.Trusted()).GoVet(t.Context(), "", trustedRun(t, root, toolpathtest.Trusted()))
			if err != nil || !slices.ContainsFunc(issues, func(i domain.LintIssue) bool { return i.File == "v.go" && strings.Contains(i.Message, "Printf") }) {
				t.Fatalf("GoVet = %+v, %v; want the printf issue of v.go: GOFLAGS=%s hid it", issues, err, goflags)
			}
		})
	}
}

// A go vet older than Go 1.26 refuses -fix=false, and cannot take -fix from
// GOFLAGS either, so it runs again without it and its issues still count;
// the refusal's words anywhere but at the start of go vet's output are not
// the refusal, and go vet does not run again.
func TestGoVetWithoutFix(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.22\n"})
	for _, vet := range []string{"go1.25", "quoting"} {
		t.Run(vet, func(t *testing.T) {
			toolchain := fakego.Install(t)
			t.Setenv(fakeGoVet, vet)
			issues, err := newToolsPinning(t, root, toolpathtest.Trusted(), &fakego.Pinned{Toolchain: toolchain}).GoVet(t.Context(), "", fakego.Run(t))
			if err != nil || len(issues) != 1 || issues[0].File != "v.go" || issues[0].Line != 5 {
				t.Fatalf("GoVet = %+v, %v; want the issue of v.go:5", issues, err)
			}
		})
	}
}

// go env leaves out each name at its default when GOFLAGS holds -changed;
// a name missing from its output is an error, never an empty setting.
func TestGoEnvRefusesOutputWithoutANameItAskedFor(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.22\n"})
	t.Setenv("GOFLAGS", "-changed")
	env, err := newTools(t, root, toolpathtest.Trusted()).GoEnv(t.Context(), "")
	if err == nil || !strings.Contains(err.Error(), "GOSUMDB") || !strings.Contains(err.Error(), "-changed") {
		t.Fatalf("GoEnv = %v, %v; want an error naming GOSUMDB and -changed", env, err)
	}
}

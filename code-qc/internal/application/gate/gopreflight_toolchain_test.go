package gate

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// twoGoModules runs the build and the full-tier tests gates, sharing one
// check over env, on a file of each of two Go modules and a TypeScript
// file, and returns their findings, the TypeScript component's missing
// recipe aside, and the tools and runner they used.
func twoGoModules(t *testing.T, env *fakeGoEnv) ([]domain.Finding, *fakeBuildTools, *fakeRunner) {
	t.Helper()
	tools, runner := &fakeBuildTools{}, &fakeRunner{}
	check := NewGoPreflight(env)
	finder := fakeFinder{"services/game/api": "go.mod", "services/chat/api": "go.mod", "web": "tsconfig.json"}
	in := port.GateInput{Config: buildConfig(t, false), Tier: domain.TierFull, Changes: domain.ChangeSet{Files: []domain.ChangedFile{
		modified("services/game/api/a.go"), modified("services/chat/api/b.go"), modified("web/src/a.ts"),
	}}}
	var findings []domain.Finding
	for _, g := range []port.Gate{NewBuild(tools, finder, check), NewTests(nil, &fakeSource{}, runner, finder, &fakeForeign{}, check)} {
		got, err := g.Run(t.Context(), in)
		if err != nil {
			t.Fatalf("%s: %v", g.Name(), err)
		}
		findings = append(findings, slices.DeleteFunc(got, func(f domain.Finding) bool { return f.Rule == "tests-unconfigured" })...)
	}
	return findings, tools, runner
}

// What refuses the trusted go holds for every folder, so it is reported
// once per gate under go-toolchain, however many modules changed, and no
// Go tool runs; the other languages' tools still do (MR-1, SR-11a). A go
// env that cannot be read is tool-failed, once per gate as well.
func TestARefusedTrustedGoIsReportedOncePerGate(t *testing.T) {
	old := domain.GoTrusted{Version: "go1.22.12"}
	devel := domain.GoTrusted{Version: "devel go1.27-abc"}
	tests := []struct {
		name string
		env  *fakeGoEnv
		rule string
		want []string
	}{
		{"a go older than 1.23", &fakeGoEnv{trusted: &old}, "go-toolchain", []string{"is go1.22.12, older than go1.23"}},
		{"a devel go", &fakeGoEnv{trusted: &devel}, "go-toolchain", []string{`reports GOVERSION "devel go1.27-abc", which is not a Go release name`}},
		{"a relative module cache", &fakeGoEnv{caches: domain.GoCaches{Modules: "mod"}, origin: domain.GoModCacheEnvironment},
			"go-toolchain", []string{`GOMODCACHE, is "mod" (set in the environment), and it is not an absolute path`}},
		{"a module cache agents can write", &fakeGoEnv{caches: domain.GoCaches{Modules: "/repo/gopath/pkg/mod"}, agents: []string{"/repo"}, origin: domain.GoModCacheGoEnvFileGoPath},
			"go-toolchain", []string{`GOMODCACHE, is "/repo/gopath/pkg/mod" (GOPATH's pkg/mod, GOPATH set in the GOENV file (go env -w))`, "leads through /repo", "or go env -u GOPATH"}},
		{"a module cache set nobody can tell where", &fakeGoEnv{caches: domain.GoCaches{Modules: "/repo/mod"}, agents: []string{"/repo"}, originErr: errors.New("go env could not run")},
			"go-toolchain", []string{`GOMODCACHE, is "/repo/mod", and it lies in`, "where it was set cannot be told: go env could not run"}},
		{"an older GOTOOLCHAIN in the GOENV file", &fakeGoEnv{toolchain: "go1.22.0+auto"}, "go-toolchain", []string{`sets GOTOOLCHAIN to "go1.22.0+auto"`, "run: GOTOOLCHAIN=local go env -u GOTOOLCHAIN"}},
		{"a GOTOOLCHAIN go env cannot read", &fakeGoEnv{toolchainErr: errors.New("go env could not run: exit status 1")}, "tool-failed", []string{"go env, asked for the GOENV file's GOTOOLCHAIN: go env could not run: exit status 1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.env.caches.Build = "/cache/go-build"
			findings, tools, runner := twoGoModules(t, tt.env)
			if want := []string{"tsc web"}; !slices.Equal(tools.calls, want) || len(runner.calls) != 0 {
				t.Fatalf("build tools ran %q, tests %q; want only tsc: no Go tool may run", tools.calls, runner.calls)
			}
			assertOnePerGate(t, findings, tt.rule, tt.want...)
		})
	}
}

// assertOnePerGate fails unless findings are one finding of rule in the
// build gate and one in the tests gate, each holding every want.
func assertOnePerGate(t *testing.T, findings []domain.Finding, rule string, wants ...string) {
	t.Helper()
	if len(findings) != 2 || findings[0].Gate != "build" || findings[1].Gate != "tests" {
		t.Fatalf("findings = %+v, want one per gate", findings)
	}
	for _, f := range findings {
		if f.Rule != rule {
			t.Fatalf("finding %+v, want rule %s", f, rule)
		}
		assertHolds(t, f.Message, wants...)
	}
}

// The checks of the trusted go run in the order each needs: its version
// first, since the GOENV file's GOTOOLCHAIN is read by telling go the
// version it is; then the module cache; then that GOTOOLCHAIN (SR-11a).
func TestTheTrustedGoIsCheckedInOrder(t *testing.T) {
	old := domain.GoTrusted{Version: "go1.22.12"}
	for _, tt := range []struct {
		name        string
		env         *fakeGoEnv
		wantChecked []string
		wantAsked   []string
	}{
		{"a go too old", &fakeGoEnv{trusted: &old}, nil, nil},
		{"a module cache agents can write", &fakeGoEnv{caches: domain.GoCaches{Modules: "/repo/mod"}, agents: []string{"/repo"}}, []string{"/repo/mod"}, nil},
		{"all passes", &fakeGoEnv{}, []string{"/home/u/go/pkg/mod"}, []string{"go1.26.0"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.env.caches.Build = "/cache/go-build"
			twoGoModules(t, tt.env)
			if !slices.Equal(tt.env.checked, tt.wantChecked) || !slices.Equal(tt.env.toolchainOf, tt.wantAsked) {
				t.Fatalf("checked %q, asked for the GOENV file's GOTOOLCHAIN as %q; want %q and %q", tt.env.checked, tt.env.toolchainOf, tt.wantChecked, tt.wantAsked)
			}
		})
	}
}

// go vet and go test get the run the check made, which carries what a
// pick needs: the checksum settings of the trusted go, forced on, and the
// GOENV file's GOTOOLCHAIN (MR-1).
func TestTheGoToolsGetTheChecksRun(t *testing.T) {
	env := &fakeGoEnv{caches: domain.GoCaches{Build: "/cache/go-build"}, toolchain: "go1.27.0+auto"}
	_, tools, runner := twoGoModules(t, env)
	if want := []string{"gofmt services/chat/api/b.go", "vet services/chat/api", "gofmt services/game/api/a.go", "vet services/game/api", "tsc web"}; !slices.Equal(tools.calls, want) {
		t.Fatalf("build tools ran %q, want %q, each with a checked run", tools.calls, want)
	}
	if want := []string{"go services/game/api", "go services/chat/api"}; !slices.Equal(runner.calls, want) {
		t.Fatalf("tests ran %q, want %q, each with a checked run", runner.calls, want)
	}
	if len(tools.runs) != 2 {
		t.Fatalf("go vet got %d runs, want 2", len(tools.runs))
	}
	for _, run := range tools.runs {
		if got, want := run.Verification(), (domain.GoVerification{SumDB: "sum.golang.org", Proxy: "https://proxy.golang.org,direct"}); got != want || run.FileToolchain() != "go1.27.0+auto" {
			t.Fatalf("go vet got a run verifying with %+v and the file's GOTOOLCHAIN %q; want %+v and go1.27.0+auto", got, run.FileToolchain(), want)
		}
	}
}

// go-toolchain is a rule of both gates that run Go tools, and cannot be
// disabled: the Go tools did not run.
func TestGoToolchainIsARuleOfBothGates(t *testing.T) {
	for _, g := range []port.Gate{NewBuild(nil, nil, nil), NewTests(nil, nil, nil, nil, nil, nil)} {
		i := slices.IndexFunc(g.Rules(), func(r port.Rule) bool { return r.Name == "go-toolchain" })
		if i < 0 || g.Rules()[i].Disableable {
			t.Errorf("%s rules %+v, want go-toolchain, not disableable", g.Name(), g.Rules())
		}
	}
}

// A finding of the check is the caller's copy: a gate that changes it
// does not change what the next gate reports.
func TestTheChecksFindingIsACopy(t *testing.T) {
	old := domain.GoTrusted{Version: "go1.22.12"}
	check := NewGoPreflight(&fakeGoEnv{trusted: &old, caches: domain.GoCaches{Build: "/cache/go-build"}})
	_, first := check.check(t.Context())
	first.Message = "changed"
	if _, second := check.check(t.Context()); second == nil || strings.Contains(second.Message, "changed") {
		t.Fatalf("the second check gave %+v, want the first's finding unchanged", second)
	}
}

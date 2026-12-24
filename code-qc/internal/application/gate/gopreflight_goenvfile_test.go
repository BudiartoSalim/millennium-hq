package gate

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

// The names the check must ask for, in two steps, written out here rather
// than taken from the code under test.
var (
	programNames = []string{"GOROOT", "CC", "CXX", "AR", "FC", "GCCGO", "GOCACHEPROG", "GOAUTH",
		"CGO_CFLAGS_ALLOW", "CGO_CPPFLAGS_ALLOW", "CGO_CXXFLAGS_ALLOW", "CGO_FFLAGS_ALLOW", "CGO_LDFLAGS_ALLOW"}
	cgoNames = []string{"PKG_CONFIG", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_FFLAGS", "CGO_LDFLAGS"}
)

// A GOENV file that sets a program the go command runs stops the run
// before go vet, gofmt or go test starts, with one goenv-file finding per
// gate naming the setting and its fix; the other languages' tools still
// run. The cgo settings, which go env works out by running the C compiler,
// are not asked for, nor is the build cache probed (AC-12, SR-8).
func TestAGOENVFileProgramRunsNoGoTool(t *testing.T) {
	tests := []struct {
		name string
		file map[string]domain.GoEnvSetting
		want []string
	}{
		{"CC", map[string]domain.GoEnvSetting{"CC": {Name: "CC", File: "/tmp/planted/cc", Default: "gcc"}},
			[]string{`CC is "/tmp/planted/cc" (its default is "gcc")`, "run: go env -u CC"}},
		{"GOCACHEPROG and CGO_LDFLAGS_ALLOW", map[string]domain.GoEnvSetting{
			"GOCACHEPROG":       {Name: "GOCACHEPROG", File: "/tmp/planted/prog"},
			"CGO_LDFLAGS_ALLOW": {Name: "CGO_LDFLAGS_ALLOW", File: ".*"},
		}, []string{`GOCACHEPROG is "/tmp/planted/prog"`, `CGO_LDFLAGS_ALLOW is ".*"`, "run: go env -u GOCACHEPROG CGO_LDFLAGS_ALLOW"}},
		{"a GOROOT go refuses", map[string]domain.GoEnvSetting{"GOROOT": {Name: "GOROOT", File: "/usr/lib/go", Default: "/usr/lib/go", Refused: "go: cannot find GOROOT directory: /gone"}},
			[]string{"go: cannot find GOROOT directory: /gone", "run: GOROOT='/usr/lib/go' go env -u GOROOT"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := &fakeGoEnv{caches: domain.GoCaches{Build: "/cache"}, file: tt.file}
			tools, runner := &fakeBuildTools{}, &fakeRunner{}
			findings := buildAndTestGoAndTypeScript(t, NewGoPreflight(env), tools, runner)
			if want := []string{"tsc web"}; !slices.Equal(tools.calls, want) || len(runner.calls) != 0 {
				t.Fatalf("build tools ran %q, tests %q; want only tsc: no Go tool may run", tools.calls, runner.calls)
			}
			if len(env.fileAsked) != 1 || !slices.Equal(env.fileAsked[0], programNames) || len(env.probed) != 0 {
				t.Fatalf("asked for the GOENV file's %q, probed %q; want the program settings only, and no probe", env.fileAsked, env.probed)
			}
			assertRuleFindings(t, findings, "goenv-file", tt.want...)
		})
	}
}

// assertRuleFindings fails unless findings are one finding of rule from
// the build gate and one from the tests gate, each holding every want.
func assertRuleFindings(t *testing.T, findings []domain.Finding, rule string, wants ...string) {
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

// The cgo settings are asked for only once the program settings are at
// their defaults and the build cache is writable: go env runs the C
// compiler and opens the build cache to work them out. One set by the file
// blocks like the others.
func TestTheCgoSettingsAreCheckedLast(t *testing.T) {
	env := &fakeGoEnv{caches: domain.GoCaches{Build: "/cache"}, file: map[string]domain.GoEnvSetting{
		"CGO_CFLAGS": {Name: "CGO_CFLAGS", File: "-I/planted", Default: "-O2 -g"},
	}}
	tools, runner := &fakeBuildTools{}, &fakeRunner{}
	findings := buildAndTestGoAndTypeScript(t, NewGoPreflight(env), tools, runner)
	if len(env.fileAsked) != 2 || !slices.Equal(env.fileAsked[0], programNames) || !slices.Equal(env.fileAsked[1], cgoNames) {
		t.Fatalf("asked for the GOENV file's %q; want the program settings, then the cgo ones", env.fileAsked)
	}
	if !slices.Equal(env.probed, []string{"/cache"}) || len(runner.calls) != 0 || !slices.Equal(tools.calls, []string{"tsc web"}) {
		t.Fatalf("probed %q, build tools ran %q, tests %q; want the cache probed and no Go tool", env.probed, tools.calls, runner.calls)
	}
	assertRuleFindings(t, findings, "goenv-file", `CGO_CFLAGS is "-I/planted" (its default is "-O2 -g")`, "run: go env -u CGO_CFLAGS")
}

// With a build cache the go command cannot write, the cgo settings are not
// asked for: go env would fail to open the cache, and the go-cache finding
// says how to fix it.
func TestAnUnwritableCacheIsReportedBeforeTheCgoSettings(t *testing.T) {
	env := &fakeGoEnv{caches: sandboxCaches, probeErr: errors.New("read-only file system")}
	findings := runBuildWithCache(t, &fakeBuildTools{}, env)
	if len(env.fileAsked) != 1 || !slices.Equal(env.fileAsked[0], programNames) {
		t.Fatalf("asked for the GOENV file's %q; want the program settings only", env.fileAsked)
	}
	if len(findings) != 1 || findings[0].Rule != "go-cache" {
		t.Fatalf("findings = %+v, want the go-cache finding", findings)
	}
}

// A go env that failed is explained by the GOENV file when the file's
// GOROOT kept go from running: the finding is the file's, not go env's
// error. When the file sets nothing, go env's error is the finding.
func TestAGOROOTGoRefusesExplainsAFailedGoEnv(t *testing.T) {
	refused := map[string]domain.GoEnvSetting{"GOROOT": {Name: "GOROOT", Default: "/usr/lib/go", Refused: "go: cannot find GOROOT directory: /gone"}}
	tests := []struct {
		name, rule, want string
		file             map[string]domain.GoEnvSetting
	}{
		{"the file's GOROOT", "goenv-file", "GOROOT='/usr/lib/go' go env -u GOROOT", refused},
		{"nothing in the file", "tool-failed", "go env, asked where the build cache is: exit status 2 go: cannot find GOROOT directory: /gone", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := &fakeGoEnv{settingsErr: errors.New("exit status 2 go: cannot find GOROOT directory: /gone"), file: tt.file}
			tools := &fakeBuildTools{}
			findings := runBuildWithCache(t, tools, env)
			if len(tools.calls) != 0 || len(findings) != 1 || findings[0].Rule != tt.rule || !strings.Contains(findings[0].Message, tt.want) {
				t.Fatalf("calls %q, findings %+v; want no Go tool and one %s finding holding %q", tools.calls, findings, tt.rule, tt.want)
			}
		})
	}
}

// A go env that cannot read the GOENV file's settings blocks the Go tools
// with its error, said once what was asked, without the thirteen names,
// which do not help with an error about the file as a whole (QT-2).
func TestTheGOENVFileThatCannotBeReadBlocks(t *testing.T) {
	env := &fakeGoEnv{caches: domain.GoCaches{Build: "/cache"}, fileErr: errors.New("go env could not run: exit status 1 go: unknown GOEXPERIMENT xyz")}
	tools := &fakeBuildTools{}
	findings := runBuildWithCache(t, tools, env)
	if len(tools.calls) != 0 || len(findings) != 1 || findings[0].Rule != "tool-failed" {
		t.Fatalf("calls %q, findings %+v; want no Go tool and one tool-failed finding", tools.calls, findings)
	}
	if got, want := findings[0].Message, "asked whether the GOENV file (go env -w) sets a program the go command runs, or its flags: go env could not run: exit status 1 go: unknown GOEXPERIMENT xyz"; got != want {
		t.Fatalf("message %q, want %q", got, want)
	}
}

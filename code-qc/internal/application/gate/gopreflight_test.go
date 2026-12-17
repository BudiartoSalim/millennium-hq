package gate

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// fixLine is the line the findings must give, written out here rather than
// taken from the code under test.
const fixLine = `export GOCACHE="$TMPDIR/go-cache" GOMODCACHE="$TMPDIR/go-mod" GOPATH="$TMPDIR/go"`

// fakeGoEnv reports the caches and GOFLAGS it holds, with settingsErr,
// and the trusted go in trusted (go 1.26, with the module cache at
// /home/u/go/pkg/mod unless caches names one, when nil); the GOENV file's
// settings in file (any other name at its default), with fileErr, and its
// GOTOOLCHAIN in toolchain, with toolchainErr; GOMODCACHE set at origin,
// with originErr; agent folders in agents; fails the probe with probeErr;
// and records what it was asked.
type fakeGoEnv struct {
	caches       domain.GoCaches
	flags        domain.GoFlags
	trusted      *domain.GoTrusted
	settingsErr  error
	file         map[string]domain.GoEnvSetting
	fileErr      error
	toolchain    string
	toolchainErr error
	origin       domain.GoModCacheOrigin
	originErr    error
	agents       []string
	probeErr     error
	asked        int
	fileAsked    [][]string
	probed       []string
	checked      []string
	toolchainOf  []string
}

// trustedGo is a trusted go 1.26 that keeps the checksum checks off, which
// a pick turns back on.
var trustedGo = domain.GoTrusted{Version: "go1.26.0", SumDB: "off", Proxy: "https://proxy.golang.org,direct"}

func (f *fakeGoEnv) GoSettings(context.Context) (domain.GoSettings, error) {
	f.asked++
	settings := domain.GoSettings{Caches: f.caches, Flags: f.flags, Trusted: trustedGo}
	if settings.Caches.Modules == "" {
		settings.Caches.Modules = "/home/u/go/pkg/mod"
	}
	if f.trusted != nil {
		settings.Trusted = *f.trusted
	}
	return settings, f.settingsErr
}

func (f *fakeGoEnv) GoEnvFileToolchain(_ context.Context, trusted string) (string, error) {
	f.toolchainOf = append(f.toolchainOf, trusted)
	return f.toolchain, f.toolchainErr
}

func (f *fakeGoEnv) GoModCacheOrigin(context.Context) (domain.GoModCacheOrigin, error) {
	return f.origin, f.originErr
}

func (f *fakeGoEnv) CheckOutsideAgentFolders(path string) error {
	f.checked = append(f.checked, path)
	for _, agents := range f.agents {
		if strings.HasPrefix(path, agents+"/") {
			return errors.New("its path leads through " + agents + ", where agents can write")
		}
	}
	return nil
}

func (f *fakeGoEnv) GoEnvFile(_ context.Context, names []string) ([]domain.GoEnvSetting, error) {
	f.fileAsked = append(f.fileAsked, names)
	if f.fileErr != nil {
		return nil, f.fileErr
	}
	settings := make([]domain.GoEnvSetting, 0, len(names))
	for _, name := range names {
		setting, ok := f.file[name]
		if !ok {
			setting = domain.GoEnvSetting{Name: name, File: "default", Default: "default"}
		}
		settings = append(settings, setting)
	}
	return settings, nil
}

func (f *fakeGoEnv) ProbeWritable(dir string) error {
	f.probed = append(f.probed, dir)
	return f.probeErr
}

// sandboxCaches are the caches of a home the sandbox mounts read-only.
var sandboxCaches = domain.GoCaches{Build: "/home/u/.cache/go-build", Modules: "/home/u/go/pkg/mod", Path: "/home/u/go"}

// writableGoCache is a check whose build cache can be written.
func writableGoCache() *GoPreflight {
	return NewGoPreflight(&fakeGoEnv{caches: domain.GoCaches{Build: "/cache/go-build"}})
}

// A build cache the go command cannot write blocks the Go tools before any
// runs, with a finding that names GOCACHE, its location and why, and gives
// the line that fixes it; the other languages' tools still run.
func TestBuildBlocksTheGoToolsOnAnUnwritableBuildCache(t *testing.T) {
	env := &fakeGoEnv{caches: sandboxCaches, probeErr: errors.New("cannot create a file in /home/u: read-only file system")}
	tools := &fakeBuildTools{}
	finder := fakeFinder{"services/game/api": "go.mod", "services/chat/api": "go.mod", "web": "tsconfig.json"}
	findings, err := NewBuild(tools, finder, NewGoPreflight(env)).Run(t.Context(), port.GateInput{Config: buildConfig(t, false), Changes: domain.ChangeSet{Files: []domain.ChangedFile{
		modified("services/game/api/a.go"), modified("services/chat/api/b.go"), modified("web/src/a.ts"),
	}}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []string{"tsc web"}; !slices.Equal(tools.calls, want) {
		t.Fatalf("calls = %q, want %q: no Go tool may run", tools.calls, want)
	}
	if len(findings) != 1 {
		t.Fatalf("findings = %+v, want the one go-cache finding", findings)
	}
	f := findings[0]
	for _, want := range []string{"GOCACHE is /home/u/.cache/go-build", "read-only file system", fixLine} {
		if f.Gate != "build" || f.Rule != "go-cache" || !strings.Contains(f.Message, want) {
			t.Fatalf("finding %+v, want build/go-cache mentioning %q", f, want)
		}
	}
	if !slices.Equal(env.probed, []string{sandboxCaches.Build}) {
		t.Fatalf("probed %q, want the location go env reported, once", env.probed)
	}
}

// The tests gate blocks every Go suite with one finding when the build
// cache cannot be written, and never runs go test; other suites run.
func TestTestsBlocksGoSuitesOnAnUnwritableBuildCache(t *testing.T) {
	env := &fakeGoEnv{caches: domain.GoCaches{}, probeErr: errors.New("it is not an absolute path")}
	runner := &fakeRunner{results: map[string]port.TestResult{"python tts": {}}}
	source := &fakeSource{working: map[string]string{"svc/internal/domain/user.go": "logic", "svc/internal/domain/user_test.go": "logic", "tts/pkg/domain.py": "logic"}}
	analyzers := map[domain.Language]port.Analyzer{
		domain.LanguageGo:     fakeAnalyzer{facts: map[string]domain.FileFacts{"logic": logic}},
		domain.LanguagePython: fakeAnalyzer{facts: map[string]domain.FileFacts{"logic": logic}},
	}
	g := NewTests(analyzers, source, runner, fakeFinder{"svc": "go.mod"}, &fakeForeign{}, NewGoPreflight(env))
	findings, err := g.Run(t.Context(), port.GateInput{Config: testsConfig(t), Tier: domain.TierFull, Changes: domain.ChangeSet{Files: []domain.ChangedFile{
		modified("svc/internal/domain/user.go"), modified("svc/internal/domain/user_test.go"), modified("tts/pkg/domain.py"), added("tts/tests/test_domain.py"),
	}}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []string{"python tts"}; !slices.Equal(runner.calls, want) {
		t.Fatalf("calls = %q, want %q: go test may not run", runner.calls, want)
	}
	var goCache []domain.Finding
	for _, f := range findings {
		if f.Rule == "go-cache" {
			goCache = append(goCache, f)
		}
	}
	if len(goCache) != 1 || !strings.Contains(goCache[0].Message, "GOCACHE is not set") || !strings.Contains(goCache[0].Message, fixLine) {
		t.Fatalf("findings %+v, want one go-cache finding saying GOCACHE is not set, with the fix", findings)
	}
}

// The check runs once per run, however many gates and modules need it,
// and only when a Go tool is about to run.
func TestGoCacheIsCheckedOncePerRunAndOnlyForGoTools(t *testing.T) {
	tests := []struct {
		name  string
		files []domain.ChangedFile
		want  int
	}{
		{"two Go modules, built and tested", []domain.ChangedFile{modified("services/game/api/a.go"), modified("services/chat/api/b.go")}, 1},
		{"no Go file", []domain.ChangedFile{modified("web/src/a.ts"), modified("tts/x.py")}, 0},
		{"a deleted Go file only", []domain.ChangedFile{{Path: "services/game/api/gone.go", Kind: domain.ChangeDeleted}}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := &fakeGoEnv{caches: domain.GoCaches{Build: "/cache"}}
			runner := runBuildAndTests(t, NewGoPreflight(env), tt.files)
			if env.asked != tt.want || len(env.probed) != tt.want || len(env.fileAsked) != 2*tt.want || len(env.checked) != tt.want || len(env.toolchainOf) != tt.want {
				t.Fatalf("go env asked %d times, for the GOENV file %q, probed %q, checked %q, asked for the file's GOTOOLCHAIN %q; want %d each, the file twice each",
					env.asked, env.fileAsked, env.probed, env.checked, env.toolchainOf, tt.want)
			}
			if tt.want > 0 && len(runner.calls) != 2 {
				t.Fatalf("go test ran %q, want each module once after the check passed", runner.calls)
			}
		})
	}
}

// runBuildAndTests runs the build and the full-tier tests gates, sharing
// check, on files, and returns the test runner they used.
func runBuildAndTests(t *testing.T, check *GoPreflight, files []domain.ChangedFile) *fakeRunner {
	t.Helper()
	finder := fakeFinder{"services/game/api": "go.mod", "services/chat/api": "go.mod", "web": "tsconfig.json"}
	runner := &fakeRunner{}
	in := port.GateInput{Config: buildConfig(t, false), Tier: domain.TierFull, Changes: domain.ChangeSet{Files: files}}
	for _, g := range []port.Gate{NewBuild(&fakeBuildTools{}, finder, check), NewTests(nil, &fakeSource{}, runner, finder, &fakeForeign{}, check)} {
		if _, err := g.Run(t.Context(), in); err != nil {
			t.Fatalf("%s: %v", g.Name(), err)
		}
	}
	return runner
}

// When go env cannot say where the caches are, no Go tool runs; when its
// error says a directory cannot be written (a toolchain download into a
// read-only module cache), the finding gives the fix.
func TestGoCacheBlocksWhenGoEnvFails(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantHint bool
	}{
		{"a toolchain download into a read-only module cache", errors.New("exit status 1 go: download go1.99.0: mkdir /home/u/go/pkg/mod/golang.org: read-only file system"), true},
		{"a broken GOFLAGS", errors.New("exit status 1 go: parsing $GOFLAGS: unknown flag -x"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools := &fakeBuildTools{}
			findings := runBuildWithCache(t, tools, &fakeGoEnv{settingsErr: tt.err})
			if len(tools.calls) != 0 || len(findings) != 1 || findings[0].Rule != "tool-failed" || !strings.Contains(findings[0].Message, tt.err.Error()) {
				t.Fatalf("calls %q, findings %+v; want no Go tool and one tool-failed finding with go env's error", tools.calls, findings)
			}
			assertFix(t, findings[0].Message, tt.wantHint)
			if tt.wantHint && !strings.Contains(findings[0].Message, "cannot write one of its caches") {
				t.Fatalf("message %q, want it to say one of the caches, since go env could not say which", findings[0].Message)
			}
		})
	}
}

// runBuildWithCache runs the build gate on one changed Go file with the
// check over env.
func runBuildWithCache(t *testing.T, tools *fakeBuildTools, env *fakeGoEnv) []domain.Finding {
	t.Helper()
	finder := fakeFinder{"services/game/api": "go.mod"}
	findings, err := NewBuild(tools, finder, NewGoPreflight(env)).Run(t.Context(), port.GateInput{Config: buildConfig(t, false), Changes: domain.ChangeSet{Files: []domain.ChangedFile{modified("services/game/api/a.go")}}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return findings
}

// Outputs of Go tools that fail on a cache, or on something else.
const (
	modCacheDenied  = "go: writing go.mod cache: mkdir /home/u/go/pkg/mod/cache: permission denied"
	gopathDenied    = "go: creating work dir: mkdir /home/u/go/src: Operation not permitted"
	elsewhereDenied = "go: writing go.mod cache: mkdir /srv/other/cache: permission denied"
)

// assertFix fails unless message gives the fix exactly when want says so.
func assertFix(t *testing.T, message string, want bool) {
	t.Helper()
	if got := strings.Contains(message, fixLine); got != want {
		t.Fatalf("message %q gives the fix: %v, want %v", message, got, want)
	}
}

// A go vet that fails because the module cache or GOPATH cannot be written
// gets the line that fixes it, naming that cache, whether its output came
// back as issues or as an error; a failure that names no cache does not.
func TestGoVetFailuresNamingAnUnwritableCacheGiveTheFix(t *testing.T) {
	tests := []struct {
		name     string
		tools    *fakeBuildTools
		wantName string
	}{
		{"vet issue naming the module cache", &fakeBuildTools{vet: map[string][]domain.LintIssue{"services/game/api": {{File: "services/game/api/a.go", Line: 3, Message: "mkdir /home/u/go/pkg/mod/cache: read-only file system"}}}}, "module cache (GOMODCACHE)"},
		{"vet error naming GOPATH", &fakeBuildTools{vetErr: errors.New(gopathDenied)}, "GOPATH"},
		{"vet error naming another directory", &fakeBuildTools{vetErr: errors.New(elsewhereDenied)}, ""},
		{"vet issue that is not about a cache", &fakeBuildTools{vet: map[string][]domain.LintIssue{"services/game/api": {{File: "services/game/api/a.go", Line: 3, Message: "/home/u/go/pkg/mod/x: unreachable code"}}}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := runBuildWithCache(t, tt.tools, &fakeGoEnv{caches: sandboxCaches})
			if len(findings) != 1 {
				t.Fatalf("findings = %+v, want one", findings)
			}
			assertFix(t, findings[0].Message, tt.wantName != "")
			if tt.wantName != "" && !strings.Contains(findings[0].Message, "cannot write its "+tt.wantName+":") {
				t.Fatalf("message %q, want it to name the %s", findings[0].Message, tt.wantName)
			}
		})
	}
}

// A Go suite that fails, or cannot run, because the module cache or GOPATH
// cannot be written gets the line that fixes it; a failing test does not.
func TestGoSuiteFailuresNamingAnUnwritableCacheGiveTheFix(t *testing.T) {
	for _, tt := range []struct {
		name     string
		runner   *fakeRunner
		wantHint bool
	}{
		{"a failing suite naming the module cache", &fakeRunner{results: map[string]port.TestResult{"go svc": {Failed: true, Summary: modCacheDenied + "; FAIL example.com/m [setup failed]"}}}, true},
		{"a suite that could not run, naming GOPATH", &fakeRunner{err: errors.New(gopathDenied)}, true},
		{"a failing test", &fakeRunner{results: map[string]port.TestResult{"go svc": {Failed: true, Summary: "--- FAIL: TestX"}}}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertFix(t, suiteFailure(t, tt.runner).Message, tt.wantHint)
		})
	}
}

// suiteFailure runs the tests gate on one changed Go file with runner, and
// returns the finding of its suite's failure.
func suiteFailure(t *testing.T, runner *fakeRunner) domain.Finding {
	t.Helper()
	source := &fakeSource{working: map[string]string{"svc/internal/domain/user.go": "logic"}}
	analyzers := map[domain.Language]port.Analyzer{domain.LanguageGo: fakeAnalyzer{facts: map[string]domain.FileFacts{"logic": logic}}}
	g := NewTests(analyzers, source, runner, fakeFinder{"svc": "go.mod"}, &fakeForeign{}, NewGoPreflight(&fakeGoEnv{caches: sandboxCaches}))
	findings, err := g.Run(t.Context(), port.GateInput{Config: testsConfig(t), Tier: domain.TierFull, Changes: domain.ChangeSet{Files: []domain.ChangedFile{modified("svc/internal/domain/user.go")}}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	i := slices.IndexFunc(findings, func(f domain.Finding) bool { return f.Rule == "tests-failed" || f.Rule == "tool-failed" })
	if i < 0 {
		t.Fatalf("findings = %+v, want the suite's failure", findings)
	}
	return findings[i]
}

// A GOFLAGS holding a flag off the allowlist stops the run before go vet,
// gofmt or go test starts, in the environment, the GOENV file or both, with
// one goflags finding per gate naming the flag, where it was set and the
// fix for that place; the build cache is not probed. The other languages'
// tools still run (SR-24).
func TestARefusedGOFLAGSRunsNoGoTool(t *testing.T) {
	tests := []struct {
		name  string
		flags domain.GoFlags
		want  []string
	}{
		{"in the environment", domain.GoFlags{Environment: "-toolexec=x"},
			[]string{`GOFLAGS, set in the environment, holds "-toolexec=x"`, "run: unset GOFLAGS"}},
		{"in the GOENV file", domain.GoFlags{File: "-trimpath -run=TestNothing"},
			[]string{`GOFLAGS, set in the GOENV file (go env -w), holds "-run=TestNothing"`, "run: go env -w GOFLAGS='-trimpath'"}},
		{"in both places", domain.GoFlags{Environment: "-mod=vendor -v", File: "-race"}, []string{
			`GOFLAGS, set in the environment, holds "-v"`, "run: export GOFLAGS='-mod=vendor'",
			`GOFLAGS, set in the GOENV file (go env -w), holds "-race"`, "run: go env -u GOFLAGS",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := &fakeGoEnv{caches: domain.GoCaches{Build: "/cache"}, flags: tt.flags}
			tools, runner := &fakeBuildTools{}, &fakeRunner{}
			findings := buildAndTestGoAndTypeScript(t, NewGoPreflight(env), tools, runner)
			if want := []string{"tsc web"}; !slices.Equal(tools.calls, want) || len(runner.calls) != 0 {
				t.Fatalf("build tools ran %q, tests %q; want only tsc: no Go tool may run", tools.calls, runner.calls)
			}
			if len(env.probed) != 0 || len(env.fileAsked) != 0 {
				t.Fatalf("probed %q, asked for the GOENV file's %q; want nothing: GOFLAGS was refused first", env.probed, env.fileAsked)
			}
			assertGoFlagsFindings(t, findings, tt.want...)
		})
	}
}

// buildAndTestGoAndTypeScript runs the build and the full-tier tests gates,
// sharing check, on a changed Go file and a changed TypeScript file, and
// returns their findings but the TypeScript component's missing recipe.
func buildAndTestGoAndTypeScript(t *testing.T, check *GoPreflight, tools *fakeBuildTools, runner *fakeRunner) []domain.Finding {
	t.Helper()
	finder := fakeFinder{"services/game/api": "go.mod", "web": "tsconfig.json"}
	in := port.GateInput{Config: buildConfig(t, false), Tier: domain.TierFull, Changes: domain.ChangeSet{Files: []domain.ChangedFile{
		modified("services/game/api/a.go"), modified("web/src/a.ts"),
	}}}
	var findings []domain.Finding
	for _, g := range []port.Gate{NewBuild(tools, finder, check), NewTests(nil, &fakeSource{}, runner, finder, &fakeForeign{}, check)} {
		got, err := g.Run(t.Context(), in)
		if err != nil {
			t.Fatalf("%s: %v", g.Name(), err)
		}
		findings = append(findings, slices.DeleteFunc(got, func(f domain.Finding) bool { return f.Rule == "tests-unconfigured" })...)
	}
	return findings
}

// assertGoFlagsFindings fails unless findings are one goflags finding of
// the build gate and one of the tests gate, each holding every want.
func assertGoFlagsFindings(t *testing.T, findings []domain.Finding, wants ...string) {
	t.Helper()
	if len(findings) != 2 || findings[0].Gate != "build" || findings[1].Gate != "tests" {
		t.Fatalf("findings = %+v, want one per gate", findings)
	}
	for _, f := range findings {
		for _, want := range wants {
			if f.Rule != "goflags" || !strings.Contains(f.Message, want) {
				t.Fatalf("finding %+v, want goflags with %q", f, want)
			}
		}
	}
}

// assertHolds fails unless text holds each of wants.
func assertHolds(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%q does not hold %q", text, want)
		}
	}
}

// GOFLAGS is checked even when go env failed, since the environment's
// value is known without it: a GOFLAGS of go env's own flags (-changed,
// -u, -w) makes it fail, and the finding names the flag and keeps go env's
// error, which may be the GOENV file's GOFLAGS that could not be read. A
// GOFLAGS on the allowlist leaves go env's error the finding.
func TestGOFLAGSIsCheckedWhenGoEnvFails(t *testing.T) {
	const goEnvErr = "exit status 1 go: cannot use -json with -w"
	tests := []struct {
		name, environment, wantRule string
		want                        []string
	}{
		{"-w", "-w", "goflags", []string{`holds "-w"`, "run: unset GOFLAGS; go env failed as well: " + goEnvErr}},
		{"-changed", "-trimpath -changed", "goflags", []string{`holds "-changed"`, "go env failed as well: " + goEnvErr}},
		{"allowed", "-trimpath", "tool-failed", []string{"go env, asked where the build cache is: " + goEnvErr}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools := &fakeBuildTools{}
			env := &fakeGoEnv{flags: domain.GoFlags{Environment: tt.environment}, settingsErr: errors.New(goEnvErr)}
			findings := runBuildWithCache(t, tools, env)
			if len(tools.calls) != 0 || len(findings) != 1 || findings[0].Rule != tt.wantRule {
				t.Fatalf("calls %q, findings %+v; want no Go tool and one %s finding", tools.calls, findings, tt.wantRule)
			}
			assertHolds(t, findings[0].Message, tt.want...)
		})
	}
}

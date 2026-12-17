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

type fakeBuildTools struct {
	unformatted []string
	vet         map[string][]domain.LintIssue
	tsc         map[string][]domain.LintIssue
	tsconfig    map[string]string
	mypy        []domain.LintIssue
	err         error
	vetErr      error
	tsconfigErr error
	calls       []string
	runs        []domain.GoRun
}

func (f *fakeBuildTools) Gofmt(_ context.Context, files []string) ([]string, error) {
	f.calls = append(f.calls, "gofmt "+strings.Join(files, ","))
	return f.unformatted, f.err
}

// GoVet records "vet dir", with " unchecked" after it when run is not a
// run whose checks passed, which no go vet may get.
func (f *fakeBuildTools) GoVet(_ context.Context, dir string, run domain.GoRun) ([]domain.LintIssue, error) {
	f.calls = append(f.calls, "vet "+dir+unchecked(run))
	f.runs = append(f.runs, run)
	if f.vetErr != nil {
		return nil, f.vetErr
	}
	return f.vet[dir], f.err
}

// unchecked is " unchecked" for a run whose checks did not pass.
func unchecked(run domain.GoRun) string {
	if run.Checked() {
		return ""
	}
	return " unchecked"
}

func (f *fakeBuildTools) TypeCheck(_ context.Context, dir string) ([]domain.LintIssue, error) {
	f.calls = append(f.calls, "tsc "+dir)
	return f.tsc[dir], f.err
}

func (f *fakeBuildTools) TSConfig(_ context.Context, dir string) ([]byte, error) {
	if f.tsconfigErr != nil {
		return nil, f.tsconfigErr
	}
	if config, ok := f.tsconfig[dir]; ok {
		return []byte(config), nil
	}
	return []byte(`{"compilerOptions":{"strict":true}}`), nil
}

func (f *fakeBuildTools) Mypy(_ context.Context, dir string, files []string) ([]domain.LintIssue, error) {
	f.calls = append(f.calls, "mypy "+dir+" "+strings.Join(files, ","))
	return f.mypy, f.err
}

// fakeFinder knows which directories hold which marker files. A value that
// is not the marker asked for, such as linkedGoMod, is a file the real
// finder skips.
type fakeFinder map[string]string

// linkedGoMod is a go.mod that is not a regular file (a link), which the
// real finder does not count as a module's go.mod.
const linkedGoMod = "go.mod, a link"

func (f fakeFinder) NearestUp(from, marker, within string) (string, bool) {
	for dir := from; domain.Within(dir, within); dir = parentOf(dir) {
		if f[dir] == marker {
			return dir, true
		}
		if dir == "" {
			break
		}
	}
	return "", false
}

func parentOf(dir string) string {
	if i := strings.LastIndex(dir, "/"); i >= 0 {
		return dir[:i]
	}
	return ""
}

func buildConfig(t *testing.T, mypy bool) domain.Config {
	t.Helper()
	in := domain.ConfigInput{Version: ptr(1), Components: []domain.ComponentInput{
		{Paths: []string{"services/*/api"}, Languages: []string{"go"}},
		{Paths: []string{"web"}, Languages: []string{"typescript"}},
		{Paths: []string{"tts"}, Languages: []string{"python"}},
	}}
	if mypy {
		in.PythonTypeCheck = ptr("mypy")
	}
	cfg, err := domain.NewConfig(in)
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	return cfg
}

// runBuild runs the build gate in the full tier.
func runBuild(t *testing.T, cfg domain.Config, tools *fakeBuildTools, files ...domain.ChangedFile) []domain.Finding {
	t.Helper()
	return runBuildIn(t, domain.TierFull, cfg, tools, files...)
}

// runBuildIn runs the build gate in tier.
func runBuildIn(t *testing.T, tier domain.Tier, cfg domain.Config, tools *fakeBuildTools, files ...domain.ChangedFile) []domain.Finding {
	t.Helper()
	finder := fakeFinder{"services/game/api": "go.mod", "web": "tsconfig.json"}
	findings, err := NewBuild(tools, finder, writableGoCache()).Run(t.Context(), port.GateInput{Config: cfg, Tier: tier, Changes: domain.ChangeSet{Files: files}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return findings
}

func TestBuildRunsEachToolOncePerModule(t *testing.T) {
	tools := &fakeBuildTools{
		unformatted: []string{"services/game/api/b.go"},
		vet:         map[string][]domain.LintIssue{"services/game/api": {{File: "services/game/api/c.go", Line: 4, Code: "vet", Message: "Printf arg"}}},
		tsc:         map[string][]domain.LintIssue{"web": {{File: "web/src/a.ts", Line: 1, Code: "TS2322", Message: "Type 'number'"}}},
		tsconfig:    map[string]string{"web": `{"compilerOptions":{"strict":true,"strictNullChecks":false}}`},
	}
	findings := runBuild(t, buildConfig(t, false), tools,
		modified("services/game/api/a.go"), added("services/game/api/b.go"), modified("web/src/a.ts"),
		modified("tts/x.py"), domain.ChangedFile{Path: "services/game/api/gone.go", Kind: domain.ChangeDeleted})
	if want := []string{"gofmt services/game/api/a.go,services/game/api/b.go", "vet services/game/api", "tsc web"}; !slices.Equal(tools.calls, want) {
		t.Fatalf("calls = %q, want %q (python without mypy runs nothing)", tools.calls, want)
	}
	if got := rules(findings); !slices.Equal(got, []string{"build/gofmt", "build/vet", "build/type-error", "build/tsconfig-weakened"}) {
		t.Fatalf("findings = %q", got)
	}
	if !strings.HasPrefix(findings[2].Message, "TS2322: ") {
		t.Fatalf("tsc finding message = %q", findings[2].Message)
	}
}

func TestBuildMypyAndMissingTSConfig(t *testing.T) {
	tools := &fakeBuildTools{mypy: []domain.LintIssue{{File: "tts/x.py", Line: 3, Code: "assignment", Message: "bad"}}}
	findings := runBuild(t, buildConfig(t, true), tools, modified("tts/x.py"), modified("web2/a.ts"))
	if want := []string{"mypy tts tts/x.py"}; !slices.Equal(tools.calls, want) {
		t.Fatalf("calls = %q", tools.calls)
	}
	if got := rules(findings); !slices.Equal(got, []string{"build/type-error"}) {
		t.Fatalf("findings = %q", got)
	}
	cfg, err := domain.NewConfig(domain.ConfigInput{Version: ptr(1), Languages: []string{"typescript"}})
	if err != nil {
		t.Fatal(err)
	}
	missing := runBuild(t, cfg, &fakeBuildTools{}, modified("lib/a.ts"))
	if got := rules(missing); !slices.Equal(got, []string{"build/tsconfig-missing"}) {
		t.Fatalf("a TypeScript file without tsconfig must block, got %q", got)
	}
}

// mypy runs the project's code (its plugins), so only the full tier runs
// it; the fast tier still runs the trusted tools beside it (AC-11).
func TestBuildRunsMypyInTheFullTierOnly(t *testing.T) {
	tests := []struct {
		tier domain.Tier
		want []string
	}{
		{domain.TierFull, []string{"gofmt services/game/api/a.go", "vet services/game/api", "mypy tts tts/x.py"}},
		{domain.TierFast, []string{"gofmt services/game/api/a.go", "vet services/game/api"}},
		{"", []string{"gofmt services/game/api/a.go", "vet services/game/api"}},
	}
	for _, tt := range tests {
		t.Run(string(tt.tier), func(t *testing.T) {
			tools := &fakeBuildTools{}
			runBuildIn(t, tt.tier, buildConfig(t, true), tools, modified("services/game/api/a.go"), modified("tts/x.py"))
			if !slices.Equal(tools.calls, tt.want) {
				t.Fatalf("calls = %q, want %q", tools.calls, tt.want)
			}
		})
	}
}

func TestBuildToolFailureBlocks(t *testing.T) {
	tools := &fakeBuildTools{err: errors.New("go: not found")}
	findings := runBuild(t, buildConfig(t, false), tools, modified("services/game/api/a.go"))
	if got := rules(findings); !slices.Equal(got, []string{"build/tool-failed"}) {
		t.Fatalf("findings = %q", got)
	}
}

// moduleConfig has two Go components, each of which lies below a module's
// folder in some cases: svc/pkg, and tools/cmd, which has a test recipe.
func moduleConfig(t *testing.T) domain.Config {
	t.Helper()
	cfg, err := domain.NewConfig(domain.ConfigInput{Version: ptr(1), Components: []domain.ComponentInput{
		{Paths: []string{"svc/pkg"}, Languages: []string{"go"}},
		{Paths: []string{"tools/cmd"}, Languages: []string{"go"}, Test: &domain.TestRecipe{Command: []string{"make", "cover"}, LCOV: "lcov.info"}},
	}})
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	return cfg
}

func TestBuildBlocksGoCodeWhoseModuleLiesAboveItsComponent(t *testing.T) {
	tests := []moduleCase{
		{
			name:   "module above the component, one finding per file",
			finder: fakeFinder{"svc": "go.mod"},
			files:  []domain.ChangedFile{modified("svc/pkg/a.go"), added("svc/pkg/sub/b.go")},
			rules:  []string{"build/go-module-outside-component", "build/go-module-outside-component"},
			texts: []string{"no go.mod inside component svc/pkg is a regular file for svc/pkg/a.go; the nearest lies at svc/go.mod, above the component",
				"would not build or test it", "make the component's path the module's folder or one above it", "its own go.mod as a regular file"},
		},
		{
			name:   "module at the repository root",
			finder: fakeFinder{"": "go.mod"},
			files:  []domain.ChangedFile{modified("svc/pkg/a.go")},
			rules:  []string{"build/go-module-outside-component"},
			texts:  []string{"no go.mod inside component svc/pkg is a regular file for svc/pkg/a.go; the nearest lies at go.mod, above the component"},
		},
		{
			// The finder sees only regular files, so the component's own
			// go.mod, a link here, is not found, and the message must not
			// claim the component has none.
			name:   "a go.mod inside the component that is not a regular file",
			finder: fakeFinder{"svc": "go.mod", "svc/pkg": linkedGoMod},
			files:  []domain.ChangedFile{modified("svc/pkg/a.go")},
			rules:  []string{"build/go-module-outside-component"},
			texts:  []string{"no go.mod inside component svc/pkg is a regular file", "the nearest lies at svc/go.mod", "its own go.mod as a regular file"},
		},
		{
			name:   "a component with a test recipe still blocks",
			finder: fakeFinder{"tools": "go.mod"},
			files:  []domain.ChangedFile{modified("tools/cmd/main.go")},
			rules:  []string{"build/go-module-outside-component"},
			texts:  []string{"no go.mod inside component tools/cmd is a regular file", "the nearest lies at tools/go.mod"},
		},
		{
			name:   "module at the component's folder is built as before",
			finder: fakeFinder{"svc": "go.mod", "svc/pkg": "go.mod"},
			files:  []domain.ChangedFile{modified("svc/pkg/a.go")},
			calls:  []string{"gofmt svc/pkg/a.go", "vet svc/pkg"},
		},
		{
			name:   "module below the component's folder is built, a file above it blocks",
			finder: fakeFinder{"svc": "go.mod", "svc/pkg/sub": "go.mod"},
			files:  []domain.ChangedFile{modified("svc/pkg/a.go"), modified("svc/pkg/sub/b.go")},
			rules:  []string{"build/go-module-outside-component"},
			calls:  []string{"gofmt svc/pkg/sub/b.go", "vet svc/pkg/sub"},
			texts:  []string{"for svc/pkg/a.go; the nearest lies at svc/go.mod"},
		},
		{
			name:   "no go.mod anywhere is left to the structure gate",
			finder: fakeFinder{},
			files:  []domain.ChangedFile{modified("svc/pkg/a.go")},
		},
		{
			name:   "deleted files, other languages and files outside every component",
			finder: fakeFinder{"svc": "go.mod"},
			files: []domain.ChangedFile{{Path: "svc/pkg/gone.go", Kind: domain.ChangeDeleted},
				modified("svc/pkg/README.md"), modified("svc/pkg/x.py"), modified("svc/main.go")},
		},
	}
	for _, tt := range tests {
		for _, tier := range []domain.Tier{domain.TierFast, domain.TierFull} {
			t.Run(tt.name+"/"+string(tier), func(t *testing.T) { tt.check(t, tier) })
		}
	}
}

// moduleCase is a change to Go components and the go.mod files around them,
// with the findings, tool calls and message texts the build gate must give.
type moduleCase struct {
	name   string
	finder fakeFinder
	files  []domain.ChangedFile
	rules  []string
	calls  []string
	texts  []string
}

func (tt moduleCase) check(t *testing.T, tier domain.Tier) {
	t.Helper()
	tools := &fakeBuildTools{}
	in := port.GateInput{Config: moduleConfig(t), Tier: tier, Changes: domain.ChangeSet{Files: tt.files}}
	findings, err := NewBuild(tools, tt.finder, writableGoCache()).Run(t.Context(), in)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := rules(findings); !slices.Equal(got, tt.rules) {
		t.Fatalf("findings = %q, want %q", got, tt.rules)
	}
	if !slices.Equal(tools.calls, tt.calls) {
		t.Fatalf("calls = %q, want %q", tools.calls, tt.calls)
	}
	for _, want := range tt.texts {
		if !strings.Contains(findings[0].Message, want) {
			t.Errorf("message %q lacks %q", findings[0].Message, want)
		}
	}
}

// The rule reports code no gate builds or tests, so no config may switch it
// off.
func TestModuleOutsideComponentCannotBeDisabled(t *testing.T) {
	rules := NewBuild(nil, nil, nil).Rules()
	i := slices.IndexFunc(rules, func(r port.Rule) bool { return r.Name == "go-module-outside-component" })
	if i < 0 || rules[i].Disableable {
		t.Fatalf("go-module-outside-component must be declared and not disableable: %+v", rules)
	}
}

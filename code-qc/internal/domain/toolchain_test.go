package domain

import (
	"slices"
	"strings"
	"testing"
)

// Each tier needs the trusted tools of the configured languages; only the
// full tier, which alone runs project tools, needs mypy.
func TestRequiredTools(t *testing.T) {
	mypy := Config{Languages: []Language{LanguagePython}, PythonTypeCheck: PythonTypeCheckMypy}
	tests := []struct {
		name string
		cfg  Config
		tier Tier
		want []string
	}{
		{"go", Config{Languages: []Language{LanguageGo}}, TierFull, []string{"go", "gofmt"}},
		{"go, fast", Config{Languages: []Language{LanguageGo}}, TierFast, []string{"go", "gofmt"}},
		{"typescript", Config{Languages: []Language{LanguageTypeScript}}, TierFull, []string{"node"}},
		{"python without type checking", Config{Languages: []Language{LanguagePython}, PythonTypeCheck: PythonTypeCheckOff}, TierFull, []string{"python3|python|py"}},
		{"python with mypy, full", mypy, TierFull, []string{"python3|python|py", "mypy"}},
		{"python with mypy, fast", mypy, TierFast, []string{"python3|python|py"}},
		{"all languages", Config{Languages: Languages()}, TierFull, []string{"go", "gofmt", "node", "python3|python|py", "bash"}},
		{"shell with shellcheck", Config{Languages: []Language{LanguageShell}, ShellLint: ShellLintShellcheck}, TierFull, []string{"bash", "shellcheck"}},
		{"shell with shellcheck, fast", Config{Languages: []Language{LanguageShell}, ShellLint: ShellLintShellcheck}, TierFast, []string{"bash", "shellcheck"}},
		{"shell without lint", Config{Languages: []Language{LanguageShell}, ShellLint: ShellLintOff}, TierFull, []string{"bash"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := toolNames(t, RequiredTools(tt.cfg, tt.tier)); !slices.Equal(got, tt.want) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// A fast-tier run names mypy, with why the config asks for it, as not run;
// a full-tier run, or a config without it, names nothing.
func TestToolsNotRun(t *testing.T) {
	mypy := Config{Languages: []Language{LanguagePython, LanguageGo}, PythonTypeCheck: PythonTypeCheckMypy}
	tests := []struct {
		name string
		cfg  Config
		tier Tier
		want []ToolNotRun
	}{
		{"mypy, fast", mypy, TierFast, []ToolNotRun{{Tool: "mypy", Reason: `python.typeCheck is "mypy"`}}},
		{"mypy, full", mypy, TierFull, nil},
		{"no type checking, fast", Config{Languages: Languages(), PythonTypeCheck: PythonTypeCheckOff}, TierFast, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ToolsNotRun(tt.cfg, tt.tier); !slices.Equal(got, tt.want) {
				t.Fatalf("ToolsNotRun = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// Every tool is trusted, so never taken from where agents write, but mypy,
// which the project installs.
func TestRequiredToolsKinds(t *testing.T) {
	cfg := Config{Languages: Languages(), PythonTypeCheck: PythonTypeCheckMypy, ShellLint: ShellLintShellcheck}
	for _, tool := range RequiredTools(cfg, TierFull) {
		want := TrustedTool
		if tool.Names[0] == "mypy" {
			want = ProjectTool
		}
		if tool.Kind != want {
			t.Errorf("%s: kind %d, want %d", tool.Describe(), tool.Kind, want)
		}
	}
}

// toolNames renders each requirement as its alternatives joined by "|" and
// checks that every requirement says why it is needed.
func toolNames(t *testing.T, reqs []ToolRequirement) []string {
	t.Helper()
	names := make([]string, 0, len(reqs))
	for _, req := range reqs {
		if req.Reason == "" {
			t.Errorf("%v has no reason", req.Names)
		}
		names = append(names, strings.Join(req.Names, "|"))
	}
	return names
}

func TestToolRequirementDescribe(t *testing.T) {
	tests := []struct {
		names []string
		want  string
	}{
		{[]string{"go"}, "go"},
		{[]string{"python3", "python"}, "python3 or python"},
		{[]string{"python3", "python", "py"}, "python3, python or py"},
	}
	for _, tt := range tests {
		if got := (ToolRequirement{Names: tt.names}).Describe(); got != tt.want {
			t.Errorf("Describe(%q) = %q, want %q", tt.names, got, tt.want)
		}
	}
}

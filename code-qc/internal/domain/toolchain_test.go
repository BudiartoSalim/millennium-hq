package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestRequiredTools(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		want []string
	}{
		{"go", Config{Languages: []Language{LanguageGo}}, []string{"go", "gofmt"}},
		{"typescript", Config{Languages: []Language{LanguageTypeScript}}, []string{"node"}},
		{"python without type checking", Config{Languages: []Language{LanguagePython}, PythonTypeCheck: PythonTypeCheckOff}, []string{"python3|python|py"}},
		{"python with mypy", Config{Languages: []Language{LanguagePython}, PythonTypeCheck: PythonTypeCheckMypy}, []string{"python3|python|py", "mypy"}},
		{"all languages", Config{Languages: Languages()}, []string{"go", "gofmt", "node", "python3|python|py", "bash"}},
		{"shell with shellcheck", Config{Languages: []Language{LanguageShell}, ShellLint: ShellLintShellcheck}, []string{"bash", "shellcheck"}},
		{"shell without lint", Config{Languages: []Language{LanguageShell}, ShellLint: ShellLintOff}, []string{"bash"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := toolNames(t, RequiredTools(tt.cfg)); !slices.Equal(got, tt.want) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Every tool is trusted, so never taken from where agents write, but mypy,
// which the project installs.
func TestRequiredToolsKinds(t *testing.T) {
	cfg := Config{Languages: Languages(), PythonTypeCheck: PythonTypeCheckMypy, ShellLint: ShellLintShellcheck}
	for _, tool := range RequiredTools(cfg) {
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

package buildtools

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/goenv/fakego"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// A go, gofmt or node planted in the repository and first on PATH is not
// run: the next one on PATH does the check (AC-7).
func TestPlantedToolsNeverRun(t *testing.T) {
	fixture := typeScriptFixture(t)
	root := repoWith(t, map[string]string{
		"go.mod":            "module m\n\ngo 1.25\n",
		"messy.go":          "package m\nfunc  Messy( ) {}\n",
		"web/tsconfig.json": `{"compilerOptions": {"strict": true, "types": []}}`,
		"web/a.ts":          "export const s: string = 1;\n",
	})
	if err := os.Symlink(filepath.Join(fixture, "node_modules"), filepath.Join(root, "node_modules")); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, ".venv", "bin")
	goTool, gofmt, node := toolpathtest.Plant(t, bin, "go"), toolpathtest.Plant(t, bin, "gofmt"), toolpathtest.Plant(t, bin, "node")
	trusted := toolpathtest.Trusted(root)
	tools := newTools(t, root, trusted)
	if files, err := tools.Gofmt(t.Context(), []string{"messy.go"}); err != nil || len(files) != 1 {
		t.Errorf("Gofmt = %q, %v; want the next gofmt's answer", files, err)
	}
	if issues, err := tools.GoVet(t.Context(), "", trustedRun(t, root, trusted)); err != nil || len(issues) != 0 {
		t.Errorf("GoVet = %+v, %v; want the next go's answer", issues, err)
	}
	if env, err := tools.GoEnv(t.Context(), ""); err != nil {
		t.Errorf("GoEnv = %q, %v; want the next go's answer", env, err)
	}
	if issues, err := tools.TypeCheck(t.Context(), "web"); err != nil || len(issues) != 1 || issues[0].Code != "TS2322" {
		t.Errorf("TypeCheck = %+v, %v; want the next node's answer", issues, err)
	}
	for _, planted := range []toolpathtest.Planted{goTool, gofmt, node} {
		planted.AssertNotRun(t)
	}
}

// go looks for the toolchain go.mod names on PATH when it picks one: one
// planted in the repository is not there for it to find, so go vet does not
// run, and says which toolchain was not found; go env, run with
// GOTOOLCHAIN=local, looks for none (AC-7, SR-3, AC-16). Real go.
func TestAPlantedToolchainNeverRuns(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.99.9\n", "a.go": "package m\n"})
	planted := toolpathtest.Plant(t, filepath.Join(root, ".venv", "bin"), "go1.99.9")
	t.Setenv("GOTOOLCHAIN", "path")
	trusted := toolpathtest.Trusted(root)
	tools := newTools(t, root, trusted)
	if _, err := tools.GoVet(t.Context(), "", trustedRun(t, root, trusted)); err == nil || !strings.Contains(err.Error(), "go1.99.9") || !strings.Contains(err.Error(), "go.mod") {
		t.Errorf("GoVet: err = %v; want no toolchain go1.99.9, which go.mod asks for", err)
	}
	if env, err := tools.GoEnv(t.Context(), ""); err != nil || env["GOSUMDB"] == "" {
		t.Errorf("GoEnv = %q, %v; want the trusted go's own answer", env, err)
	}
	planted.AssertNotRun(t)
}

// mypy and npm run the project's own code: they are the ones the user's
// PATH puts first, in the repository included, and get that PATH (AC-9).
func TestProjectToolsAreTheUsersOwn(t *testing.T) {
	root := repoWith(t, map[string]string{"node_modules/.keep": "", "a.py": "x = 1\n"})
	bin := filepath.Join(root, ".venv", "bin")
	for _, tool := range []string{"mypy", "npm"} {
		toolpathtest.Plant(t, bin, tool)
		if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\nprintf %s \"$PATH\" > \"$0.path\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tools := newTools(t, root, toolpathtest.Trusted(root))
	if _, err := tools.Mypy(t.Context(), "", []string{"a.py"}); err != nil {
		t.Errorf("Mypy: %v", err)
	}
	if err := tools.NpmAuditSignatures(t.Context(), ""); err != nil {
		t.Errorf("NpmAuditSignatures: %v", err)
	}
	for _, tool := range []string{"mypy", "npm"} {
		if path, err := os.ReadFile(filepath.Join(bin, tool) + ".path"); err != nil || string(path) != os.Getenv("PATH") {
			t.Errorf("%s got PATH %q, %v; want the user's %q", tool, path, err, os.Getenv("PATH"))
		}
	}
}

// userEnviron is the engine's environment as a trusted tool gets it when
// agents write dir, the first folder on PATH: without dir, with added in
// place of the variables they name, and nothing else changed.
func userEnviron(t *testing.T, dir string, added ...string) []string {
	t.Helper()
	rest, ok := strings.CutPrefix(os.Getenv("PATH"), dir+string(os.PathListSeparator))
	if !ok {
		t.Fatalf("%s is not first on PATH", dir)
	}
	env := slices.Clone(added)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if slices.ContainsFunc(added, func(a string) bool { return strings.HasPrefix(a, name+"=") }) {
			continue
		}
		if name == "PATH" {
			kv = "PATH=" + rest
		}
		env = append(env, kv)
	}
	return fakego.WithoutPWD(env)
}

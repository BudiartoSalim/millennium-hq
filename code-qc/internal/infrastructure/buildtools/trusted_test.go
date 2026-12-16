package buildtools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/goenv/fakego"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// A go, gofmt or node planted in the repository and first on PATH is not
// run: the next one on PATH does the check (AC-7).
func TestPlantedToolsNeverRun(t *testing.T) {
	root := repoWith(t, map[string]string{
		"go.mod":             "module m\n\ngo 1.25\n",
		"messy.go":           "package m\nfunc  Messy( ) {}\n",
		"web/tsconfig.json":  "{}",
		"node_modules/.keep": "",
	})
	bin := filepath.Join(root, ".venv", "bin")
	goTool, gofmt, node := toolpathtest.Plant(t, bin, "go"), toolpathtest.Plant(t, bin, "gofmt"), toolpathtest.Plant(t, bin, "node")
	tools := New(root, toolpathtest.Trusted(root))
	if files, err := tools.Gofmt(t.Context(), []string{"messy.go"}); err != nil || len(files) != 1 {
		t.Errorf("Gofmt = %q, %v; want the next gofmt's answer", files, err)
	}
	if issues, err := tools.GoVet(t.Context(), ""); err != nil || len(issues) != 0 {
		t.Errorf("GoVet = %+v, %v; want the next go's answer", issues, err)
	}
	if env, err := tools.GoEnv(t.Context(), ""); err != nil {
		t.Errorf("GoEnv = %q, %v; want the next go's answer", env, err)
	}
	write := "require('node:fs').writeFileSync(process.argv[1] + '.ran', '')\n"
	compiler := filepath.Join(root, "node_modules", "typescript", "bin", "tsc")
	if err := os.MkdirAll(filepath.Dir(compiler), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(compiler, []byte(write), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := tools.TypeCheck(t.Context(), "web"); err != nil {
		t.Errorf("TypeCheck: %v", err)
	}
	if _, err := os.Stat(compiler + ".ran"); err != nil {
		t.Errorf("the next node did not run the compiler: %v", err)
	}
	for _, planted := range []toolpathtest.Planted{goTool, gofmt, node} {
		planted.AssertNotRun(t)
	}
}

// go looks for the toolchain go.mod names on PATH: one planted in the
// repository is not there for it to find (AC-7, SR-3). Real go.
func TestAPlantedToolchainNeverRuns(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.99.9\n", "a.go": "package m\n"})
	planted := toolpathtest.Plant(t, filepath.Join(root, ".venv", "bin"), "go1.99.9")
	t.Setenv("GOTOOLCHAIN", "path")
	tools := New(root, toolpathtest.Trusted(root))
	if _, err := tools.GoVet(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "go1.99.9") {
		t.Errorf("GoVet: err = %v; want go to look for the toolchain and not find it", err)
	}
	if _, err := tools.GoEnv(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "go1.99.9") {
		t.Errorf("GoEnv: err = %v; want go to look for the toolchain and not find it", err)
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
	tools := New(root, toolpathtest.Trusted(root))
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
// agents write dir, the first folder on PATH: without dir, and nothing else
// changed.
func userEnviron(t *testing.T, dir string) []string {
	t.Helper()
	rest, ok := strings.CutPrefix(os.Getenv("PATH"), dir+string(os.PathListSeparator))
	if !ok {
		t.Fatalf("%s is not first on PATH", dir)
	}
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "PATH=") {
			kv = "PATH=" + rest
		}
		env = append(env, kv)
	}
	return fakego.WithoutPWD(env)
}

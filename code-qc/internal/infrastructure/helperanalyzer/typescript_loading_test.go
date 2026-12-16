package helperanalyzer

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// plantTypeScript puts a typescript package in dir/node_modules that, when
// loaded, leaves a marker and offers the classic API's entry point, so only
// the marker tells it ran.
func plantTypeScript(t *testing.T, modules, marker string) {
	t.Helper()
	pkg := filepath.Join(modules, "typescript")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	index := "require('node:fs').writeFileSync(" + strconv.Quote(marker) + ", 'loaded');\nmodule.exports = { version: 'planted', createSourceFile() {} };\n"
	for name, content := range map[string]string{
		"package.json": `{"name":"typescript","version":"5.0.0","main":"index.js"}`,
		"index.js":     index,
	} {
		if err := os.WriteFile(filepath.Join(pkg, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// AC-16, SR-33: with typescript only above the repository, in the fake
// home's .node_modules and .node_libraries, and on NODE_PATH, the analysis
// fails closed, naming the folders it searched, and none of the planted
// packages runs.
func TestTypeScriptLoadsOnlyFromInsideTheRepository(t *testing.T) {
	typeScriptFixture(t)
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	home := filepath.Join(base, "home")
	marker := filepath.Join(base, "planted-typescript-ran")
	for _, modules := range []string{
		filepath.Join(base, "node_modules"),
		filepath.Join(home, ".node_modules"),
		filepath.Join(home, ".node_libraries"),
		filepath.Join(base, "node-path"),
	} {
		plantTypeScript(t, modules, marker)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("NODE_PATH", filepath.Join(base, "node-path"))
	if err := os.MkdirAll(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "web", "package.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := TypeScript(root, toolpathtest.Trusted())
	t.Cleanup(a.Close)

	_, err := a.Analyze(t.Context(), "web/a.ts", []byte("export {}\n"))
	searched := []string{
		strconv.Quote(filepath.Join(root, "web", "node_modules", "typescript")),
		strconv.Quote(filepath.Join(root, "node_modules", "typescript")),
		"install the project's dependencies (npm ci)",
	}
	if err == nil || !strings.Contains(err.Error(), "the typescript package cannot be loaded for web/a.ts") {
		t.Fatalf("err = %v, want the analysis to fail closed", err)
	}
	for _, want := range searched {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to name %s", err, want)
		}
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("a typescript package outside the repository was loaded")
	}
}

// AC-16: a node_modules inside the repository that links elsewhere, as
// pnpm lays it out, counts as inside: where it stands is judged before the
// link is followed.
func TestTypeScriptLoadsThroughALinkedNodeModules(t *testing.T) {
	_, fixture := typeScriptFixture(t)
	root := repoWith(t, map[string]string{"web/package.json": "{}"})
	if err := os.Symlink(filepath.Join(fixture, "node_modules"), filepath.Join(root, "node_modules")); err != nil {
		t.Fatal(err)
	}
	a := TypeScript(root, toolpathtest.Trusted())
	t.Cleanup(a.Close)
	facts := run(t, a, "web/a.ts", "export function f() { return 1; }\n")
	if len(facts.Functions) != 1 {
		t.Fatalf("functions = %+v, want f", facts.Functions)
	}
}

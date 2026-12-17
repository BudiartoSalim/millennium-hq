package helperanalyzer

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
	"millennium-code-qc/internal/infrastructure/tsrelease"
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
	a := newTypeScript(t, root, toolpathtest.Trusted())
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
	a := newTypeScript(t, root, toolpathtest.Trusted())
	t.Cleanup(a.Close)
	facts := run(t, a, "web/a.ts", "export function f() { return 1; }\n")
	if len(facts.Functions) != 1 {
		t.Fatalf("functions = %+v, want f", facts.Functions)
	}
}

// AC-1: a package in the repository that claims a listed release with other
// files never runs: the analysis fails, naming the package, the version and
// the fix.
func TestTypeScriptThatIsNotTheReleaseNeverRuns(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "planted-typescript-ran")
	root := repoWith(t, map[string]string{"web/package.json": "{}"})
	plantTypeScript(t, filepath.Join(root, "node_modules"), marker)
	pkg := filepath.Join(root, "node_modules", "typescript")
	index, err := os.ReadFile(filepath.Join(pkg, "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lib/typescript.js", "lib/tsc.js", "lib/_tsc.js"} {
		if err := os.MkdirAll(filepath.Join(pkg, "lib"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pkg, filepath.FromSlash(name)), index, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"typescript","version":"6.0.3","main":"index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTypeScript(t, root, toolpathtest.Trusted(root))
	t.Cleanup(a.Close)
	_, err = a.Analyze(t.Context(), "web/a.ts", []byte("export {}\n"))
	if err == nil || !strings.Contains(err.Error(), `node_modules/typescript claims TypeScript "6.0.3"`) || !strings.Contains(err.Error(), "npm ci") {
		t.Fatalf("err = %v", err)
	}
	if _, err := a.Analyze(t.Context(), "web/b.ts", []byte("export {}\n")); err == nil {
		t.Fatal("the next file was analysed with the planted package")
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("the planted typescript package ran")
	}
}

// AC-2: the compiler API the helper loads is the engine's copy, out of the
// repository, checked before the helper first loads it: a damaged copy is
// made anew.
func TestTypeScriptHelperLoadsTheEnginesCopy(t *testing.T) {
	_, fixture := typeScriptFixture(t)
	root := repoWith(t, map[string]string{"web/package.json": "{}"})
	linkTypeScript(t, filepath.Join(root, "web"), fixture)
	compilers := tsrelease.New(root, toolpathtest.Trusted(root))
	t.Cleanup(func() { _ = compilers.Close() })
	api, err := (&typeScriptAPIs{root: root, compilers: compilers, loaded: map[string]bool{}}).api("web/src/a.ts")
	if err != nil {
		t.Fatal(err)
	}
	data := os.Getenv("CLAUDE_PLUGIN_DATA")
	if rel, err := filepath.Rel(data, api); err != nil || strings.HasPrefix(rel, "..") || filepath.Base(api) != "typescript.js" {
		t.Fatalf("the helper loads %s, not the copy in %s", api, data)
	}
	if err := os.WriteFile(api, []byte("planted"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := (&typeScriptAPIs{root: root, compilers: compilers, loaded: map[string]bool{}}).api("web/src/b.ts")
	if err != nil {
		t.Fatal(err)
	}
	genuine, err := os.ReadFile(filepath.Join(fixture, "node_modules", "typescript", "lib", "typescript.js"))
	if err != nil {
		t.Fatal(err)
	}
	if copied, err := os.ReadFile(again); err != nil || string(copied) != string(genuine) {
		t.Fatalf("the damaged copy was not made anew: %v", err)
	}
}

package buildtools

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// tsProject is a repository with the fixture's TypeScript linked in, as
// pnpm lays it out, and a project in web whose tsconfig.json sets options.
func tsProject(t *testing.T, options map[string]any, files map[string]string) string {
	t.Helper()
	return tsProjectWith(t, typeScriptFixture(t), options, files)
}

// tsProjectWith is tsProject with the TypeScript of fixture.
func tsProjectWith(t *testing.T, fixture string, options map[string]any, files map[string]string) string {
	t.Helper()
	compilerOptions := map[string]any{"strict": true, "noEmit": true, "types": []string{}}
	for k, v := range options {
		compilerOptions[k] = v
	}
	config, err := json.Marshal(map[string]any{"compilerOptions": compilerOptions})
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{"repo/web/tsconfig.json": string(config), "repo/web/src/a.ts": "export const n: number = 1;\n"}
	for name, content := range files {
		all["repo/"+name] = content
	}
	root := filepath.Join(repoWith(t, all), "repo")
	if err := os.Symlink(filepath.Join(fixture, "node_modules"), filepath.Join(root, "node_modules")); err != nil {
		t.Fatal(err)
	}
	return root
}

// listAll lists every file and folder under dir, but node_modules, and
// fails unless it saw the project's source, so that it cannot pass by
// seeing nothing.
func listAll(t *testing.T, dir string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.Name() == "node_modules" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil // the fixture's link, where SkipDir would skip the rest of its folder
		}
		found = append(found, p)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(found, func(p string) bool { return strings.HasSuffix(p, filepath.Join("web", "src", "a.ts")) }) {
		t.Fatalf("the listing misses web/src/a.ts: %q", found)
	}
	return found
}

// AC-6, SR-6: tsc writes no file at a place tsconfig.json names, inside the
// repository or outside it, and leaves no build-info file of its own.
func TestTypeCheckWritesNothingTsconfigNames(t *testing.T) {
	for _, at := range []string{"..", "./planted"} {
		root := tsProject(t, map[string]any{"incremental": true, "tsBuildInfoFile": at + "/a.tsbuildinfo", "generateTrace": at + "/trace"}, nil)
		before := listAll(t, filepath.Dir(root))
		issues, err := newTools(t, root, toolpathtest.Trusted(root)).TypeCheck(t.Context(), "web")
		if err != nil || len(issues) != 0 {
			t.Fatalf("%s: TypeCheck = %+v, %v", at, issues, err)
		}
		if after := listAll(t, filepath.Dir(root)); !slices.Equal(after, before) {
			t.Fatalf("%s: tsc wrote files: %q", at, after)
		}
	}
}

// buildInfoFolders are what the private place under data holds of tsc's
// build-info files.
func buildInfoFolders(t *testing.T, data string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(data, "typescript", "tsbuildinfo"))
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// SR-12, SR-12a (U-16, U-19): tsc's build-info file is the engine's, made
// in the private place of the copy for one run and removed after it, never
// in the temporary directory. A composite project cannot be checked
// without one, so tsc writes it on each of the two runs.
func TestTypeCheckLeavesNoBuildInfoFile(t *testing.T) {
	root := tsProject(t, map[string]any{"incremental": true, "composite": true}, map[string]string{"web/src/a.ts": "export const s: string = 1;\n"})
	data, tmp := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_PLUGIN_DATA", data)
	t.Setenv("TMPDIR", tmp)
	for run := range 2 {
		issues, err := newTools(t, root, toolpathtest.Trusted(root)).TypeCheck(t.Context(), "web")
		if err != nil || len(issues) != 1 || issues[0].Code != "TS2322" {
			t.Fatalf("run %d: TypeCheck = %+v, %v", run, issues, err)
		}
		if left := buildInfoFolders(t, data); len(left) != 0 {
			t.Fatalf("run %d left %v in the private place; want nothing", run, left)
		}
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Fatalf("the temporary directory holds %v, %v; want nothing made there", entries, err)
	}
}

// AC-2, SR-12 (U-16, QT-3): with neither private place usable, the type
// check blocks, naming each place, why and what to set, and makes no folder
// in the temporary directory.
func TestTypeCheckWithoutAPrivatePlaceBlocks(t *testing.T) {
	root := tsProject(t, nil, nil)
	temporary := filepath.Join(root, "tmp")
	if err := os.Mkdir(temporary, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_PLUGIN_DATA", filepath.Join(root, "pd"))
	for _, name := range []string{"XDG_CACHE_HOME", "HOME", "LocalAppData"} {
		t.Setenv(name, filepath.Join(root, "xc"))
	}
	t.Setenv("TMPDIR", temporary)
	_, err := newTools(t, root, toolpathtest.Trusted(root)).TypeCheck(t.Context(), "web")
	if err == nil || !strings.Contains(err.Error(), "no private place can be used: CLAUDE_PLUGIN_DATA, ") ||
		!strings.Contains(err.Error(), "is refused: its path leads through "+strconv.Quote(root)) || !strings.Contains(err.Error(), "set CLAUDE_PLUGIN_DATA") {
		t.Fatalf("TypeCheck with no private place: %v; want it blocked, naming each place, why and what to set", err)
	}
	if entries, err := os.ReadDir(temporary); err != nil || len(entries) != 0 {
		t.Fatalf("the temporary directory holds %v, %v; want nothing made there", entries, err)
	}
}

// SR-12a (U-19, SEC-1r2): no type check depends on what an earlier run
// left. c.ts imports a.ts only through b.ts's re-export, so with
// assumeChangesOnlyAffectDirectDependencies a build-info file kept from the
// first run would hide the type error a change to a.ts makes in c.ts on
// every run after; it is reported on the second run, on the newest and the
// oldest listed release.
func TestTypeCheckDependsOnNoEarlierRun(t *testing.T) {
	for _, release := range []struct{ name, fixture string }{
		{"newest", typeScriptFixture(t)},
		{"oldest", os.Getenv("MILLENNIUM_TYPESCRIPT_OLDEST")},
	} {
		t.Run(release.name, func(t *testing.T) {
			if release.fixture == "" {
				t.Skip("MILLENNIUM_TYPESCRIPT_OLDEST is not set; see tests/acceptance/README.md for the oldest TypeScript fixture")
			}
			options := map[string]any{"assumeChangesOnlyAffectDirectDependencies": true, "incremental": true, "composite": true, "declarationMap": true}
			root := tsProjectWith(t, release.fixture, options, map[string]string{
				"web/src/a.ts": "export function a(): number { return 1; }\n",
				"web/src/b.ts": "export * from './a';\n",
				"web/src/c.ts": "import { a } from './b';\n\n\nexport function c(): number { return a(); }\n",
			})
			t.Setenv("CLAUDE_PLUGIN_DATA", t.TempDir())
			if issues, err := newTools(t, root, toolpathtest.Trusted(root)).TypeCheck(t.Context(), "web"); err != nil || len(issues) != 0 {
				t.Fatalf("the first run: TypeCheck = %+v, %v; want a pass", issues, err)
			}
			if err := os.WriteFile(filepath.Join(root, "web", "src", "a.ts"), []byte("export function a(): string { return 'a'; }\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			issues, err := newTools(t, root, toolpathtest.Trusted(root)).TypeCheck(t.Context(), "web")
			if err != nil || len(issues) != 1 || issues[0].File != "web/src/c.ts" || issues[0].Line != 4 || issues[0].Code != "TS2322" {
				t.Fatalf("the second run: TypeCheck = %+v, %v; want TS2322 on web/src/c.ts:4", issues, err)
			}
		})
	}
}

// AC-6, SR-6: a build-info file in the repository that records no errors
// does not hide one. Run plainly, tsc trusts it, so the test would see it.
func TestTypeCheckTrustsNoBuildInfoFileOfTheRepository(t *testing.T) {
	root := tsProject(t, map[string]any{"incremental": true, "tsBuildInfoFile": "./.tsbuildinfo"}, map[string]string{"web/src/a.ts": "export const s: string = 1;\n"})
	plain := exec.Command("node", filepath.Join(root, "node_modules", "typescript", "lib", "_tsc.js"), "--noEmit", "-p", ".")
	plain.Dir = filepath.Join(root, "web")
	if out, err := plain.CombinedOutput(); err == nil || !strings.Contains(string(out), "TS2322") {
		t.Fatalf("the fixture has no type error: %v %s", err, out)
	}
	info := filepath.Join(root, "web", ".tsbuildinfo")
	forged := forge(t, info)
	again := exec.Command(plain.Path, plain.Args[1:]...)
	again.Dir = plain.Dir
	if out, err := again.CombinedOutput(); err != nil {
		t.Fatalf("the forged file does not fool tsc, so this test shows nothing: %v %s", err, out)
	}
	if err := os.WriteFile(info, forged, 0o644); err != nil {
		t.Fatal(err)
	}
	issues, err := newTools(t, root, toolpathtest.Trusted(root)).TypeCheck(t.Context(), "web")
	if err != nil || len(issues) != 1 || issues[0].Code != "TS2322" {
		t.Fatalf("TypeCheck with a forged build-info file = %+v, %v", issues, err)
	}
	if data, err := os.ReadFile(info); err != nil || string(data) != string(forged) {
		t.Fatalf("the repository's build-info file changed: %v", err)
	}
}

// AC-6: the oldest listed release type-checks a project that does not ask
// for incremental builds, although it refuses a build-info file without
// them (TS5069), and writes nothing a tsconfig.json names: it has no
// --generateTrace to switch off.
func TestTypeCheckRunsTheOldestRelease(t *testing.T) {
	oldest := os.Getenv("MILLENNIUM_TYPESCRIPT_OLDEST")
	if oldest == "" {
		t.Skip("MILLENNIUM_TYPESCRIPT_OLDEST is not set; see tests/acceptance/README.md for the oldest TypeScript fixture")
	}
	for _, options := range []map[string]any{{}, {"incremental": true, "tsBuildInfoFile": "../a.tsbuildinfo"}} {
		root := tsProjectWith(t, oldest, options, map[string]string{"web/src/a.ts": "export const s: string = 1;\n"})
		before := listAll(t, filepath.Dir(root))
		issues, err := newTools(t, root, toolpathtest.Trusted(root)).TypeCheck(t.Context(), "web")
		if err != nil || len(issues) != 1 || issues[0].Code != "TS2322" {
			t.Fatalf("%v: TypeCheck = %+v, %v", options, issues, err)
		}
		if after := listAll(t, filepath.Dir(root)); !slices.Equal(after, before) {
			t.Fatalf("%v: tsc wrote files: %q", options, after)
		}
	}
}

// forge rewrites the build-info file at path to record no errors, as
// TypeScript 5.6 and later write it, and returns what it wrote.
func forge(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]any
	if err := json.Unmarshal(data, &info); err != nil {
		t.Fatal(err)
	}
	state := info
	if program, ok := info["program"].(map[string]any); ok {
		state = program
	}
	if _, ok := state["semanticDiagnosticsPerFile"]; !ok {
		t.Fatalf("no recorded errors to remove in %s", data)
	}
	delete(state, "semanticDiagnosticsPerFile")
	delete(info, "errors")
	delete(info, "semanticErrors")
	forged, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, forged, 0o644); err != nil {
		t.Fatal(err)
	}
	return forged
}

// AC-4: an error in a declaration of the standard library is reported under
// the project's node_modules/typescript, never the engine's copy.
func TestTypeCheckNamesTheProjectsLibraryFile(t *testing.T) {
	root := tsProject(t, map[string]any{"lib": []string{"es5"}}, map[string]string{"web/src/globals.d.ts": "interface ReadonlyArray<T, U> { planted: U }\n"})
	issues, err := newTools(t, root, toolpathtest.Trusted(root)).TypeCheck(t.Context(), "web")
	if err != nil || len(issues) == 0 {
		t.Fatalf("TypeCheck = %+v, %v", issues, err)
	}
	var lib int
	for _, issue := range issues {
		if strings.HasPrefix(issue.File, "node_modules/typescript/lib/lib.es5.d.ts") {
			lib++
		} else if !strings.HasPrefix(issue.File, "web/") {
			t.Errorf("an issue on %s", issue.File)
		}
	}
	if lib == 0 {
		t.Fatalf("no issue on node_modules/typescript/lib/lib.es5.d.ts: %+v", issues)
	}
}

// AC-1: a package that claims a listed release with other files blocks
// TypeCheck and TSConfig, naming the package, the version and the fix,
// and none of it runs.
func TestTypeScriptThatIsNotTheReleaseNeverRuns(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	plant := "require('node:fs').writeFileSync(" + `"` + filepath.ToSlash(marker) + `"` + ", 'ran');\n"
	root := repoWith(t, map[string]string{
		"web/tsconfig.json":                         "{}",
		"node_modules/typescript/package.json":      `{"name":"typescript","version":"6.0.3","bin":{"tsc":"./bin/tsc"}}`,
		"node_modules/typescript/bin/tsc":           plant,
		"node_modules/typescript/lib/tsc.js":        plant,
		"node_modules/typescript/lib/_tsc.js":       plant,
		"node_modules/typescript/lib/typescript.js": plant,
	})
	tools := newTools(t, root, toolpathtest.Trusted(root))
	_, checkErr := tools.TypeCheck(t.Context(), "web")
	_, configErr := tools.TSConfig(t.Context(), "web")
	for _, err := range []error{checkErr, configErr} {
		if err == nil || !strings.Contains(err.Error(), `node_modules/typescript claims TypeScript "6.0.3"`) || !strings.Contains(err.Error(), "npm ci") {
			t.Errorf("err = %v", err)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a file of the package ran")
	}
}

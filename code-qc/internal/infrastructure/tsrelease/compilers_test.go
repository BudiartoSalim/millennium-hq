package tsrelease

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
	"millennium-code-qc/internal/infrastructure/tsrelease/tsreleasetest"
)

// inside reports whether path lies in dir.
func inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

// assertCopy fails unless dir holds exactly testRelease's files, as
// checkCopy and the test read them.
func assertCopy(t *testing.T, dir string) {
	t.Helper()
	if err := checkCopy(dir, testRelease("6.0.3")); err != nil {
		t.Fatal(err)
	}
	for name, content := range testFiles {
		if data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name))); err != nil || string(data) != content {
			t.Fatalf("%s in the copy: %q, %v", name, data, err)
		}
	}
}

// AC-2: the copy is kept in CLAUDE_PLUGIN_DATA when it is set, holding the
// release's files and nothing else, its package.json included, readable by
// its owner only.
func TestCopyIsKeptInThePluginsDataDirectory(t *testing.T) {
	data, _ := privateEnv(t, true, true)
	c, _ := testCompiler(t)
	if err := c.place(testBytes()); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(data, "typescript", "6.0.3"); c.dir != want {
		t.Fatalf("the copy is at %s, want %s", c.dir, want)
	}
	assertCopy(t, c.dir)
	if runtime.GOOS == "windows" {
		return
	}
	for _, p := range []string{filepath.Join(data, "typescript"), c.dir, filepath.Join(c.dir, "lib"), filepath.Join(c.dir, "lib", "_tsc.js")} {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: %v, %v; want it its owner's only", p, info.Mode(), err)
		}
	}
}

// AC-2, SR-4: a CLAUDE_PLUGIN_DATA inside the repository, or reached
// through it, holds no copy: the user cache directory does.
func TestCopyIsNeverKeptWhereAgentsWrite(t *testing.T) {
	_, cache := privateEnv(t, false, true)
	c, root := testCompiler(t)
	for _, data := range []string{filepath.Join(root, "data"), filepath.Join(t.TempDir(), "link")} {
		if strings.HasSuffix(data, "link") {
			if err := os.Symlink(root, data); err != nil {
				t.Fatal(err)
			}
			data = filepath.Join(data, "data")
		}
		t.Setenv("CLAUDE_PLUGIN_DATA", data)
		if err := c.place(testBytes()); err != nil {
			t.Fatal(err)
		}
		if !inside(c.dir, cache) || inside(c.dir, root) {
			t.Fatalf("CLAUDE_PLUGIN_DATA=%s: the copy is at %s, want it in the user cache directory %s", data, c.dir, cache)
		}
		if _, err := os.Stat(filepath.Join(root, "data")); err == nil {
			t.Fatalf("CLAUDE_PLUGIN_DATA=%s: a folder was made in the repository", data)
		}
	}
}

// AC-2, SR-12 (U-16): with neither private place, no copy is made: the
// error says why each place could not be used and what to set, and the
// temporary directory holds nothing.
func TestCopyWithoutAPrivatePlaceIsNotMade(t *testing.T) {
	privateEnv(t, false, false)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	c, _ := testCompiler(t)
	_, cacheErr := os.UserCacheDir()
	assertNoPlace(t, c.place(testBytes()), "CLAUDE_PLUGIN_DATA is not set", "the user cache directory is not known: "+cacheErr.Error())
	if c.dir != "" {
		t.Fatalf("the compiler runs from %s", c.dir)
	}
	assertEmpty(t, tmp, "with no private place")
}

// SR-4: before each run the copy is hashed again, and an entry that is not
// listed fails it too; it is made anew.
func TestReadyMakesADamagedCopyAnew(t *testing.T) {
	privateEnv(t, true, false)
	tests := map[string]func(t *testing.T, dir string){
		"a changed byte": func(t *testing.T, dir string) { changeByte(t, filepath.Join(dir, "lib", "_tsc.js")) },
		"a missing file": func(t *testing.T, dir string) { remove(t, filepath.Join(dir, "lib", "lib.d.ts")) },
		"a planted module": func(t *testing.T, dir string) {
			writeTree(t, dir, map[string]string{"lib/node_modules/@microsoft/typescript-etw/index.js": "x"})
		},
		"a package.json": func(t *testing.T, dir string) {
			writeTree(t, dir, map[string]string{"package.json": `{"type":"module"}`})
		},
		"a file replaced by a link": func(t *testing.T, dir string) {
			file := filepath.Join(dir, "lib", "typescript.js")
			remove(t, file)
			if err := os.Symlink(filepath.Join(t.TempDir(), "x"), file); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, damage := range tests {
		c, _ := testCompiler(t)
		if err := c.place(testBytes()); err != nil {
			t.Fatal(err)
		}
		placed := c.dir
		damage(t, c.dir)
		if err := checkCopy(c.dir, c.release); err == nil {
			t.Fatalf("%s: the damaged copy passes its check", name)
		}
		if err := c.Ready(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.dir != placed {
			t.Errorf("%s: the copy moved to %s", name, c.dir)
		}
		assertCopy(t, c.dir)
	}
}

// SR-4, SR-12: a copy that cannot be made anew where it was is made in the
// next private place; with none left, Ready fails and makes nothing in the
// temporary directory. A package that changed since fails too.
func TestReadyMovesTheCopyToTheNextPlace(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder its owner cannot write")
	}
	data, cache := privateEnv(t, true, true)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	c, _ := testCompiler(t)
	if err := c.place(testBytes()); err != nil {
		t.Fatal(err)
	}
	for _, place := range []string{filepath.Join(data, "typescript"), filepath.Join(cache, "millennium")} {
		mkdir(t, place)
		if err := os.Chmod(place, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(place, 0o700) })
	}
	changeByte(t, filepath.Join(c.dir, "lib", "_tsc.js"))
	if err := c.Ready(); err == nil || !strings.Contains(err.Error(), "no private place can be used") {
		t.Fatalf("Ready with neither place writable: %v", err)
	}
	assertEmpty(t, tmp, "with neither place writable")
	if err := os.Chmod(filepath.Join(cache, "millennium"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := c.Ready(); err != nil {
		t.Fatal(err)
	}
	if !inside(c.dir, cache) {
		t.Fatalf("the copy is at %s, want it in the user cache directory %s", c.dir, cache)
	}
	assertCopy(t, c.dir)
	changeByte(t, filepath.Join(c.dir, "lib", "_tsc.js"))
	changeByte(t, filepath.Join(c.pkg.path, "lib", "_tsc.js"))
	if err := c.Ready(); err == nil || !strings.Contains(err.Error(), "its content differs") {
		t.Fatalf("a package changed since: %v", err)
	}
}

// The copy is installed whole, replacing what was at its place.
func TestBuildCopyReplacesAnOldCopy(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "6.0.3")
	writeTree(t, dir, map[string]string{"lib/old.js": "old"})
	if err := buildCopy(dir, testRelease("6.0.3"), testBytes()); err != nil {
		t.Fatal(err)
	}
	assertCopy(t, dir)
	siblings, err := os.ReadDir(filepath.Dir(dir))
	if err != nil || len(siblings) != 1 {
		t.Fatalf("beside the copy: %v, %v; want nothing left of the build", siblings, err)
	}
	broken := testBytes()
	broken["lib/_tsc.js"] = []byte("planted")
	if err := buildCopy(dir, testRelease("6.0.3"), broken); err == nil {
		t.Fatal("a copy of bytes that are not the release's was made")
	}
	assertCopy(t, dir)
}

// Messages name the project's file, never the engine's copy.
func TestOriginalNamesTheProjectsFile(t *testing.T) {
	privateEnv(t, true, false)
	c, root := testCompiler(t)
	if err := c.place(testBytes()); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "web")
	writeTree(t, project, map[string]string{"a.ts": ""})
	relative, err := filepath.Rel(project, filepath.Join(c.lib, "lib.es5.d.ts"))
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "node_modules", "typescript", "lib", "lib.es5.d.ts")
	for _, printed := range []string{filepath.ToSlash(relative), filepath.Join(c.lib, "lib.es5.d.ts")} {
		if got, ok := c.Original(project, printed); !ok || got != want {
			t.Errorf("Original(%s) = %s, %v; want %s", printed, got, ok, want)
		}
	}
	for _, printed := range []string{"a.ts", "../node_modules/typescript/lib/lib.es5.d.ts", c.lib, filepath.Join(c.lib, "sub", "x.d.ts"), filepath.Join(c.dir, "x.d.ts")} {
		if got, ok := c.Original(project, printed); ok {
			t.Errorf("Original(%s) = %s; want no file of the copy", printed, got)
		}
	}
	if _, ok := c.Original(filepath.Join(root, "missing"), "x.d.ts"); ok {
		t.Error("a path relative to a folder that does not exist was mapped")
	}
}

func TestTscAndKnowsTrace(t *testing.T) {
	c := &Compiler{release: testRelease("4.0.2"), lib: "/copy/lib"}
	if c.Tsc() != filepath.Join("/copy/lib", "_tsc.js") || c.KnowsTrace() {
		t.Errorf("4.0.2 with _tsc.js: %s, %v", c.Tsc(), c.KnowsTrace())
	}
	c.release.Files = c.release.Files[1:]
	if c.Tsc() != filepath.Join("/copy/lib", "tsc.js") {
		t.Errorf("without _tsc.js: %s", c.Tsc())
	}
	for version, want := range map[string]bool{"4.0.8": false, "4.1.2": true, "4.9.5": true, "5.0.2": true, "6.0.3": true} {
		if got := (&Compiler{release: Release{Version: version}}).KnowsTrace(); got != want {
			t.Errorf("KnowsTrace(%s) = %v", version, got)
		}
	}
	if c.API() != filepath.Join("/copy/lib", "typescript.js") {
		t.Errorf("API = %s", c.API())
	}
}

// Find checks a package once per run: a second Find of it, from another
// folder too, gives the same answer, a failure included.
func TestFindChecksAPackageOnce(t *testing.T) {
	root, _ := testPackage(t, "6.0.99")
	writeTree(t, root, map[string]string{"web/a.ts": ""})
	compilers := New(root, toolpathtest.Trusted(root))
	_, first := compilers.Find(root)
	writeTree(t, root, map[string]string{"node_modules/typescript/package.json": `{"version":"6.0.3"}`})
	_, second := compilers.Find(filepath.Join(root, "web"))
	if first == nil || second != first {
		t.Fatalf("Find = %v, then %v; want the same error", first, second)
	}
	if _, err := New(root, toolpathtest.Trusted(root)).Find(filepath.Join(root, "web")); err == nil || !strings.Contains(err.Error(), "is not that release's") {
		t.Fatalf("a fresh run: %v; want the files checked against 6.0.3", err)
	}
	if _, err := New(t.TempDir(), toolpathtest.Trusted()).Find(t.TempDir()); err == nil {
		t.Fatal("a folder outside the repository was searched")
	}
}

// AC-1, AC-2: a genuine release is found, copied and run from the copy:
// tsc reports the listed version. Its command line would fit Windows.
func TestFindAndRunAGenuineRelease(t *testing.T) {
	fixture := os.Getenv("MILLENNIUM_TYPESCRIPT")
	if fixture == "" {
		t.Skip("MILLENNIUM_TYPESCRIPT is not set; see AGENTS.md for the vetted TypeScript test fixture")
	}
	data, _ := privateEnv(t, true, false)
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(fixture, "node_modules"), filepath.Join(root, "node_modules")); err != nil {
		t.Fatal(err)
	}
	compilers := New(root, toolpathtest.Trusted(root))
	compiler, err := compilers.Find(root)
	if err != nil {
		t.Fatal(err)
	}
	if !inside(compiler.Tsc(), data) || !inside(compiler.API(), data) {
		t.Fatalf("the compiler runs from %s and %s, not from a copy in %s", compiler.Tsc(), compiler.API(), data)
	}
	cmd, err := compiler.Command(t.Context(), root, "--version")
	if err != nil {
		t.Fatal(err)
	}
	tsreleasetest.AssertFitsWindows(t, cmd.Args)
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != "Version "+compiler.Version() {
		t.Fatalf("tsc --version = %q, %v", out, err)
	}
}

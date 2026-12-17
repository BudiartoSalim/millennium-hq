package tsrelease

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// testFiles are the files of the release testRelease makes.
var testFiles = map[string]string{
	"lib/lib.d.ts":      "/// <reference lib=\"es5\" />\n",
	"lib/lib.es5.d.ts":  "interface Array<T> { length: number }\n",
	"lib/tsc.js":        "require('./_tsc.js');\n",
	"lib/_tsc.js":       "process.stdout.write('tsc ran ' + JSON.stringify(process.argv.slice(2)));\n",
	"lib/typescript.js": "module.exports = { version: '6.0.3' };\n",
}

// testRelease is a release, as the list would hold it, of testFiles.
func testRelease(version string) Release {
	release := Release{Version: version}
	for _, name := range []string{"lib/_tsc.js", "lib/lib.d.ts", "lib/lib.es5.d.ts", "lib/tsc.js", "lib/typescript.js"} {
		release.Files = append(release.Files, File{Name: name, Size: int64(len(testFiles[name])), SHA256: sha256.Sum256([]byte(testFiles[name]))})
	}
	return release
}

// writeTree writes files, by slash-separated name, under dir.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// testPackage is a repository holding node_modules/typescript with the
// files of testRelease, claiming version.
func testPackage(t *testing.T, version string) (root string, p pkg) {
	t.Helper()
	root = t.TempDir()
	dir := filepath.Join(root, "node_modules", "typescript")
	writeTree(t, dir, testFiles)
	writeTree(t, dir, map[string]string{"package.json": `{"name":"typescript","version":"` + version + `"}`})
	return root, pkg{path: dir, display: "node_modules/typescript"}
}

// testBytes are the bytes of testRelease's files, by name.
func testBytes() map[string][]byte {
	files := map[string][]byte{}
	for name, content := range testFiles {
		files[name] = []byte(content)
	}
	return files
}

// testCompiler is a compiler of testRelease in the package of a new
// repository, whose agent-writable folder is the repository; it has no copy
// yet.
func testCompiler(t *testing.T) (*Compiler, string) {
	t.Helper()
	root, p := testPackage(t, "6.0.3")
	owner := New(root, toolpathtest.Trusted(root))
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	return &Compiler{pkg: p, release: testRelease("6.0.3"), owner: owner}, root
}

// privateEnv points CLAUDE_PLUGIN_DATA and the user cache directory at new
// folders, data and cache, and returns them; "" leaves one unset.
func privateEnv(t *testing.T, data, cache bool) (string, string) {
	t.Helper()
	var dataDir, cacheDir string
	if data {
		dataDir = t.TempDir()
	}
	t.Setenv("CLAUDE_PLUGIN_DATA", dataDir)
	if cache {
		cacheDir = t.TempDir()
		t.Setenv("XDG_CACHE_HOME", cacheDir)
		t.Setenv("HOME", cacheDir)
		t.Setenv("LocalAppData", cacheDir)
	} else {
		t.Setenv("XDG_CACHE_HOME", "")
		t.Setenv("HOME", "")
		t.Setenv("LocalAppData", "")
		t.Setenv("home", "")
	}
	return dataDir, cacheDir
}

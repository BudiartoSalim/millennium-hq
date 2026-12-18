package tsrelease

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
	"millennium-code-qc/internal/infrastructure/tsrelease/tsreleasetest"
)

// okScript is a script that answers ok.
const okScript = "process.stdout.write('ok');\n"

// keptScript is the file a script is kept in, in the private place under
// base: named by the SHA-256 of its bytes.
func keptScript(base, script string) string {
	sum := sha256.Sum256([]byte(script))
	return filepath.Join(base, "typescript", "scripts", hex.EncodeToString(sum[:])+".js")
}

// sized is code made size bytes long with a comment.
func sized(t *testing.T, code string, size int) string {
	t.Helper()
	if len(code)+3 > size {
		t.Fatalf("%q is longer than %d bytes", code, size)
	}
	return code + "\n//" + strings.Repeat("x", size-len(code)-3)
}

// scriptArg is the file the runner reads in a command of NodeCommand run
// with no arguments of its own, which ends with the file and its SHA-256.
func scriptArg(t *testing.T, cmd *starter.Cmd) string {
	t.Helper()
	args := cmd.Args
	if len(args) < 3 || args[len(args)-3] != "--" {
		t.Fatalf("the command does not end with the runner's arguments: %.300q", args)
	}
	return args[len(args)-2]
}

// runFails runs cmd, which must fail, and returns what it wrote to stderr.
func runFails(t *testing.T, cmd *starter.Cmd) string {
	t.Helper()
	out, err := cmd.Output()
	if err == nil {
		t.Fatalf("node ran the script: %q", out)
	}
	exit, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatal(err)
	}
	return string(exit.Stderr)
}

// AC-2: a script longer than a Windows command line holds runs, with its
// arguments where -e would give them, and the command line that starts it
// is far under the limit.
func TestALongScriptRuns(t *testing.T) {
	nodeForTest(t)
	script := "// " + strings.Repeat("a long comment ", 3000) + "\nprocess.stdout.write(JSON.stringify(process.argv.slice(1)));\n"
	if len(script) <= tsreleasetest.WindowsLimit {
		t.Fatalf("the script is %d bytes, which a Windows command line holds", len(script))
	}
	cmd, err := NodeCommand(t.Context(), toolpathtest.Trusted(), "", script, "a", "b c", "")
	if err != nil {
		t.Fatal(err)
	}
	tsreleasetest.AssertFitsWindows(t, cmd.Args)
	out, err := cmd.Output()
	if err != nil || string(out) != `["a","b c",""]` {
		t.Fatalf("the long script: %q, %v", out, err)
	}
}

// The script runs as strict code, as it did when it came after the guard
// on the command line: assigning an undeclared name fails.
func TestScriptRunsAsStrictCode(t *testing.T) {
	nodeForTest(t)
	cmd, err := NodeCommand(t.Context(), toolpathtest.Trusted(), "", "undeclared = 1;\nprocess.stdout.write('sloppy');\n")
	if err != nil {
		t.Fatal(err)
	}
	if stderr := runFails(t, cmd); !strings.Contains(stderr, "ReferenceError: undeclared is not defined") {
		t.Fatalf("stderr = %s", stderr)
	}
}

// AC-2, SR-4: the script is kept where a copy would be: in
// CLAUDE_PLUGIN_DATA, its owner's only, and never in one agents can write,
// where the user cache directory takes its place.
func TestScriptIsKeptWhereTheCopyWouldBe(t *testing.T) {
	data, cache := privateEnv(t, true, true)
	root := t.TempDir()
	tools := toolpathtest.Trusted(root)
	cmd, err := NodeCommand(t.Context(), tools, "", okScript)
	if err != nil {
		t.Fatal(err)
	}
	file := scriptArg(t, cmd)
	if file != keptScript(data, okScript) {
		t.Fatalf("the script is at %s, want %s", file, keptScript(data, okScript))
	}
	if runtime.GOOS != "windows" {
		for p, want := range map[string]os.FileMode{filepath.Dir(file): 0o700, file: 0o600} {
			if info, err := os.Stat(p); err != nil || info.Mode().Perm() != want {
				t.Errorf("%s: %v, %v; want %v", p, info.Mode(), err, want)
			}
		}
	}
	t.Setenv("CLAUDE_PLUGIN_DATA", filepath.Join(root, "data"))
	if cmd, err = NodeCommand(t.Context(), tools, "", okScript); err != nil {
		t.Fatal(err)
	}
	if file := scriptArg(t, cmd); file != keptScript(filepath.Join(cache, "millennium"), okScript) {
		t.Fatalf("with CLAUDE_PLUGIN_DATA in the repository, the script is at %s, want it in the user cache directory %s", file, cache)
	}
	if _, err := os.Stat(filepath.Join(root, "data")); err == nil {
		t.Fatal("a folder was made in the repository")
	}
}

// SR-4: a kept script that is not the engine's, however it differs, is
// written anew before node starts, and the engine's runs; one that cannot
// be written anew gives way to the next private place.
func TestAChangedScriptIsWrittenAnew(t *testing.T) {
	nodeForTest(t)
	for _, tt := range []struct {
		name    string
		change  func(t *testing.T, file, planted string)
		inCache bool
	}{
		{"other bytes", func(t *testing.T, file, planted string) { writeFile(t, file, planted) }, false},
		{"the same size", func(t *testing.T, file, planted string) { writeFile(t, file, sized(t, planted, len(okScript)+200)) }, false},
		{"missing", func(t *testing.T, file, _ string) { removeFile(t, file) }, false},
		{"a link", func(t *testing.T, file, planted string) { linkTo(t, file, planted) }, false},
		{"a folder", func(t *testing.T, file, _ string) { removeFile(t, file); mkdir(t, filepath.Join(file, "x")) }, true},
		{"a file for its folder", func(t *testing.T, file, _ string) {
			removeFile(t, filepath.Dir(file))
			writeFile(t, filepath.Dir(file), "")
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) { assertWrittenAnew(t, tt.change, tt.inCache) })
	}
}

// assertWrittenAnew changes the kept file of a script with change, and
// fails unless the next command has the script in a file again, in the
// plugin's data directory or, with inCache, in the user cache directory,
// before node starts, and runs it, not the changed file.
func assertWrittenAnew(t *testing.T, change func(t *testing.T, file, planted string), inCache bool) {
	t.Helper()
	data, cache := privateEnv(t, true, true)
	script := sized(t, okScript, len(okScript)+200)
	marker := filepath.Join(t.TempDir(), "ran")
	if _, err := NodeCommand(t.Context(), toolpathtest.Trusted(), "", script); err != nil {
		t.Fatal(err)
	}
	change(t, keptScript(data, script), plantedModule(marker))
	cmd, err := NodeCommand(t.Context(), toolpathtest.Trusted(), "", script)
	if err != nil {
		t.Fatal(err)
	}
	want := keptScript(data, script)
	if inCache {
		want = keptScript(filepath.Join(cache, "millennium"), script)
	}
	if file := scriptArg(t, cmd); file != want {
		t.Fatalf("the script is at %s, want %s", file, want)
	}
	if content, err := os.ReadFile(want); err != nil || string(content) != script {
		t.Fatalf("before node starts, the script's file holds %.80q (%v), not the script", content, err)
	}
	if out, err := cmd.Output(); err != nil || string(out) != "ok" {
		t.Fatalf("the script: %q, %v", out, err)
	}
	assertNotRun(t, marker, "the changed script")
}

// AC-2, SR-4: node runs the script only if the bytes it reads are the
// engine's, so a file changed after the engine checked it, even keeping its
// size, is refused, and its code never runs; so is a link, even to the
// script.
func TestNodeRefusesAScriptChangedAfterTheCheck(t *testing.T) {
	nodeForTest(t)
	script := sized(t, okScript, len(okScript)+200)
	for _, tt := range []struct {
		name   string
		change func(t *testing.T, file, planted string)
	}{
		{"other bytes", func(t *testing.T, file, planted string) { writeFile(t, file, planted) }},
		{"the same size", func(t *testing.T, file, planted string) { writeFile(t, file, sized(t, planted, len(script))) }},
		{"a link to the same bytes", func(t *testing.T, file, _ string) { linkTo(t, file, script) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			privateEnv(t, true, false)
			marker := filepath.Join(t.TempDir(), "ran")
			cmd, err := NodeCommand(t.Context(), toolpathtest.Trusted(), "", script)
			if err != nil {
				t.Fatal(err)
			}
			file := scriptArg(t, cmd)
			tt.change(t, file, plantedModule(marker))
			if stderr := runFails(t, cmd); !strings.Contains(stderr, file+" is not the one the engine wrote") {
				t.Fatalf("stderr = %s", stderr)
			}
			assertNotRun(t, marker, "a script changed after the check")
		})
	}
}

// AC-2, SR-12 (U-16, QT-3): with neither private place usable, node gets
// no script, and the error names each place, why and what to set; nothing
// is made in the temporary directory, or in the places in the repository.
func TestScriptWithoutAPrivatePlaceIsNotKept(t *testing.T) {
	root := t.TempDir()
	tmp := filepath.Join(root, "tmp")
	mkdir(t, tmp)
	t.Setenv("CLAUDE_PLUGIN_DATA", filepath.Join(root, "pd"))
	setCache(t, filepath.Join(root, "xc"))
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	_, err := NodeCommand(t.Context(), toolpathtest.Trusted(root), "", okScript)
	leads := "is refused: its path leads through " + strconv.Quote(root) + ", where agents can write"
	assertNoPlace(t, err,
		"CLAUDE_PLUGIN_DATA, "+strconv.QuoteToASCII(filepath.Join(root, "pd", "typescript"))+", "+leads,
		"the user cache directory, "+strconv.QuoteToASCII(cachePlace(t))+", "+leads)
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 {
		t.Fatalf("the repository holds %v (%v); want only its tmp", entries, err)
	}
	assertEmpty(t, tmp, "with no private place")
	other := t.TempDir()
	privateEnv(t, false, false)
	t.Setenv("TMPDIR", other)
	t.Setenv("TMP", other)
	_, err = NodeCommand(t.Context(), toolpathtest.Trusted(), "", okScript)
	_, cacheErr := os.UserCacheDir()
	assertNoPlace(t, err, "CLAUDE_PLUGIN_DATA is not set", "the user cache directory is not known: "+cacheErr.Error())
	assertEmpty(t, other, "with neither place set")
}

func assertEmpty(t *testing.T, dir, when string) {
	t.Helper()
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("%s, %s holds %v (%v)", when, dir, entries, err)
	}
}

func writeFile(t *testing.T, file, content string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func removeFile(t *testing.T, file string) {
	t.Helper()
	if err := os.RemoveAll(file); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}

// linkTo makes file a link to a new file holding content.
func linkTo(t *testing.T, file, content string) {
	t.Helper()
	target := filepath.Join(t.TempDir(), "target.js")
	writeFile(t, target, content)
	removeFile(t, file)
	if err := os.Symlink(target, file); err != nil {
		t.Fatal(err)
	}
}

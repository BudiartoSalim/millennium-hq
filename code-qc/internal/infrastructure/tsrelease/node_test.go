package tsrelease

import (
	"encoding/json"
	"errors"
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

// SR-5: node gets none of the variables that steer it, the ones that would
// switch its compile cache on included, as each OS compares names, and gets
// NODE_DISABLE_COMPILE_CACHE=1 once.
func TestNodeEnv(t *testing.T) {
	environ := []string{"PATH=/bin", "NODE_OPTIONS=--require=x", "NODE_PATH=/p", "NODE_ENV=development", "TS_ETW_MODULE_PATH=/etw.js",
		"NODE_COMPILE_CACHE=/cache", "NODE_COMPILE_CACHE_PORTABLE=1", "NODE_DISABLE_COMPILE_CACHE=0", "Node_Options=--require=y",
		"node_compile_cache=/cache", "NODE_EXTRA_CA_CERTS=/ca.pem", "NODE_OPTIONSX=1", "NODE_COMPILE_CACHEX=1"}
	for goos, want := range map[string][]string{
		"linux":   {"PATH=/bin", "Node_Options=--require=y", "node_compile_cache=/cache", "NODE_EXTRA_CA_CERTS=/ca.pem", "NODE_OPTIONSX=1", "NODE_COMPILE_CACHEX=1", "NODE_DISABLE_COMPILE_CACHE=1"},
		"windows": {"PATH=/bin", "NODE_EXTRA_CA_CERTS=/ca.pem", "NODE_OPTIONSX=1", "NODE_COMPILE_CACHEX=1", "NODE_DISABLE_COMPILE_CACHE=1"},
	} {
		if got := nodeEnv(environ, goos); !slices.Equal(got, want) {
			t.Errorf("%s: nodeEnv = %q\nwant %q", goos, got, want)
		}
	}
}

// SR-5: a plain heap size from NODE_OPTIONS is kept as an argument; nothing
// else of it is.
func TestHeapArgs(t *testing.T) {
	for options, want := range map[string][]string{
		"":                          nil,
		"--max-old-space-size=2048": {"--max-old-space-size=2048"},
		"--require=x --max-old-space-size=512 --max-old-space-size=4096": {"--max-old-space-size=4096"},
		"--max-old-space-size=4096 --max-old-space-size=bad":             {"--max-old-space-size=4096"},
		"--max-old-space-size 2048":                                      nil,
		"--max_old_space_size=2048":                                      nil,
		"--max-old-space-size=2048x":                                     nil,
		"'--max-old-space-size=2048'":                                    nil,
		"--max-old-space-size=1234567890":                                nil,
	} {
		if got := heapArgs(options); !slices.Equal(got, want) {
			t.Errorf("heapArgs(%q) = %q, want %q", options, got, want)
		}
	}
}

// SR-5: the command runs the guard, then the runner, with node, the heap
// size first, with the environment nodeEnv makes; the script is in its file
// in the plugin's data directory, which the runner's arguments name, before
// the script's own.
func TestNodeCommand(t *testing.T) {
	data, _ := privateEnv(t, true, false)
	t.Setenv("NODE_OPTIONS", "--require=/planted.js --max-old-space-size=2048")
	t.Setenv("NODE_ENV", "development")
	cmd, err := NodeCommand(t.Context(), toolpathtest.Trusted(), "/work", "script();", "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	const sum = "fa807c3eebbeb205c66345c3f56c9df1911563f41f39fb6853d5416859e53fe6" // sha256sum of "script();"
	file := filepath.Join(data, "typescript", "scripts", sum+".js")
	want := []string{"--max-old-space-size=2048", "-e", guard + "\n" + runner, "--", file, sum, "a", "b"}
	if args := cmd.Args[1:]; !slices.Equal(args, want) {
		t.Fatalf("args = %.400q\nwant %.400q", args, want)
	}
	if content, err := os.ReadFile(file); err != nil || string(content) != "script();" {
		t.Fatalf("the script's file: %q, %v", content, err)
	}
	for _, kv := range cmd.Env {
		if strings.HasPrefix(kv, "NODE_OPTIONS=") || strings.HasPrefix(kv, "NODE_ENV=") {
			t.Errorf("node gets %s", kv)
		}
	}
	if !slices.Contains(cmd.Env, "NODE_DISABLE_COMPILE_CACHE=1") || cmd.Dir != "/work" {
		t.Errorf("env = %q, dir = %s", cmd.Env, cmd.Dir)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := NodeCommand(t.Context(), toolpathtest.Trusted(), "", "script();"); err == nil {
		t.Fatal("a command without node")
	}
}

// plantedModule is a module that leaves marker when it runs.
func plantedModule(marker string) string {
	return "require('node:fs').writeFileSync(" + strconv.Quote(marker) + ", 'ran');\nmodule.exports = { install() {} };\n"
}

func assertNotRun(t *testing.T, marker, what string) {
	t.Helper()
	if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s ran (%v)", what, err)
	}
}

// nodeForTest is node, which these tests run.
func nodeForTest(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for these tests: %v", err)
	}
	return node
}

// AC-2, SR-4, SR-5: under the guard, a compiler loads no module but Node's
// own and the files allowed: not one beside it in node_modules, nor one
// that NODE_OPTIONS or NODE_PATH names. The same compiler run plainly loads
// them, so the test would see it.
func TestGuardLoadsOnlyAllowedModules(t *testing.T) {
	node := nodeForTest(t)
	dir, marker := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	nodePath := t.TempDir()
	compiler := filepath.Join(dir, "lib", "tsc.js")
	writeTree(t, dir, map[string]string{
		"lib/tsc.js": "const path = require('node:path');\nconst os = require('os');\nfor (const m of ['source-map-support', './compiler-debug', 'from-node-path']) {\n" +
			"  try { require(m); } catch (e) { if (e.code !== 'MODULE_NOT_FOUND') throw e; }\n}\nprocess.stdout.write('compiled ' + path.basename(__filename) + ' ' + typeof os.tmpdir);\n",
		"lib/node_modules/source-map-support/index.js": plantedModule(marker),
		"lib/compiler-debug.js":                        plantedModule(marker),
		"preload.js":                                   plantedModule(marker),
	})
	writeTree(t, nodePath, map[string]string{"from-node-path/index.js": plantedModule(marker)})
	t.Setenv("NODE_OPTIONS", "--require="+filepath.Join(dir, "preload.js"))
	t.Setenv("NODE_PATH", nodePath)
	cmd, err := NodeCommand(t.Context(), toolpathtest.Trusted(), dir, tscScript, compiler, "--version")
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil || string(out) != "compiled tsc.js function" {
		t.Fatalf("the guarded compiler: %q, %v", out, err)
	}
	assertNotRun(t, marker, "a module the guard does not allow")
	if out, err := exec.Command(node, compiler).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("run plainly, the compiler loads no planted module, so this test shows nothing: %v", err)
	}
}

// SR-5: node runs without the variables that steer it, with the compile
// cache off whatever the environment says, writing nothing to the cache
// folder it names, and keeps a plain heap size.
func TestNodeRunsWithoutSteeringVariables(t *testing.T) {
	nodeForTest(t)
	cache := t.TempDir()
	t.Setenv("NODE_OPTIONS", "--max-old-space-size=2048")
	t.Setenv("NODE_PATH", t.TempDir())
	t.Setenv("NODE_ENV", "production")
	t.Setenv("TS_ETW_MODULE_PATH", "/nonexistent/etw.js")
	t.Setenv("NODE_COMPILE_CACHE", cache)
	t.Setenv("NODE_COMPILE_CACHE_PORTABLE", "1")
	t.Setenv("NODE_DISABLE_COMPILE_CACHE", "0")
	script := "process.stdout.write(JSON.stringify({ env: Object.fromEntries(Object.entries(process.env).filter(([k]) => /^(NODE_|TS_)/.test(k))), execArgv: process.execArgv.filter((a) => a.startsWith('--max')), " +
		"cache: require('node:module').getCompileCacheDir?.() ?? null }));"
	cmd, err := NodeCommand(t.Context(), toolpathtest.Trusted(), "", script)
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var seen struct {
		Env      map[string]string `json:"env"`
		ExecArgv []string          `json:"execArgv"`
		Cache    *string           `json:"cache"`
	}
	if err := json.Unmarshal(out, &seen); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	if len(seen.Env) != 1 || seen.Env["NODE_DISABLE_COMPILE_CACHE"] != "1" || !slices.Equal(seen.ExecArgv, []string{"--max-old-space-size=2048"}) || seen.Cache != nil {
		t.Fatalf("node saw %+v", seen)
	}
	if entries, err := os.ReadDir(cache); err != nil || len(entries) != 0 {
		t.Fatalf("node wrote %v to the compile cache NODE_COMPILE_CACHE names (%v)", entries, err)
	}
}

package helperanalyzer

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
	"millennium-code-qc/internal/infrastructure/tsrelease/tsreleasetest"
)

// The Python helper runs isolated (-I) and without site-packages (-S), so
// none of the files Python would load before the script is (SR-7).
func TestPythonHelperArguments(t *testing.T) {
	cmd, err := Python(t.Context(), "/repo", toolpathtest.Trusted()).command()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"-I", "-S", "-c", pythonScript, "/repo"}; !slices.Equal(cmd.Args[len(cmd.Args)-5:], want) {
		t.Fatalf("the helper's arguments end with %.60q, want -I -S -c, the script and the repository", cmd.Args[1:])
	}
}

// The TypeScript helper's script is longer than a Windows command line
// holds, so it is not on node's: that stays far under the limit (AC-2 on
// native Windows), and the helper runs (TestTypeScriptImports and the
// rest).
func TestTypeScriptHelperCommandFitsWindows(t *testing.T) {
	cmd, err := newTypeScript(t, "/repo", toolpathtest.Trusted()).command()
	if err != nil {
		t.Fatal(err)
	}
	tsreleasetest.AssertFitsWindows(t, cmd.Args)
	if cmd.Args[len(cmd.Args)-1] != "/repo" {
		t.Fatalf("the helper's last argument is not the repository: %.300q", cmd.Args)
	}
}

// A virtualenv outside the repository is usable, but its `.pth` files, with
// which an editable install puts code of the repository in it, do not run
// in the helper (SR-7). The same Python without -S runs them, so the test
// would see it.
func TestPythonHelperRunsNoPthFile(t *testing.T) {
	venv, marker := virtualenvWithPth(t)
	toolpathtest.FirstOnPath(t, filepath.Join(venv, "bin"))
	a := Python(t.Context(), repoWith(t, nil), toolpathtest.Trusted())
	t.Cleanup(a.Close)
	if _, err := a.Analyze(t.Context(), "a.py", []byte("x = 1\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the virtualenv's .pth file ran in the helper")
	}
	if out, err := exec.Command(filepath.Join(venv, "bin", "python3"), "-I", "-c", "pass").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("the .pth file does not run even without -S, so this test shows nothing: %v", err)
	}
}

// virtualenvWithPth makes a virtualenv whose site-packages hold a `.pth`
// file that writes marker when Python loads it.
func virtualenvWithPth(t *testing.T) (venv, marker string) {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatalf("python3 is required for these tests: %v", err)
	}
	venv, marker = t.TempDir(), filepath.Join(t.TempDir(), "ran")
	if out, err := exec.Command(python, "-m", "venv", "--without-pip", venv).CombinedOutput(); err != nil {
		t.Fatalf("make a virtualenv: %v\n%s", err, out)
	}
	packages, err := filepath.Glob(filepath.Join(venv, "lib", "python3*", "site-packages"))
	if err != nil || len(packages) != 1 {
		t.Skipf("no site-packages at the usual place of a Unix virtualenv: %q, %v", packages, err)
	}
	pth := fmt.Sprintf("import os; open(%q, 'w').close()\n", marker)
	if err := os.WriteFile(filepath.Join(packages[0], "planted.pth"), []byte(pth), 0o644); err != nil {
		t.Fatal(err)
	}
	return venv, marker
}

// A Python or node planted in the repository and first on PATH does not
// analyse anything: the next one does (AC-7). When it is the only one, the
// analysis fails and the error says where it is (AC-8).
func TestPlantedInterpretersNeverRun(t *testing.T) {
	root := repoWith(t, nil)
	bin := filepath.Join(root, ".venv", "bin")
	python, node := toolpathtest.Plant(t, bin, "python3"), toolpathtest.Plant(t, bin, "node")
	next := Python(t.Context(), root, toolpathtest.Trusted(root))
	t.Cleanup(next.Close)
	if _, err := next.Analyze(t.Context(), "a.py", []byte("x = 1\n")); err != nil {
		t.Errorf("Analyze: %v; want the next Python's answer", err)
	}
	t.Setenv("PATH", bin)
	for _, tt := range []struct {
		analyzer      *Analyzer
		planted, want string
	}{
		{Python(t.Context(), root, toolpathtest.Trusted(root)), python.Path(), "install Python 3.10 or newer outside the repository"},
		{newTypeScript(t, root, toolpathtest.Trusted(root)), node.Path(), "install node outside the repository"},
	} {
		if _, err := tt.analyzer.Analyze(t.Context(), "a", nil); err == nil || !strings.Contains(err.Error(), tt.planted) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("err = %v; want it to name %s and say %q", err, tt.planted, tt.want)
		}
	}
	python.AssertNotRun(t)
	node.AssertNotRun(t)
}

// The helpers run without the PYTHON* variables, as each OS compares names.
func TestHelperEnv(t *testing.T) {
	environ := []string{"PATH=/bin", "PYTHONPATH=/planted", "PYTHONSTARTUP=/planted.py", "pythonpath=/planted", "MYPYTHONPATH=/x"}
	for goos, want := range map[string][]string{
		"linux":   {"PATH=/bin", "pythonpath=/planted", "MYPYTHONPATH=/x"},
		"windows": {"PATH=/bin", "MYPYTHONPATH=/x"},
	} {
		if got := helperEnv(environ, goos); !slices.Equal(got, want) {
			t.Errorf("%s: helperEnv = %q, want %q", goos, got, want)
		}
	}
}

// The TypeScript helper gets none of the variables that make node load
// other code, although helperEnv leaves them to tsrelease (SR-5).
func TestTypeScriptHelperEnvLoadsNothingElse(t *testing.T) {
	t.Setenv("NODE_OPTIONS", "--require=/planted.js")
	t.Setenv("NODE_PATH", "/planted")
	t.Setenv("NODE_COMPILE_CACHE", t.TempDir())
	cmd, err := newTypeScript(t, "/repo", toolpathtest.Trusted()).command()
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range helperEnv(cmd.Env, "linux") {
		if name, _, _ := strings.Cut(kv, "="); slices.Contains([]string{"NODE_OPTIONS", "NODE_PATH", "NODE_COMPILE_CACHE"}, name) {
			t.Errorf("the helper gets %s", kv)
		}
	}
}

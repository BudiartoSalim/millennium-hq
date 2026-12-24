package testrunner

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/goenv/fakego"
	"millennium-code-qc/internal/infrastructure/toolpath"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// With a virtualenv of the repository active, the Python suite runs with
// its interpreter and the user's PATH, though no trusted tool may come from
// there (AC-9).
func TestPythonSuiteRunsWithTheActiveVirtualenv(t *testing.T) {
	root := repoWith(t, map[string]string{"tests/test_x.py": "import unittest\n\n\nclass T(unittest.TestCase):\n    def test_x(self):\n        pass\n"})
	system := pythonCommand(t)[0]
	bin, ran := filepath.Join(root, ".venv", "bin"), filepath.Join(t.TempDir(), "path")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	interpreter := fmt.Sprintf("#!/bin/sh\nprintf %%s \"$PATH\" > '%s'\nexec '%s' \"$@\"\n", ran, system)
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte(interpreter), 0o755); err != nil {
		t.Fatal(err)
	}
	toolpathtest.FirstOnPath(t, bin)
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skipf("the interpreter is a shell script: %v", err)
	}
	result, err := New(root, toolpath.ProjectPython(), nil).PythonTest(t.Context(), "")
	if err != nil || result.Failed {
		t.Fatalf("PythonTest = %+v, %v", result, err)
	}
	if path, err := os.ReadFile(ran); err != nil || string(path) != os.Getenv("PATH") {
		t.Fatalf("the virtualenv's interpreter got PATH %q, %v; want the user's %q", path, err, os.Getenv("PATH"))
	}
}

// go test runs the pinned toolchain's go, never one planted in the
// repository, and gives the tests the user's whole environment, the
// repository's folders on PATH included (AC-7, AC-9, SR-11e).
func TestGoTestRunsThePinnedGoWithTheUsersPath(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n"})
	toolchain, out := fakego.InstallRecording(t)
	planted := toolpathtest.Plant(t, filepath.Join(root, ".venv", "bin"), "go")
	plantedSwitch := toolpathtest.Plant(t, filepath.Join(root, ".venv", "bin"), "go1.99.0")
	_, _ = New(root, nil, &fakego.Pinned{Toolchain: toolchain}).GoTest(t.Context(), "", fakego.Run(t)) // the fake writes no coverage profile
	if got, want := fakego.Recorded(t, out), pinnedEnviron(toolchain); !slices.Equal(got, want) {
		t.Errorf("go test got the environment\n%q\nwant the engine's, pinned\n%q", got, want)
	}
	if !strings.HasPrefix(os.Getenv("PATH"), filepath.Dir(planted.Path())) {
		t.Fatalf("PATH = %s; want the repository's folder first, as the user has it", os.Getenv("PATH"))
	}
	planted.AssertNotRun(t)
	plantedSwitch.AssertNotRun(t)
}

// With a real go, a planted go1.99.0 that go.mod asks for, first on the
// user's PATH, does not run in go test: the pick, with a PATH of trusted
// folders, cannot find it, and nothing is downloaded (AC-16, SR-11e).
func TestGoTestNeverRunsAPlantedToolchain(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.99.0\n", "a_test.go": "package m\n"})
	planted := toolpathtest.Plant(t, filepath.Join(root, ".venv", "bin"), "go1.99.0")
	t.Setenv("GOTOOLCHAIN", "auto")
	t.Setenv("GOPROXY", "off")
	if _, err := goRunner(t, root, root).GoTest(t.Context(), "", trustedRun(t, root, root)); err == nil || !strings.Contains(err.Error(), "go1.99.0") {
		t.Errorf("GoTest: %v; want no toolchain for go1.99.0", err)
	}
	planted.AssertNotRun(t)
}

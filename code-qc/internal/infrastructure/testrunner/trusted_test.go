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
	result, err := New(root, toolpath.ProjectPython(), toolpathtest.Trusted(root)).PythonTest(t.Context(), "")
	if err != nil || result.Failed {
		t.Fatalf("PythonTest = %+v, %v", result, err)
	}
	if path, err := os.ReadFile(ran); err != nil || string(path) != os.Getenv("PATH") {
		t.Fatalf("the virtualenv's interpreter got PATH %q, %v; want the user's %q", path, err, os.Getenv("PATH"))
	}
}

// go test is run by a trusted go, never one planted in the repository, and
// gives the tests the user's whole environment, the repository's folders on
// PATH included (AC-7, AC-9).
func TestGoTestRunsATrustedGoWithTheUsersPath(t *testing.T) {
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n"})
	out := fakego.InstallRecording(t)
	planted := toolpathtest.Plant(t, filepath.Join(root, ".venv", "bin"), "go")
	_, _ = New(root, nil, toolpathtest.Trusted(root)).GoTest(t.Context(), "") // the fake writes no coverage profile
	if got, want := fakego.Recorded(t, out), fakego.WithoutPWD(os.Environ()); !slices.Equal(got, want) {
		t.Errorf("go test got the environment\n%q\nwant the engine's\n%q", got, want)
	}
	t.Setenv("PATH", filepath.Dir(planted.Path()))
	if _, err := New(root, nil, toolpathtest.Trusted(root)).GoTest(t.Context(), ""); err == nil || !strings.Contains(err.Error(), planted.Path()) {
		t.Errorf("err = %v; want it to say where the planted go is", err)
	}
	planted.AssertNotRun(t)
}

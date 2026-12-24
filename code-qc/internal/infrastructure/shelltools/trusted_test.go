package shelltools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// A bash or shellcheck planted in the repository and first on PATH does not
// answer for the real one (AC-7), and when it is the only one, neither
// runs and the error says where it is (AC-8).
func TestPlantedShellToolsNeverRun(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "bad.sh"), []byte("#!/bin/sh\nif true; then\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, ".venv", "bin")
	bash, shellcheck := toolpathtest.Plant(t, bin, "bash"), toolpathtest.Plant(t, bin, "shellcheck")
	tools := New(root, toolpathtest.Trusted(root))
	if issues, err := tools.Syntax(t.Context(), "bad.sh"); err != nil || len(issues) == 0 || !strings.Contains(issues[0].Message, "syntax error") {
		t.Errorf("Syntax = %+v, %v; want the next bash's answer", issues, err)
	}
	if issues, err := tools.Lint(t.Context(), "bad.sh", ""); err != nil || len(issues) == 0 {
		t.Errorf("Lint = %+v, %v; want the next shellcheck's answer", issues, err)
	}
	t.Setenv("PATH", bin)
	only := New(root, toolpathtest.Trusted(root))
	if _, err := only.Syntax(t.Context(), "bad.sh"); err == nil || !strings.Contains(err.Error(), bash.Path()) {
		t.Errorf("Syntax: err = %v; want it to say where the planted bash is", err)
	}
	if _, err := only.Lint(t.Context(), "bad.sh", ""); err == nil || !strings.Contains(err.Error(), shellcheck.Path()) {
		t.Errorf("Lint: err = %v; want it to say where the planted shellcheck is", err)
	}
	bash.AssertNotRun(t)
	shellcheck.AssertNotRun(t)
}

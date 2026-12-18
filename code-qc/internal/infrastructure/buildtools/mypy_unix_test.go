//go:build unix

package buildtools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// A mypy that a signal ended gave no answer: its status, -1, is not 0 or
// 1, findings, but the run is an error, never a pass (SR-22b).
func TestMypyEndedByASignalFails(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "mypy"), []byte("#!/bin/sh\nkill -9 $$\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	toolpathtest.FirstOnPath(t, bin)
	root := repoWith(t, map[string]string{"pkg/a.py": "x = 1\n"})
	issues, err := newTools(t, root, toolpathtest.Trusted()).Mypy(t.Context(), "", []string{"pkg/a.py"})
	if err == nil || !strings.Contains(err.Error(), "mypy could not run") || !strings.Contains(err.Error(), "signal") {
		t.Fatalf("Mypy = %v, %v, want a failure naming the signal", issues, err)
	}
}

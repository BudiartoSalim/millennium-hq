//go:build unix

package shelltools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// fakeTool puts a program name on PATH, ahead of the real one, that runs
// body with /bin/sh.
func fakeTool(t *testing.T, name, body string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	toolpathtest.FirstOnPath(t, bin)
}

// A bash -n that a signal ended said nothing about the script: an error,
// not a syntax issue (SR-22b).
func TestSyntaxEndedByASignalIsAnError(t *testing.T) {
	fakeTool(t, "bash", "kill -9 $$")
	issues, err := scripts(t, map[string]string{"a.sh": "echo hi\n"}).Syntax(t.Context(), "a.sh")
	if !errors.As(err, new(*starter.SignalError)) || issues != nil {
		t.Fatalf("Syntax = %+v, %v, want the signal's error", issues, err)
	}
}

// A shellcheck that printed its report and then hung reached its deadline:
// an error, not the report (SR-22b).
func TestLintPastTheDeadlineIsAnError(t *testing.T) {
	fakeTool(t, "shellcheck", `printf '{"comments":[]}'; sleep 600`)
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	issues, err := scripts(t, map[string]string{"a.sh": "echo hi\n"}).Lint(ctx, "a.sh", "")
	if !errors.As(err, new(*starter.TimeoutError)) || issues != nil || !strings.Contains(err.Error(), `"shellcheck" did not finish`) {
		t.Fatalf("Lint = %+v, %v, want a timeout naming shellcheck", issues, err)
	}
}

//go:build unix

package testrunner

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/starter"
)

// within fails the test unless read returns within a few seconds: a read
// that opens a named pipe plainly waits for a writer that never comes.
func within(t *testing.T, read func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- read() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("the read waits on a named pipe")
		return nil
	}
}

// go.mod is read through the one opener: a named pipe there is refused
// at once (SR-20a, U-23, H-5).
func TestModulePathNeverWaitsOnAPipe(t *testing.T) {
	root := t.TempDir()
	if err := makeFIFO(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
	err := within(t, func() error { _, err := New(root, nil, nil).modulePath(""); return err })
	if err == nil || !strings.Contains(err.Error(), "found a named pipe") {
		t.Fatalf("modulePath = %v, want the named pipe refused", err)
	}
}

// The lcov report is read through the one opener too: a named pipe the
// test command left there is refused at once (SR-20a, U-23, H-5).
func TestLCOVReportNeverWaitsOnAPipe(t *testing.T) {
	root := repoWith(t, map[string]string{"web/run.sh": "#!/bin/sh\nmkdir -p coverage && mkfifo coverage/lcov.info\n"})
	err := within(t, func() error {
		_, err := New(root, nil, nil).Command(t.Context(), "web", domain.TestRecipe{Command: []string{"sh", "run.sh"}, LCOV: "coverage/lcov.info"})
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "found a named pipe") {
		t.Fatalf("Command = %v, want the named pipe refused", err)
	}
}

// A suite that a signal ended or that reached its deadline gave no
// result: an error, never a failed run with an exit status (SR-22b).
func TestSuiteThatDidNotEndByItselfIsAnError(t *testing.T) {
	root := repoWith(t, map[string]string{"web/killed.sh": "#!/bin/sh\nkill -9 $$\n", "web/hangs.sh": "#!/bin/sh\nsleep 600\n"})
	runner := New(root, nil, nil)
	_, err := runner.Command(t.Context(), "web", domain.TestRecipe{Command: []string{"sh", "killed.sh"}, LCOV: "coverage/lcov.info"})
	if !errors.As(err, new(*starter.SignalError)) {
		t.Fatalf("a killed suite = %v, want the signal's error", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	_, err = runner.Command(ctx, "web", domain.TestRecipe{Command: []string{"sh", "hangs.sh"}, LCOV: "coverage/lcov.info"})
	if !errors.As(err, new(*starter.TimeoutError)) {
		t.Fatalf("a hanging suite = %v, want a timeout", err)
	}
}

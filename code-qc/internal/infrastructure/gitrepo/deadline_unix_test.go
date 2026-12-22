//go:build unix

package gitrepo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"millennium-code-qc/internal/infrastructure/starter"
)

// deadlineForTests is how long the git calls of these tests may run: long
// enough for a git that answers, short enough to wait for one that does
// not.
const deadlineForTests = 1500 * time.Millisecond

// openBefore is Open with ctx ending after deadlineForTests.
func openBefore(t *testing.T, dir string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), deadlineForTests)
	defer cancel()
	_, err := Open(ctx, dir)
	return err
}

// stalledGit puts first on PATH a git that tells its version and, asked
// anything else, says on stderr that it is in no repository and then
// waits without end, as a git waiting on a named pipe does.
func stalledGit(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\nif [ \"$*\" = \"${*%version}\" ]; then\n" +
		"  echo 'fatal: not a git repository (or any of the parent directories): .git' >&2\n  exec sleep 600\nfi\necho 'git version 2.53.0'\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A git stopped at its deadline gave no answer: what it printed before,
// "not a git repository" included, is never read as one, so a folder in
// no repository is not taken for one while git hangs (SR-22b).
func TestAGitStoppedAtItsDeadlineIsNoAnswer(t *testing.T) {
	isolateGit(t)
	dir := elsewhere(t)
	stalledGit(t)
	start := time.Now()
	err := openBefore(t, dir)
	if took := time.Since(start); took > deadlineForTests+starter.WaitDelay+time.Second {
		t.Errorf("Open took %s, past the deadline and the wait delay", took)
	}
	var timeout *starter.TimeoutError
	if errors.Is(err, ErrNotRepository) || !errors.As(err, &timeout) {
		t.Fatalf("err = %v, want git's timeout, never ErrNotRepository", err)
	}
	if timeout.Program != "git" || !strings.Contains(err.Error(), "rev-parse") {
		t.Fatalf("the timeout names %q: %v", timeout.Program, err)
	}
}

// A git that waits on a named pipe among git's own files reaches its
// deadline, and the message names the pipe: in the main checkout, and in
// a linked worktree, whose `.git` is a file and whose HEAD lies in the
// common directory's records (SR-22g).
func TestAGitTimeoutNamesThePipeAmongGitsFiles(t *testing.T) {
	main, linked, _ := worktreeRepo(t)
	tests := []struct{ name, dir, pipe string }{
		{"main checkout", main, filepath.Join(main, ".git", "HEAD")},
		{"linked worktree", linked, filepath.Join(main, ".git", "worktrees", "agent", "HEAD")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.Remove(tt.pipe); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(tt.pipe, 0o644); err != nil {
				t.Skipf("cannot create a named pipe here: %v", err)
			}
			err := openBefore(t, tt.dir)
			var timeout *starter.TimeoutError
			if !errors.As(err, &timeout) || !strings.Contains(err.Error(), tt.pipe+`" is a named pipe`) {
				t.Fatalf("err = %v, want a timeout naming %s", err, tt.pipe)
			}
		})
	}
}

// QT-1: a `git version` that reaches its deadline gave no answer: Open
// fails with that call's timeout, naming the deadline it was given, and
// never takes it for an older git, whose next call would then be reported
// with no time left ("within 0s").
func TestAGitVersionTimeoutIsNotAnOlderGit(t *testing.T) {
	isolateGit(t)
	dir := elsewhere(t)
	gitT(t, dir, "init", "-q", "-b", "main")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nif [ \"$*\" != \"${*%version}\" ]; then exec sleep 600; fi\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	err = openBefore(t, dir)
	var timeout *starter.TimeoutError
	if !errors.As(err, &timeout) || !slices.Equal(timeout.Args[len(timeout.Args)-1:], []string{"version"}) {
		t.Fatalf("err = %v, want the timeout of git version", err)
	}
	if strings.Contains(err.Error(), "rev-parse") || strings.Contains(err.Error(), "within 0s") || timeout.Deadline < deadlineForTests/2 {
		t.Fatalf("err = %v (deadline %s), want git version named with the deadline it had", err, timeout.Deadline)
	}
}

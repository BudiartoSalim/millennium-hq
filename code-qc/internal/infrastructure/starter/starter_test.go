package starter

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// shortLimit is the limit of a program that is to reach it.
const shortLimit = 300 * time.Millisecond

// No program gets the engine's stdin, stdout or stderr: a command has none
// of them, and Start refuses each (SR-22d).
func TestCommandInheritsNoStdio(t *testing.T) {
	cmd := childCommand(t.Context(), "exit3")
	if cmd.Stdin != nil || cmd.Stdout != nil || cmd.Stderr != nil {
		t.Fatalf("a command has stdio %v %v %v, want the null device for each", cmd.Stdin, cmd.Stdout, cmd.Stderr)
	}
	for _, give := range []func(*Cmd){
		func(c *Cmd) { c.Stdin = os.Stdin },
		func(c *Cmd) { c.Stdout = os.Stdout },
		func(c *Cmd) { c.Stderr = os.Stderr },
		func(c *Cmd) { c.Stdout = os.Stderr },
	} {
		cmd := childCommand(t.Context(), "exit3")
		give(cmd)
		if err := cmd.Start(); err == nil || !strings.Contains(err.Error(), "would share the engine's stdin, stdout or stderr") {
			t.Errorf("Start with the engine's stdio = %v, want a refusal", err)
		}
		if cmd.Process != nil {
			t.Error("the refused program was started")
		}
	}
}

// A program that exits by itself has its exit status, which its caller
// reads as an answer.
func TestRunGivesTheExitStatus(t *testing.T) {
	err := childCommand(t.Context(), "exit3").Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
		t.Fatalf("Run = %v, want exit status 3", err)
	}
}

// A program that reaches its limit is a timeout, never its exit status
// nor what it printed (SR-22b): this one says what git says outside a
// repository.
func TestLimitIsATimeoutNotAnAnswer(t *testing.T) {
	cmd := childCommand(t.Context(), "fatal-then-sleep")
	cmd.Limit = shortLimit
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var timeout *TimeoutError
	if !errors.As(err, &timeout) {
		t.Fatalf("Run = %v, want a timeout", err)
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		t.Fatalf("a timeout carries exit status %d, which a caller could read as an answer", exitErr.ExitCode())
	}
	if !errors.Is(err, context.DeadlineExceeded) || timeout.Deadline != shortLimit || timeout.Program != filepath.Base(os.Args[0]) {
		t.Fatalf("timeout = %+v, want %s naming the program", timeout.ProgramTimeout, shortLimit)
	}
	if !strings.Contains(err.Error(), "did not finish within 300ms") {
		t.Fatalf("message %q does not give the deadline", err)
	}
}

// The context's deadline, when sooner than the limit, is the program's.
func TestContextDeadlineIsATimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), shortLimit)
	defer cancel()
	start := time.Now()
	err := childCommand(ctx, "sleep").Run()
	var timeout *TimeoutError
	if !errors.As(err, &timeout) || timeout.Deadline > shortLimit || timeout.Deadline <= 0 {
		t.Fatalf("Run = %v, want a timeout within %s", err, shortLimit)
	}
	if elapsed := time.Since(start); elapsed > shortLimit+WaitDelay {
		t.Fatalf("Run took %s", elapsed)
	}
}

// An interrupted engine stops its programs, and that is no timeout and no
// answer either.
func TestCancelledContextStopsTheProgram(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cmd := childCommand(ctx, "sleep")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	cancel()
	err := cmd.Wait()
	var stopped *StoppedError
	if !errors.As(err, &stopped) || !errors.Is(err, context.Canceled) || errors.As(err, new(*TimeoutError)) {
		t.Fatalf("Wait = %v, want stopped because the context was cancelled", err)
	}
}

// A context that ended already starts nothing.
func TestEndedContextStartsNothing(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	cmd := childCommand(ctx, "sleep")
	err := cmd.Start()
	if !errors.As(err, new(*TimeoutError)) || cmd.Process != nil {
		t.Fatalf("Start = %v with process %v, want a timeout and nothing started", err, cmd.Process)
	}
}

// KillAll stops every running program, and starts no more (SR-22c).
func TestKillAllStopsEveryProgramAndStartsNoMore(t *testing.T) {
	withFreshRegistry(t)
	first, second := childCommand(t.Context(), "sleep"), childCommand(t.Context(), "sleep")
	for _, cmd := range []*Cmd{first, second} {
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
	}
	killed := KillAll()
	if len(killed) != 2 || killed[0].Program != filepath.Base(os.Args[0]) || killed[0].Deadline != Cap {
		t.Fatalf("KillAll killed %+v, want both programs, each with its deadline", killed)
	}
	for _, cmd := range []*Cmd{first, second} {
		if err := cmd.Wait(); !errors.Is(err, ErrStopped) || !errors.As(err, new(*StoppedError)) {
			t.Errorf("Wait = %v, want stopped by KillAll", err)
		}
	}
	late := childCommand(t.Context(), "exit3")
	if err := late.Start(); !errors.Is(err, ErrStopped) || late.Process != nil {
		t.Fatalf("Start after KillAll = %v, want refused", err)
	}
	if killed := KillAll(); len(killed) != 0 {
		t.Fatalf("KillAll again killed %+v, want nothing", killed)
	}
}

// Kill stops one program; its Wait says so.
func TestKillStopsTheProgram(t *testing.T) {
	cmd := childCommand(t.Context(), "sleep")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	cmd.Kill()
	if err := cmd.Wait(); !errors.Is(err, errKilled) {
		t.Fatalf("Wait = %v, want stopped by Kill", err)
	}
	cmd.Kill() // a program that ended has nothing to kill
}

// Wait without Start is exec's error.
func TestWaitWithoutStart(t *testing.T) {
	if err := childCommand(t.Context(), "exit3").Wait(); err == nil || !strings.Contains(err.Error(), "not started") {
		t.Fatalf("Wait = %v, want exec's not started", err)
	}
}

// A child that left the program's group and holds its output open keeps
// Wait waiting no longer than the wait delay past the deadline (SR-22c).
func TestWaitDelayBoundsAChildThatHoldsTheOutput(t *testing.T) {
	pids := filepath.Join(t.TempDir(), "pid")
	cmd := childCommand(t.Context(), "escape")
	cmd.Env = append(cmd.Env, pidFile+"="+pids)
	cmd.Limit = shortLimit
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	t.Cleanup(func() { killPidIn(t, pids) })
	start := time.Now()
	done := make(chan error, 1)
	go func() { done <- cmd.Run() }()
	select {
	case err := <-done:
		if !errors.As(err, new(*TimeoutError)) {
			t.Fatalf("Run = %v, want a timeout", err)
		}
	case <-time.After(shortLimit + WaitDelay + 10*time.Second):
		t.Fatal("Run still waits for the output a child of the program holds")
	}
	if elapsed := time.Since(start); elapsed > shortLimit+WaitDelay+time.Second {
		t.Fatalf("Run took %s, more than the deadline and the wait delay", elapsed)
	}
}

// killPidIn kills the process whose id the file at p holds, if any.
func killPidIn(t *testing.T, p string) {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		t.Errorf("pid file holds %q", data)
		return
	}
	if process, err := os.FindProcess(pid); err == nil {
		_ = process.Kill()
		_ = process.Release()
	}
}

func TestDeadlineFrom(t *testing.T) {
	now := time.Now()
	soon, cancelSoon := context.WithDeadline(context.Background(), now.Add(time.Minute))
	defer cancelSoon()
	past, cancelPast := context.WithDeadline(context.Background(), now.Add(-time.Minute))
	defer cancelPast()
	for _, tt := range []struct {
		name  string
		ctx   context.Context
		limit time.Duration
		want  time.Duration
	}{
		{"no context deadline", context.Background(), Cap, Cap},
		{"a sooner context deadline", soon, Cap, time.Minute},
		{"a later context deadline", soon, time.Second, time.Second},
		{"no limit", soon, 0, time.Minute},
		{"neither", context.Background(), 0, 0},
		{"a passed context deadline", past, Cap, 0},
	} {
		cmd := Command(tt.ctx, "program")
		cmd.Limit = tt.limit
		if got := cmd.deadlineFrom(now); got != tt.want {
			t.Errorf("%s: deadlineFrom = %s, want %s", tt.name, got, tt.want)
		}
	}
}

// Output and CombinedOutput run the program through the starter, as exec's
// would past it, and keep what it wrote.
func TestOutputAndCombinedOutput(t *testing.T) {
	out, err := childCommand(t.Context(), "speak").Output()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 || string(out) != "out" || string(exitErr.Stderr) != "err" {
		t.Fatalf("Output = %q, %v, want out and status 3 keeping err", out, err)
	}
	combined, err := childCommand(t.Context(), "speak").CombinedOutput()
	if !errors.As(err, &exitErr) || !strings.Contains(string(combined), "out") || !strings.Contains(string(combined), "err") {
		t.Fatalf("CombinedOutput = %q, %v", combined, err)
	}
	limited := childCommand(t.Context(), "sleep")
	limited.Limit = shortLimit
	if _, err := limited.Output(); !errors.As(err, new(*TimeoutError)) {
		t.Fatalf("Output past the limit = %v, want a timeout", err)
	}
}

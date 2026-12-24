// Package starter starts every program the engine runs, and decides how
// each run ended (SR-22, SR-22b, SR-22c, SR-22d). A program runs until a
// deadline: its own Limit, or its context's when that comes sooner. A run
// that reaches it, or that the engine stopped, is an error, decided before
// any exit status or output is read, and so is a program ended by a
// signal: only a program that exited by itself has an exit status (an
// *exec.ExitError) that a caller may read as an answer.
//
// On Linux and macOS each program leads a process group of its own, which
// the engine kills whole: a program's children die with it. A group is
// signalled only while its leader is not yet reaped, so its number cannot
// have been given to another. On Linux a program is also killed when the
// engine dies. A process that leaves its group, as one that calls setsid
// does, is not killed with it and may outlive the run (T1's residual, a
// documented limit): the engine signals groups and keeps no list of their
// processes. On Windows only the program itself is killed; a process it
// started may live on (a documented limit). WaitDelay bounds how long
// Wait waits for output such a process holds open.
//
// No program gets the engine's stdin, stdout or stderr: stdin is the null
// device unless the caller gives it a pipe of its own, and output goes
// where the caller says, the null device by default.
package starter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"millennium-code-qc/internal/domain"
)

const (
	// Cap is the Limit a program gets: SR-22a's cap outside hooks, where
	// the context has no sooner deadline.
	Cap = 10 * time.Minute
	// WaitDelay is how long Wait waits for a program's output to close
	// after the program was stopped or exited: a process that left its
	// group, or on Windows any child, may hold it open.
	WaitDelay = 2 * time.Second
)

// maxProgramShown is how many characters of a program's name a message
// shows: the name may come from a repository or a PATH agents can write.
const maxProgramShown = 200

// Cmd is one program the engine runs: an *exec.Cmd, whose Dir, Env,
// Stdout, Stderr and pipes the caller sets before Start, with Start, Wait,
// Run, Output and CombinedOutput of the starter's own. Those of exec are
// never called directly.
type Cmd struct {
	*exec.Cmd
	// Limit is how long the program may run, from Start: Cap unless the
	// caller sets it. 0 lets it run as long as its context lasts, for a
	// program each of whose uses has a limit of its own (the analyzer
	// helpers, whose every request has one).
	Limit time.Duration
	// Inputs are what the program reads besides its folder and its
	// arguments, where a special file would make it wait without end: a
	// timeout's message names each one found there, in its folder and
	// among its arguments (see SpecialFiles).
	Inputs Inputs

	ctx      context.Context
	timer    *time.Timer
	deadline time.Duration
	// done and cause are guarded by live's lock. done is set once the
	// program's leader exited and its group may no longer be signalled;
	// cause is why the engine stopped it, nil while it did not.
	done  bool
	cause error
}

// Command is the program at path with args, run from the engine's
// directory with its environment until the caller sets Dir and Env. ctx
// ending stops it, as its Limit does.
func Command(ctx context.Context, path string, args ...string) *Cmd {
	c := &Cmd{Cmd: exec.CommandContext(ctx, path, args...), Limit: Cap, ctx: ctx}
	c.SysProcAttr = sysProcAttr()
	c.Cancel = func() error { return live.stop(c, ctx.Err()) }
	c.WaitDelay = WaitDelay
	return c
}

// Run starts the program and waits for it (see Start and Wait).
func (c *Cmd) Run() error {
	if err := c.Start(); err != nil {
		return err
	}
	return c.Wait()
}

// Output runs the program (see Run) and returns what it wrote on stdout.
// Unless Stderr is set, what it wrote there is kept in the
// *exec.ExitError of a program that exited by itself with a status other
// than 0, as exec's Output keeps it. It shadows exec's, which would run
// the program past the starter.
func (c *Cmd) Output() ([]byte, error) {
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	keepStderr := c.Stderr == nil
	if keepStderr {
		c.Stderr = &stderr
	}
	err := c.Run()
	var exitErr *exec.ExitError
	if keepStderr && errors.As(err, &exitErr) {
		exitErr.Stderr = stderr.Bytes()
	}
	return stdout.Bytes(), err
}

// CombinedOutput runs the program (see Run) and returns what it wrote on
// stdout and stderr together. It shadows exec's, which would run the
// program past the starter.
func (c *Cmd) CombinedOutput() ([]byte, error) {
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	err := c.Run()
	return out.Bytes(), err
}

// Start starts the program. It refuses the engine's own stdin, stdout and
// stderr, and, once KillAll ran, every program; a context that ended
// already is a *TimeoutError or a *StoppedError.
func (c *Cmd) Start() error {
	for _, stream := range []any{c.Stdin, c.Stdout, c.Stderr} {
		if isEngineStdio(stream) {
			return fmt.Errorf("%s was not started: it would share the engine's stdin, stdout or stderr (an engine bug)", c.name())
		}
	}
	return live.start(c)
}

// Wait waits for the program to end and says how it did: nil when it
// exited with status 0; an *exec.ExitError when it exited by itself with
// another; a *TimeoutError when it reached its deadline, a *StoppedError
// when the engine stopped it otherwise, and a *SignalError when a signal
// ended it, whatever its status; or the error of exec.
func (c *Cmd) Wait() error {
	if c.Process == nil {
		return c.Cmd.Wait()
	}
	exited := waitExited(c.Process.Pid)
	if exited == nil {
		live.retire(c)
	}
	err := c.Cmd.Wait()
	if exited != nil {
		live.forget(c)
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	return c.ended(err)
}

// Kill stops the program, with its group, if it is still running; Wait
// then returns a *StoppedError.
func (c *Cmd) Kill() { _ = live.stop(c, errKilled) }

// ended is how the run that Wait saw end with err ended: whether the
// engine stopped it is decided first, from the cause it recorded and from
// the context, and only then is err read.
func (c *Cmd) ended(err error) error {
	cause := live.causeOf(c)
	if cause == nil {
		cause = c.ctx.Err()
	}
	if cause != nil {
		return c.stopped(cause)
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == -1 {
		return &SignalError{Program: c.name(), State: exitErr.String()}
	}
	return err
}

// stopped is the error of a run the engine stopped for cause.
func (c *Cmd) stopped(cause error) error {
	if errors.Is(cause, errLimit) || errors.Is(cause, context.DeadlineExceeded) {
		return &TimeoutError{ProgramTimeout: c.described()}
	}
	return &StoppedError{Program: c.name(), Cause: cause}
}

// described is the program as a timeout's message names it: with its
// arguments, its deadline and the special files where it reads.
func (c *Cmd) described() domain.ProgramTimeout {
	return domain.ProgramTimeout{Program: c.name(), Args: c.Args[1:], Deadline: c.deadline, Special: SpecialFiles(Inputs{Root: c.Inputs.Root, Paths: c.read(), Trees: c.Inputs.Trees, Skip: c.Inputs.Skip})}
}

// deadlineFrom is how long the program started at now may run: its Limit,
// or what is left of its context's deadline when that is sooner, none
// when that has passed.
func (c *Cmd) deadlineFrom(now time.Time) time.Duration {
	limit := c.Limit
	if end, ok := c.ctx.Deadline(); ok && (limit == 0 || end.Sub(now) < limit) {
		limit = max(end.Sub(now), 0)
	}
	return limit
}

// read are the paths the program may have read: its Inputs' Paths, its
// folder, and each argument as a path from that folder, since any may
// name a file; one that names none is not found.
func (c *Cmd) read() []string {
	dir := c.Dir
	if dir == "" {
		dir, _ = os.Getwd() // "" when it cannot be told: arguments are then looked at as they are
	}
	paths := append(slices.Clone(c.Inputs.Paths), dir)
	for _, arg := range c.Args[1:] {
		if !filepath.IsAbs(arg) {
			arg = filepath.Join(dir, arg)
		}
		paths = append(paths, arg)
	}
	return paths
}

// name is the program's file name, how messages name it.
func (c *Cmd) name() string { return filepath.Base(c.Path) }

// isEngineStdio reports whether stream is the engine's own stdin, stdout
// or stderr.
func isEngineStdio(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && (file == os.Stdin || file == os.Stdout || file == os.Stderr)
}

// errLimit is the cause of a run stopped at its Limit, and errKilled of
// one its caller stopped.
var (
	errLimit  = errors.New("it reached its time limit")
	errKilled = errors.New("the engine no longer needed it")
)

// ErrStopped is the cause of a run KillAll stopped, and the error of a
// program Start refused after it.
var ErrStopped = errors.New("the engine stopped every program it runs")

// TimeoutError is the error of a program that reached its deadline: its
// message names the program, its arguments, the deadline and the special
// files found where it reads (SR-22g).
type TimeoutError struct{ domain.ProgramTimeout }

func (e *TimeoutError) Error() string { return e.Message() }

// Unwrap makes a timeout a context.DeadlineExceeded.
func (e *TimeoutError) Unwrap() error { return context.DeadlineExceeded }

// StoppedError is the error of a program the engine stopped before its
// deadline: its context was cancelled (the engine was interrupted),
// KillAll ran, or its caller killed it.
type StoppedError struct {
	Program string
	Cause   error
}

func (e *StoppedError) Error() string {
	return fmt.Sprintf("%s was stopped before it finished, so what it checks was not checked: %v", domain.QuoteUntrusted(e.Program, maxProgramShown), e.Cause)
}

func (e *StoppedError) Unwrap() error { return e.Cause }

// SignalError is the error of a program a signal ended: it gave no answer,
// whatever its status says. It wraps no *exec.ExitError, so no caller
// reads one from it.
type SignalError struct {
	// Program is the program; State is how it ended ("signal: killed").
	Program, State string
}

func (e *SignalError) Error() string {
	return fmt.Sprintf("%s was ended by a signal (%s) before it gave an answer, so what it checks was not checked", domain.QuoteUntrusted(e.Program, maxProgramShown), e.State)
}

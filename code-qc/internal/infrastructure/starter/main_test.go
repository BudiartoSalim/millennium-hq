package starter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

// childMode names what the test binary does when the tests start it as a
// program: the tests run it, not a shell, so that they run on every OS.
const childMode = "MILLENNIUM_STARTER_TEST_CHILD"

// pidFile is where a child mode writes the id of a process it started.
const pidFile = "MILLENNIUM_STARTER_TEST_PID_FILE"

func TestMain(m *testing.M) {
	if mode := os.Getenv(childMode); mode != "" {
		os.Exit(child(mode))
	}
	os.Exit(m.Run())
}

// child does what mode says, as a program the tests start.
func child(mode string) int {
	switch mode {
	case "sleep":
		time.Sleep(time.Hour)
	case "exit3":
		return 3
	case "speak":
		fmt.Print("out")
		fmt.Fprint(os.Stderr, "err")
		return 3
	case "fatal-then-sleep":
		fmt.Fprintln(os.Stderr, "fatal: not a git repository")
		time.Sleep(time.Hour)
	case "escape":
		return escape()
	case "orphan":
		return orphan()
	}
	return 99
}

// escape starts a sleeping process outside its own process group that
// holds its stdout, and then sleeps: what a killed program's child that
// left the group does to the engine's Wait.
func escape() int {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), childMode+"=sleep")
	cmd.Stdout = os.Stdout
	cmd.SysProcAttr = ownSession()
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 98
	}
	if err := os.WriteFile(os.Getenv(pidFile), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		return 97
	}
	time.Sleep(time.Hour)
	return 0
}

// orphan starts a sleeping program through the starter and exits without
// waiting for it: what the engine does when it is killed.
func orphan() int {
	cmd := Command(context.Background(), os.Args[0])
	cmd.Env = append(os.Environ(), childMode+"=sleep")
	if err := cmd.Start(); err != nil {
		return 98
	}
	if err := os.WriteFile(os.Getenv(pidFile), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		return 97
	}
	return 0
}

// childCommand is the test binary run through the starter in mode.
func childCommand(ctx context.Context, mode string) *Cmd {
	cmd := Command(ctx, os.Args[0])
	cmd.Env = append(os.Environ(), childMode+"="+mode)
	return cmd
}

// withFreshRegistry gives the test a registry of its own, as KillAll
// closes the one it uses for good.
func withFreshRegistry(t *testing.T) {
	t.Helper()
	previous := live
	live = newRegistry()
	t.Cleanup(func() { live = previous })
}

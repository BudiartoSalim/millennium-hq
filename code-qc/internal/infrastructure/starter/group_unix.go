//go:build unix

package starter

import (
	"os"
	"syscall"
)

// killGroup kills the process group process leads. Its caller holds live's
// lock and knows the leader is not yet reaped, so the group's number is
// still its own. A group that is gone already has nothing to kill.
func killGroup(process *os.Process) { _ = syscall.Kill(-process.Pid, syscall.SIGKILL) }

// killRest kills what is left of the group of process, whose leader
// exited and is not yet reaped.
func killRest(process *os.Process) { killGroup(process) }

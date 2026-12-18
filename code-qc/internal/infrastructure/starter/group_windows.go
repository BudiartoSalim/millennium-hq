package starter

import (
	"os"
	"syscall"
)

// sysProcAttr is nil: Windows gives the engine no group it could kill
// whole without a job object, so a process the program started may
// outlive it (a documented limit; SR-22c).
func sysProcAttr() *syscall.SysProcAttr { return nil }

// killGroup kills the program itself, through the handle os keeps, which
// names no other process while it is open.
func killGroup(process *os.Process) { _ = process.Kill() }

// killRest has nothing to kill: the program exited, and no group of its
// own holds what it started.
func killRest(*os.Process) {}

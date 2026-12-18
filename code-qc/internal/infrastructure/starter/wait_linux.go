package starter

import (
	"syscall"
	"unsafe"
)

// pPID is waitid's P_PID: wait for the process whose id is given.
const pPID = 1

// waitExited waits until the process pid, a child of the engine, has
// exited, without reaping it: waitid with WNOWAIT, as os does before it
// reaps a process, so that a signal sent while it lasts reaches no other
// process.
func waitExited(pid int) error {
	var info [16]uint64 // a siginfo_t, which is 128 bytes
	for {
		_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, pPID, uintptr(pid), uintptr(unsafe.Pointer(&info)), syscall.WEXITED|syscall.WNOWAIT, 0, 0)
		if errno != syscall.EINTR {
			if errno != 0 {
				return errno
			}
			return nil
		}
	}
}

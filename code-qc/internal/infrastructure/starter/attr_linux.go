package starter

import "syscall"

// sysProcAttr makes the program lead a process group of its own, which
// killGroup kills whole, and has Linux kill it when the engine dies,
// so that no program outlives a killed engine.
func sysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

package starter

import "syscall"

// sysProcAttr makes the program lead a process group of its own, which
// killGroup kills whole. macOS has no parent-death signal.
func sysProcAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

//go:build unix

package starter

import "syscall"

// ownSession puts a process in a session, and so a process group, of its
// own.
func ownSession() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

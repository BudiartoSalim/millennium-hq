package starter

import "syscall"

// ownSession is nil: on Windows no process the program starts is killed
// with it anyway.
func ownSession() *syscall.SysProcAttr { return nil }

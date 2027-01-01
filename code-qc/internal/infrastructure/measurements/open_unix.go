//go:build unix

package measurements

import "syscall"

// nonBlock makes opening a named pipe return at once instead of waiting
// for a writer, so a pipe planted or swapped at the day file cannot hold
// the engine (SEC-1).
const nonBlock = syscall.O_NONBLOCK

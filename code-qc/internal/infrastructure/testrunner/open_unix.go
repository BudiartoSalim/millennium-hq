//go:build unix

package testrunner

import "syscall"

// openNoFollow makes opening a report fail on a link and return at once on
// a FIFO, whatever was swapped in after it was inspected.
const openNoFollow = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

//go:build unix

package strictfile

import "syscall"

// openFlags make opening a file fail on a link and return at once on a
// named pipe, whatever was swapped in after it was inspected.
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// directoryFlag makes opening anything but a directory fail.
const directoryFlag = syscall.O_DIRECTORY

// followFlags make opening a file return at once on a named pipe, and
// never make a terminal the engine's: for a path whose links are followed
// (see ReadFollowed).
const followFlags = syscall.O_NONBLOCK | syscall.O_NOCTTY

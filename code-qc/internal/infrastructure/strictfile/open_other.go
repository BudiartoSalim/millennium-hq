//go:build !unix

package strictfile

// openFlags are none where the OS has no such flags: on Windows, Lstat
// shows a link or junction as one, a file system holds no named pipe, and
// the file opened is checked to be the one inspected.
const openFlags = 0

//go:build !unix

package testrunner

// openNoFollow is nothing where the OS has no such flags: on Windows, Lstat
// shows a link or junction as one, and the file opened is checked to be
// the one inspected.
const openNoFollow = 0

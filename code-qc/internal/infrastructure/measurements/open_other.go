//go:build !unix

package measurements

// nonBlock is none where the OS has no such flag: on Windows a file
// system holds no named pipe, and openAppend's regular-file check still
// refuses what is planted at the day file.
const nonBlock = 0

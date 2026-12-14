//go:build !unix

package statestore

import "io/fs"

// ownersChecked: on Windows an ACL, not an owner and mode bits, decides who
// can write a directory, and os.Mkdir ignores the mode it is given, so the
// fallback in the shared temporary directory is never trusted.
const ownersChecked = false

// fileOwner reports no owner.
func fileOwner(fs.FileInfo) (int, bool) { return 0, false }

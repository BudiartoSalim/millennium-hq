package domain

import "fmt"

// StateFolderPlace is where the engine's state folder (the hooks' counters)
// is, which decides what is checked before the folder is trusted.
type StateFolderPlace string

// The places a state folder can be.
const (
	// StateFolderChosen is a folder MILLENNIUM_STATE_DIR names, or one in
	// the plugin's data directory or the user cache directory: used as it
	// is.
	StateFolderChosen StateFolderPlace = "chosen"
	// StateFolderSharedTemp is the fallback in the temporary directory,
	// which every user can write: another user, or an agent of this one,
	// may have made the name first, to read or reset the counters.
	StateFolderSharedTemp StateFolderPlace = "shared-temp"
)

// StateFolderPlaces lists every place a state folder can be.
func StateFolderPlaces() []StateFolderPlace {
	return []StateFolderPlace{StateFolderChosen, StateFolderSharedTemp}
}

// StateFolderFacts is what the engine finds of the fallback state folder:
// its last component as Lstat shows it, and the directory it opened.
type StateFolderFacts struct {
	// OwnersChecked is false where the OS reports no owner and mode the
	// engine checks (Windows: an ACL decides, and the mode is made up).
	OwnersChecked bool
	// Link is a last component that is a link (or a junction).
	Link bool
	// Directory is a last component that is a directory.
	Directory bool
	// Replaced is a directory opened that is not the one inspected.
	Replaced bool
	// OwnedByUser is a directory owned by the engine's effective user.
	OwnedByUser bool
	// SharedWritable is a directory its group or others can write, as a
	// file system that reports 0777 for every file (drvfs) shows any.
	SharedWritable bool
}

// Problem is why the fallback folder cannot be trusted, "" when it can: it
// must be a directory, not a link, owned by the engine's user, and
// writable by no one else. The order matters only for the message.
func (f StateFolderFacts) Problem() string {
	switch {
	case !f.OwnersChecked:
		return "on this OS the engine cannot check who owns it or who can write it"
	case f.Link:
		return "it is a link"
	case !f.Directory:
		return "it is not a directory"
	case f.Replaced:
		return "it was replaced while the engine checked it"
	case !f.OwnedByUser:
		return "another user owns it"
	case f.SharedWritable:
		return "its group or others can write it (a file system that shows every file as 0777, such as a Windows drive under WSL, shows it so)"
	}
	return ""
}

// UntrustedStateFolder is the message of a fallback state folder the engine
// will not use: the folder, why, and the fix.
func UntrustedStateFolder(path, problem string) string {
	return fmt.Sprintf("the engine keeps its state in %q, its fallback in the shared temporary directory, since neither MILLENNIUM_STATE_DIR, the plugin's data directory (CLAUDE_PLUGIN_DATA) nor a user cache directory is available, "+
		"and %s, so it will not use it; set MILLENNIUM_STATE_DIR to an absolute path of a folder only you can write, such as one in your home directory, and run again", path, problem)
}

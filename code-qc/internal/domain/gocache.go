package domain

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// GoCacheFix is the line that gives the go command caches it can write for
// the rest of a shell session. The engine prints it and never sets the
// variables itself: what the user set reaches the go command unchanged.
const GoCacheFix = `export GOCACHE="$TMPDIR/go-cache" GOMODCACHE="$TMPDIR/go-mod" GOPATH="$TMPDIR/go"`

// GoCaches are where the go command keeps what it builds and downloads, as
// `go env` reports them with the engine's environment, so a `go env -w`
// setting counts.
type GoCaches struct {
	// Build is GOCACHE, the build cache every build, vet and test needs.
	Build string
	// Modules is GOMODCACHE, where modules and toolchains are downloaded.
	Modules string
	// Path is GOPATH, a list of directories in the OS's list form.
	Path string
}

// GoCacheUnwritable is the message of a build cache the go command cannot
// write, which blocks the Go tools before they run: it names GOCACHE, its
// location and why, and the line that fixes it for the session.
func GoCacheUnwritable(location string, reason error) string {
	named := "GOCACHE is " + location
	if location == "" {
		named = "GOCACHE is not set (go env GOCACHE is empty)"
	}
	return fmt.Sprintf("%s, and the go command cannot write there (%v), so the Go tools did not run; give it caches it can write, for this session: %s", named, reason, GoCacheFix)
}

// GoCacheHint is what to add to the message of a failed Go tool whose
// output names one of the caches as unwritable: the line that fixes it,
// or "" when the output names none. Caches whose locations are all unknown,
// as when `go env` itself failed (it downloads a toolchain go.mod asks for
// into the module cache), match any line that says a directory cannot be
// written.
func (c GoCaches) GoCacheHint(output string) string {
	if !c.namedUnwritable(output) {
		return ""
	}
	return "; the go command cannot write its module cache or GOPATH: give it caches it can write, for this session: " + GoCacheFix
}

// unwritableReasons are how the go command reports a directory it cannot
// write, in lower case: Linux's and macOS's errors (a read-only mount, the
// file modes, a sandbox policy) and Windows'.
var unwritableReasons = []string{"read-only file system", "permission denied", "operation not permitted", "access is denied"}

// namedUnwritable reports whether a line of output names one of the
// caches' locations together with a reason it cannot be written.
func (c GoCaches) namedUnwritable(output string) bool {
	locations := c.locations()
	for _, line := range strings.Split(output, "\n") {
		named := len(locations) == 0 || containsAny(line, locations)
		if named && containsAny(strings.ToLower(line), unwritableReasons) {
			return true
		}
	}
	return false
}

// locations are the caches' directories, each GOPATH entry on its own; an
// empty one names nothing.
func (c GoCaches) locations() []string {
	var locations []string
	for _, location := range append([]string{c.Build, c.Modules}, filepath.SplitList(c.Path)...) {
		if location != "" {
			locations = append(locations, location)
		}
	}
	return locations
}

// containsAny reports whether s contains any of subs.
func containsAny(s string, subs []string) bool {
	return slices.ContainsFunc(subs, func(sub string) bool { return strings.Contains(s, sub) })
}

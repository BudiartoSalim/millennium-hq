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

// GoSettings is what the engine reads of the go command's settings before
// the first Go tool of a run: where its caches are, the GOFLAGS it would
// run with, and its version and checksum settings.
type GoSettings struct {
	Caches  GoCaches
	Flags   GoFlags
	Trusted GoTrusted
}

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
// output names one of the caches as unwritable: which cache, and the line
// that fixes it, or "" when the output names none. A cache whose location
// is unknown (empty) is never named; see GoEnvFailureHint for when all are.
func (c GoCaches) GoCacheHint(output string) string {
	name := c.unwritable(output)
	if name == "" {
		return ""
	}
	return "; the go command cannot write its " + name + ": give it caches it can write, for this session: " + GoCacheFix
}

// GoEnvFailureHint is what to add to the message of a `go env` that failed
// while asked where the caches are (it downloads a toolchain go.mod asks
// for into the module cache): where they are is unknown, so any line that
// says a directory cannot be written gets the line that fixes it.
func GoEnvFailureHint(output string) string {
	if !slices.ContainsFunc(strings.Split(output, "\n"), saysUnwritable) {
		return ""
	}
	return "; the go command cannot write one of its caches: give it caches it can write, for this session: " + GoCacheFix
}

// unwritableReasons are how the go command reports a directory it cannot
// write, in lower case: Linux's and macOS's errors (a read-only mount, the
// file modes, a sandbox policy) and Windows'.
var unwritableReasons = []string{"read-only file system", "permission denied", "operation not permitted", "access is denied"}

// saysUnwritable reports whether line gives a reason a directory cannot be
// written.
func saysUnwritable(line string) bool {
	return containsAny(strings.ToLower(line), unwritableReasons)
}

// goCache is a cache's name, as the hint gives it, and its location.
type goCache struct{ name, location string }

// unwritable is the name of the cache that a line of output names together
// with a reason it cannot be written, "" for none. The module cache lies
// inside GOPATH by default, so a line naming both names the most specific
// location, the longest.
func (c GoCaches) unwritable(output string) string {
	var found goCache
	for _, line := range strings.Split(output, "\n") {
		if !saysUnwritable(line) {
			continue
		}
		for _, cache := range c.known() {
			if strings.Contains(line, cache.location) && len(cache.location) > len(found.location) {
				found = cache
			}
		}
	}
	return found.name
}

// known are the caches whose location go env gave, each GOPATH entry on
// its own.
func (c GoCaches) known() []goCache {
	caches := []goCache{{"build cache (GOCACHE)", c.Build}, {"module cache (GOMODCACHE)", c.Modules}}
	for _, entry := range filepath.SplitList(c.Path) {
		caches = append(caches, goCache{"GOPATH", entry})
	}
	return slices.DeleteFunc(caches, func(cache goCache) bool { return cache.location == "" })
}

// containsAny reports whether s contains any of subs.
func containsAny(s string, subs []string) bool {
	return slices.ContainsFunc(subs, func(sub string) bool { return strings.Contains(s, sub) })
}

package domain

import "strings"

// pathPlace says where in a path a protected path is matched.
type pathPlace string

const (
	// placeAnywhere matches a protected path's segments one after another
	// anywhere in a path, so what lies below them is protected too.
	placeAnywhere pathPlace = "anywhere"
	// placeLast matches them only at the end of a path: what stands there
	// is protected, what lies below it is not.
	placeLast pathPlace = "last"
)

// protectedPath is a path no agent may write: its name, slash-separated
// segments of which `*` stands for any one segment, those segments, its
// leading parts shorter than it as segments (`.claude` of
// `.claude/settings.json`), and where in a path it is matched.
type protectedPath struct {
	name     string
	segments []string
	leads    [][]string
	place    pathPlace
}

// protect is the protected path name, matched at place.
func protect(name string, place pathPlace) protectedPath {
	segments := strings.Split(name, "/")
	leads := make([][]string, 0, len(segments)-1)
	for n := 1; n < len(segments); n++ {
		leads = append(leads, segments[:n])
	}
	return protectedPath{name: name, segments: segments, leads: leads, place: place}
}

// protectedPaths are what no agent may write: the rules it is checked
// against, and the settings and code that load the checks: Claude Code's
// project settings, and pi's project settings and extensions (a project
// extension runs inside pi and could switch millennium's off); git's
// config and hooks, which name programs git runs for the user, outside any
// sandbox (`core.hooksPath`, `core.fsmonitor`, a `pre-commit` hook); and
// the files that choose which git directory, and so which config and
// hooks, git reads: `commondir` and the per-worktree `config.worktree`
// (read once `extensions.worktreeConfig` is set) of a git directory and of
// each linked worktree's, the `gitdir` that ties a linked worktree to its
// checkout, a submodule's whole git directory, and a `.git` file or
// symlink, which names the git directory itself. Matched anywhere in a
// path, they include those of the common git directory every worktree of
// a checkout shares. The rest of a git directory (`.git/objects`,
// `.git/worktrees/<n>/HEAD`) is git's to write as it works, so `.git` is
// matched only as a path's last segment. They are split once, here, since
// the guard matches them in every path a call names.
var protectedPaths = []protectedPath{
	protect(".millennium", placeAnywhere),
	protect(".claude/settings.json", placeAnywhere),
	protect(".claude/settings.local.json", placeAnywhere),
	protect(".pi/settings.json", placeAnywhere),
	protect(".pi/extensions", placeAnywhere),
	protect(".git/config", placeAnywhere),
	protect(".git/hooks", placeAnywhere),
	protect(".git/commondir", placeAnywhere),
	protect(".git/config.worktree", placeAnywhere),
	protect(".git/worktrees/*/commondir", placeAnywhere),
	protect(".git/worktrees/*/gitdir", placeAnywhere),
	protect(".git/worktrees/*/config.worktree", placeAnywhere),
	protect(".git/modules", placeAnywhere),
	protect(".git", placeLast),
}

// shortNames are the forms of the 8.3 short names Windows may open a
// segment of a protected path by (see shortNameOf), of each segment that
// is not a valid 8.3 name itself (`.git`, `commondir`, `settings.json`;
// not `config` or `hooks`), derived once from protectedPaths.
var shortNames = shortNamesOf(protectedPaths)

// shortNamesOf are the forms of the short names of the segments of paths
// that are not valid 8.3 names, by segment.
func shortNamesOf(paths []protectedPath) map[string]shortName {
	names := map[string]shortName{}
	for _, protected := range paths {
		for _, segment := range protected.segments {
			if segment != "*" && !isValidShortName(segment) {
				names[segment] = shortNameOf(segment)
			}
		}
	}
	return names
}

// in reports whether names, a path's segments as Win32 opens them (see
// win32Segments), hold the protected path at its place, matched without
// regard to case (see hasSegmentsFold).
func (protected protectedPath) in(names []string) bool {
	if protected.place == placeLast {
		return endsWithSegmentsFold(names, protected.segments)
	}
	return hasSegmentsFold(names, protected.segments)
}

// inText reports whether text holds the protected path as written, without
// regard to case: round 4's reading of a command, which only a path
// matched anywhere and with no wildcard allows. The floor reads the rest in
// a command's fields.
func (protected protectedPath) inText(text string) bool {
	return protected.place == placeAnywhere && !strings.Contains(protected.name, "*") && ContainsFold(text, protected.name)
}

// ProtectedLocations are the protected locations of a checkout, not the
// protected paths themselves: slash-separated from its root, the places
// the hook resolves, since a symlink there makes what it leads to
// protected too. Each is a protected path (see ProtectedPathIn) cut at its
// first wildcard (`.git/worktrees` of `.git/worktrees/*/commondir`), and
// each is listed once.
func ProtectedLocations() []string {
	var locations []string
	for _, protected := range protectedPaths {
		location, _, _ := strings.Cut(protected.name, "/*")
		locations = appendMissing(locations, location)
	}
	return locations
}

// ProtectedPathIn reports the protected path that p, slash-separated, holds
// as whole segments, at its place (anywhere in p, or `.git` at its end),
// matched without regard to case and with each segment read as Win32 opens
// it (a trailing dot or space, a `:stream`, the short name `GIT~1`): a
// protected path is protected in every checkout and every directory,
// wherever it lies, and in whatever spelling reaches it.
func ProtectedPathIn(p string) (string, bool) {
	names := win32Segments(p)
	for _, protected := range protectedPaths {
		if protected.in(names) {
			return protected.name, true
		}
	}
	return "", false
}

// ProtectedLeadIn reports the leading part of a protected path that p,
// slash-separated, ends with, a proper part such as `.pi` of
// `.pi/extensions` or `.git/worktrees/*` of `.git/worktrees/*/gitdir`,
// anywhere and matched as ProtectedPathIn matches (`sub/.Pi`, `.claude.`,
// `.git/worktrees/a`). Whatever stands there holds protected paths: a
// symlink or another directory put there brings its own (`.pi` a link to
// `conf`, whose `extensions/x.ts` pi then loads), and in git such a path
// can only be a file or a symlink.
func ProtectedLeadIn(p string) (string, bool) {
	names := win32Segments(p)
	for _, protected := range protectedPaths {
		for _, lead := range protected.leads {
			if endsWithSegmentsFold(names, lead) {
				return strings.Join(lead, "/"), true
			}
		}
	}
	return "", false
}

// holdsProtectedLead reports whether p, slash-separated, holds a leading
// part of a protected path as segments anywhere (`sub/.pi/x`), matched as
// ProtectedPathIn matches.
func holdsProtectedLead(p string) bool {
	names := win32Segments(p)
	for _, protected := range protectedPaths {
		for _, lead := range protected.leads {
			if hasSegmentsFold(names, lead) {
				return true
			}
		}
	}
	return false
}

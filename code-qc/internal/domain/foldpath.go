package domain

import (
	"path"
	"strings"
	"unicode"
)

// The guard matches paths without regard to case on every OS: on a
// case-insensitive file system (macOS, Windows, WSL on a Windows drive)
// `.MILLENNIUM/config.json` is the config, and the engine cannot tell from
// a path which kind of file system holds it. On a case-sensitive one this
// only denies a few more paths. Case is folded as Unicode simple folding
// does, which also folds the characters such file systems treat alike,
// such as `ſ` and `s`.

// WithinFold is Within without regard to case: p is root or below it.
func WithinFold(p, root string) bool {
	if root == "" {
		return true
	}
	_, ok := RelativeFold(root, p)
	return ok
}

// RelativeFold returns target relative to base, both slash-separated and
// clean, when target is base or lies below it, comparing whole segments
// without regard to case. The rest keeps target's spelling; base itself
// is "".
func RelativeFold(base, target string) (string, bool) {
	baseSegments := strings.Split(strings.TrimSuffix(base, "/"), "/")
	targetSegments := strings.Split(target, "/")
	if len(targetSegments) < len(baseSegments) || !equalSegmentsFold(baseSegments, targetSegments[:len(baseSegments)]) {
		return "", false
	}
	return strings.Join(targetSegments[len(baseSegments):], "/"), true
}

// RebaseFold moves target, slash-separated, from below from to below to:
// when target is from or lies below it, comparing whole segments without
// regard to case and each as Win32 opens it (see win32Name), it returns to
// joined with the rest of target, in target's spelling. It names a target
// reached through a symlink as the path the symlink is reached by.
func RebaseFold(target, from, to string) (string, bool) {
	fromSegments := strings.Split(strings.TrimSuffix(from, "/"), "/")
	targetSegments := strings.Split(target, "/")
	if len(targetSegments) < len(fromSegments) {
		return "", false
	}
	for i, segment := range fromSegments {
		if !strings.EqualFold(win32Name(targetSegments[i]), win32Name(segment)) {
			return "", false
		}
	}
	return strings.Join(append([]string{strings.TrimSuffix(to, "/")}, targetSegments[len(fromSegments):]...), "/"), true
}

// hasSegmentsFold reports whether names, a path's segments as Win32 opens
// them (see win32Segments), hold patterns, the segments of a protected
// path, one after another anywhere, each matched as segmentMatchesFold
// matches it: "/x/.Millennium/config.json" holds ".millennium",
// "a/.claude/settings.json." holds ".claude/settings.json", and
// "/r/.git/worktrees/a/commondir" holds ".git/worktrees/*/commondir".
func hasSegmentsFold(names, patterns []string) bool {
	for start := 0; start+len(patterns) <= len(names); start++ {
		if segmentsMatchFold(patterns, names[start:start+len(patterns)]) {
			return true
		}
	}
	return false
}

// endsWithSegmentsFold reports whether names, a path's segments as Win32
// opens them, end with patterns, compared as hasSegmentsFold compares
// them: "sub/.PI" ends with ".pi", "sub/.pi/x" does not.
func endsWithSegmentsFold(names, patterns []string) bool {
	return len(names) >= len(patterns) && segmentsMatchFold(patterns, names[len(names)-len(patterns):])
}

// win32Segments are the segments of p, slash-separated, each as Win32
// opens it (see win32Name).
func win32Segments(p string) []string {
	segments := strings.Split(p, "/")
	for i, segment := range segments {
		segments[i] = win32Name(segment)
	}
	return segments
}

// segmentsMatchFold reports whether each of names, of the same length as
// patterns, is what the pattern at its place names (see
// segmentMatchesFold).
func segmentsMatchFold(patterns, names []string) bool {
	for i, pattern := range patterns {
		if !segmentMatchesFold(pattern, names[i]) {
			return false
		}
	}
	return true
}

// segmentMatchesFold reports whether name, a segment as Win32 opens it, is
// what pattern, a segment of a protected path, names: `*` names any
// segment; any other pattern names itself without regard to case, and
// each 8.3 short name Windows may open it by (see isShortNameFold).
func segmentMatchesFold(pattern, name string) bool {
	return pattern == "*" || strings.EqualFold(pattern, name) || isShortNameFold(name, pattern)
}

// shortNameStems are the stems of the 8.3 short names Windows may give
// a segment of a protected path, which open it as its long name does: on
// a volume that makes them, `.git` is also `GIT~1`, or `GIT~2` and so on
// when another name took that one first. After four such names Windows
// makes up the stem from a hash, which no list can hold.
var shortNameStems = map[string]string{".git": "git~"}

// isShortNameFold reports whether name is an 8.3 short name of long, a
// segment of a protected path: its stem (see shortNameStems) without
// regard to case, then one or more digits.
func isShortNameFold(name, long string) bool {
	stem, ok := shortNameStems[long]
	return ok && len(name) > len(stem) && strings.EqualFold(name[:len(stem)], stem) && isDigits(name[len(stem):])
}

// win32Name is the name Win32 opens for a path segment: it cuts the
// segment at its first ':', which starts an alternate data stream
// (`settings.json::$DATA` is the file itself, `.pi::$INDEX_ALLOCATION` the
// directory), and strips trailing dots and spaces (`extensions.` is
// `extensions`). It applies on every OS: the engine cannot tell from a path
// which OS opens it, and elsewhere it only matches a few more names.
func win32Name(segment string) string {
	name, _, _ := strings.Cut(segment, ":")
	return strings.TrimRight(name, ". ")
}

// equalSegmentsFold reports whether a and b, of equal length, hold the same
// segments without regard to case.
func equalSegmentsFold(a, b []string) bool {
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}

// matchSegmentFold is path.Match without regard to case, for a pattern
// segment the config allows ('*' and '?' wildcards, no '[' or '\').
func matchSegmentFold(pattern, name string) bool {
	ok, _ := path.Match(foldKey(pattern), foldKey(name))
	return ok
}

// ContainsFold reports whether s contains sub without regard to case.
func ContainsFold(s, sub string) bool {
	return strings.Contains(foldKey(s), foldKey(sub))
}

// foldKey spells s with each character replaced by the smallest one it
// folds to, so two strings that differ only in case have the same key.
func foldKey(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteRune(smallestFold(r))
	}
	return b.String()
}

// smallestFold is the smallest character in r's case-folding orbit.
func smallestFold(r rune) rune {
	smallest := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		smallest = min(smallest, f)
	}
	return smallest
}

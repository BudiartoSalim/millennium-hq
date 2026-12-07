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

// isShortNameFold reports whether name is an 8.3 short name of long, a
// segment of a protected path (see shortNames): its stem, `~`, one or
// more digits, then its extension after a dot if it has one, without
// regard to case.
func isShortNameFold(name, long string) bool {
	short, ok := shortNames[long]
	tilde := strings.LastIndexByte(name, '~')
	if !ok || tilde < 0 {
		return false
	}
	number, ext, _ := strings.Cut(name[tilde+1:], ".")
	return strings.EqualFold(name[:tilde], short.stem) && isDigits(number) && strings.EqualFold(ext, short.ext)
}

// shortName is the form of the 8.3 short names Windows may give a name
// that is not a valid 8.3 name itself, each of which opens it as the long
// name does: a stem, `~` and a number, then a dot and an extension if the
// long name has one (`SETTIN~1.JSO` of `settings.json`).
type shortName struct{ stem, ext string }

// shortNameOf is the form of long's short names by Windows' rule: leading
// dots dropped, the rest split at its last dot into a base and an
// extension, each without the characters a short name cannot hold (see
// shortChars), the stem the base's first six characters and the extension
// its first three (`.git` is `GIT~1`, `config.worktree` `CONFIG~1.WOR`,
// `settings.local.json` `SETTIN~1.JSO`). On a volume that makes short
// names the number is 1, or up to 4 when other names took the lower ones;
// after those Windows makes the stem up from a hash, which no rule can
// derive.
func shortNameOf(long string) shortName {
	base, ext := strings.TrimLeft(long, "."), ""
	if dot := strings.LastIndexByte(base, '.'); dot >= 0 {
		base, ext = base[:dot], base[dot+1:]
	}
	return shortName{stem: firstChars(shortChars(base), 6), ext: firstChars(shortChars(ext), 3)}
}

// shortChars is s as a short name holds it: without dots and spaces, and
// with each of `+,;=[]`, which a long name may hold and a short one may
// not, replaced by `_`. Case is left as it is, since names are matched
// without regard to it.
func shortChars(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '.' || r == ' ':
			return -1
		case strings.ContainsRune("+,;=[]", r):
			return '_'
		}
		return r
	}, s)
}

// firstChars is the first n characters of s.
func firstChars(s string, n int) string {
	if runes := []rune(s); len(runes) > n {
		return string(runes[:n])
	}
	return s
}

// isValidShortName reports whether name is a valid 8.3 name, which
// Windows gives no other short name: a base of one to eight characters
// and, after a dot, an extension of one to three, each of letters, digits
// and the punctuation a short name allows. Any other name, one outside
// ASCII included, may have short names (see shortNameOf).
func isValidShortName(name string) bool {
	base, ext, dotted := strings.Cut(name, ".")
	return base != "" && len(base) <= 8 && len(ext) <= 3 && (ext != "" || !dotted) &&
		!strings.ContainsFunc(base+ext, func(r rune) bool { return !isShortNameChar(r) })
}

// isShortNameChar reports whether r may stand in a valid 8.3 name: an
// ASCII letter or digit, or one of `!#$%&'()-@^_`{}~`.
func isShortNameChar(r rune) bool {
	return r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("!#$%&'()-@^_`{}~", r))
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

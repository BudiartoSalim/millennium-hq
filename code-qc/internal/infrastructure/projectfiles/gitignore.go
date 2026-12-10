package projectfiles

import "strings"

// lineEffect is what one .gitignore line does to a path, as far as the
// writer can tell for certain.
type lineEffect int

const (
	// lineKeeps leaves the verdict as it was: a comment, a blank line, a
	// line about another path, or any line that ignores rather than
	// re-includes (it can only make the path more ignored).
	lineKeeps lineEffect = iota
	// lineIgnores is one of the path's own spellings: the path is ignored.
	lineIgnores
	// lineMayInclude is a negation that may re-include the path.
	lineMayInclude
)

// ignoredAtRoot reports whether text, the repository's root .gitignore,
// surely ignores the path pattern names at the root, pattern being the
// line Ignore would add (a trailing slash marks a directory). As in git,
// the last line that matches decides. The writer recognises a match only
// in the path's own spellings: with or without a leading slash, and for a
// directory with or without the trailing one. It does not re-implement
// git's matching: a negation it cannot rule out (a glob, an escape, a
// carriage return, a parent or a base name of the path) counts as
// re-including the path, so the line is added again. At worst that is a
// duplicate line, never a path left unignored.
func ignoredAtRoot(text, pattern string) bool {
	target, dir := strings.CutSuffix(pattern, "/")
	ignored := false
	for _, line := range strings.Split(text, "\n") {
		switch effectOf(line, target, dir) {
		case lineIgnores:
			ignored = true
		case lineMayInclude:
			ignored = false
		}
	}
	return ignored
}

// effectOf reads one line. Git drops unescaped trailing spaces; an escaped
// one leaves a backslash, which makes the line uncertain.
func effectOf(line, target string, dir bool) lineEffect {
	line = strings.TrimRight(line, " ")
	if line == "" || strings.HasPrefix(line, "#") {
		return lineKeeps
	}
	body, negated := strings.CutPrefix(line, "!")
	switch {
	case !negated && isSpelling(body, target, dir):
		return lineIgnores
	case negated && (strings.ContainsAny(body, "*?[\\\r") || isSpelling(body, target, dir) || names(strings.Trim(body, "/"), target)):
		return lineMayInclude
	}
	return lineKeeps
}

// isSpelling reports whether body is one of target's own spellings.
func isSpelling(body, target string, dir bool) bool {
	body = strings.TrimPrefix(body, "/")
	return body == target || dir && body == target+"/"
}

// names reports whether name is a parent of target, target itself, or one
// of its segments, which a pattern without a slash matches at any depth.
func names(name, target string) bool {
	segments := strings.Split(target, "/")
	for i, segment := range segments {
		if name == segment || name == strings.Join(segments[:i+1], "/") {
			return true
		}
	}
	return false
}

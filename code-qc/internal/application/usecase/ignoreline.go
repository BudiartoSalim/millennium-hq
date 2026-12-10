package usecase

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ignoreSpecial are the characters a .gitignore pattern reads as more than
// themselves anywhere in a line: the wildcards, a bracket expression's
// brackets, and the backslash that escapes them.
const ignoreSpecial = `\[]*?`

// IgnoreLine is the line of the repository's root .gitignore that makes git
// ignore exactly the directory dir, a repository-relative path, and whether
// there is one to suggest. The leading slash anchors it at the root, so a
// directory of the same name deeper down stays, and a leading `#` or `!`
// of the name is no comment or negation. Each special character is escaped,
// so a `[x]` in the name is not a bracket expression; the trailing slash
// keeps a trailing space of the name from being trimmed. A name that is not
// printable text, or holds a backtick, the messages' delimiter of the line,
// has no line: printed, it could forge a report line or end the quotation
// early, and a newline cannot stand in a .gitignore pattern at all.
func IgnoreLine(dir string) (string, bool) {
	if !printableName(dir) {
		return "", false
	}
	var line strings.Builder
	line.WriteByte('/')
	for _, r := range dir {
		if strings.ContainsRune(ignoreSpecial, r) {
			line.WriteByte('\\')
		}
		line.WriteRune(r)
	}
	line.WriteByte('/')
	return line.String(), true
}

// IgnoreWayOut is the end of a way out of a nested repository at dir that
// offers ignoring it: the .gitignore line, or nothing when dir has none
// (see IgnoreLine).
func IgnoreWayOut(dir string) string {
	line, ok := IgnoreLine(dir)
	if !ok {
		return ""
	}
	return ", or add it to .gitignore at the repository's root as the line `" + line + "`"
}

// printableName reports whether name is valid UTF-8 of printable
// characters, none of them a backtick.
func printableName(name string) bool {
	if !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if !unicode.IsPrint(r) || r == '`' {
			return false
		}
	}
	return true
}

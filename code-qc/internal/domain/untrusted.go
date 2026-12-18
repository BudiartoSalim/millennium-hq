package domain

import (
	"strconv"
	"unicode/utf8"
)

// maxGoShown is how many characters of a value a Go message shows, and
// maxGoOutputShown how many of the go command's output.
const (
	maxGoShown       = 200
	maxGoOutputShown = 600
)

// goShown is a value as a Go message shows it (see QuoteUntrusted),
// shortened to maxGoShown characters. A value from go env or a path may
// hold anything.
func goShown(value string) string { return QuoteUntrusted(value, maxGoShown) }

// QuoteUntrusted is value as a message shows a value the engine does not
// trust, such as a path, a setting or a tool's output: double-quoted, with
// every character that is not printable ASCII escaped, so it can move
// neither the terminal nor the reader, and cut to its first limit
// characters, with "..." after the closing quote when it was cut.
func QuoteUntrusted(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return strconv.QuoteToASCII(value)
	}
	return strconv.QuoteToASCII(string([]rune(value)[:limit])) + "..."
}

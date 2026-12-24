// Package tsreleasetest helps test the adapters that run TypeScript: Run
// keeps the copies of TypeScript that tests make out of the user's own
// folders, and AssertFitsWindows checks the length of a command line. Only
// test code may import it: it imports testing, which no engine binary may
// link.
package tsreleasetest

import (
	"fmt"
	"os"
	"testing"
)

// Run runs the tests of m with CLAUDE_PLUGIN_DATA set to a new temporary
// folder, where the engine keeps its copies of TypeScript, and removes the
// folder after them. It returns the exit status for os.Exit.
func Run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "millennium-plugin-data-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "make a folder for the TypeScript copies:", err)
		return 1
	}
	defer os.RemoveAll(dir)
	if err := os.Setenv("CLAUDE_PLUGIN_DATA", dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}

// WindowsLimit is the most characters a command line holds on Windows.
const WindowsLimit = 32767

// AssertFitsWindows fails unless the command line of args, the program
// first, is far under WindowsLimit wherever it runs: under a quarter of it
// as Windows would get it at worst, so that the engine's scripts can grow.
// Quoting at worst doubles every character (a backslash before a quote, an
// escaped quote) and adds two quotes; a space comes between arguments. A
// byte counts as a character, which only overestimates.
func AssertFitsWindows(t testing.TB, args []string) {
	t.Helper()
	length := 0
	for _, arg := range args {
		length += 2*len(arg) + 3
	}
	if length >= WindowsLimit/4 {
		t.Fatalf("the command line may take %d characters on Windows, which is not far under the %d it holds: %.300q", length, WindowsLimit, args)
	}
}

// Package tsreleasetest helps test the adapters that run TypeScript: Run
// keeps the copies of TypeScript that tests make out of the user's own
// folders. Only test code may import it: it imports testing, which no
// engine binary may link.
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

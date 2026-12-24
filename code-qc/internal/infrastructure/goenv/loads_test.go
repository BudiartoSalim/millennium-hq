package goenv

import (
	"path/filepath"
	"slices"
	"testing"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// A go command run in a module loads its packages, the folders below it,
// so the module's folder is a tree it loads whole: a timeout's message
// names a named pipe left as a .go file in any package (SR-22g).
func TestGoCommandsLoadTheirModulesTree(t *testing.T) {
	dir := t.TempDir()
	toolchain := domain.GoToolchain{Root: t.TempDir(), Version: "go1.99.0", Command: filepath.Join(t.TempDir(), "go")}
	if got := UserCommand(t.Context(), dir, toolchain, "test", "./...").Inputs.Trees; !slices.Equal(got, []string{dir}) {
		t.Errorf("UserCommand's trees = %q, want %q", got, dir)
	}
	cmd, err := TrustedCommand(t.Context(), toolpathtest.Trusted(), dir, toolchain, "vet", "./...")
	if err != nil {
		t.Fatal(err)
	}
	if got := cmd.Inputs.Trees; !slices.Equal(got, []string{dir}) {
		t.Errorf("TrustedCommand's trees = %q, want %q", got, dir)
	}
}

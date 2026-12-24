package helperanalyzer

import (
	"os"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/tsrelease/tsreleasetest"
)

// noisyHelper names the variable that makes the test binary play a helper
// that prints a long error and exits without answering.
const noisyHelper = "MILLENNIUM_TEST_NOISY_HELPER"

// TestMain lets the test binary stand in for a helper that fails noisily.
// Otherwise it runs the tests, with the TypeScript copies they make in a
// folder of their own.
func TestMain(m *testing.M) {
	if os.Getenv(noisyHelper) == "1" {
		_, _ = os.Stderr.WriteString(strings.Repeat("Z", 3*helperStderrLimit))
		os.Exit(1)
	}
	os.Exit(tsreleasetest.Run(m))
}

// A helper's stderr only goes into error messages, so the engine keeps its
// first part and lets the helper write on, rather than failing the write.
func TestHelperStderrKeepsItsHead(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(noisyHelper, "1")
	helper := &Analyzer{command: func() (*starter.Cmd, error) { return starter.Command(t.Context(), self), nil }}
	p, err := helper.start()
	if err != nil {
		t.Fatal(err)
	}
	for range p.lines { // until the helper exits, closing its stdout
	}
	p.stop() // waits for its stderr to be copied
	if got := p.stderr.String(); got != strings.Repeat("Z", helperStderrLimit) {
		t.Fatalf("kept %d bytes of the helper's stderr, want its first %d", len(got), helperStderrLimit)
	}
}

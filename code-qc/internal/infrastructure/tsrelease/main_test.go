package tsrelease

import (
	"os"
	"testing"

	"millennium-code-qc/internal/infrastructure/tsrelease/tsreleasetest"
)

// TestMain keeps the copies the tests make in a folder of their own.
func TestMain(m *testing.M) {
	os.Exit(tsreleasetest.Run(m))
}

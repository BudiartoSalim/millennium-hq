//go:build unix

package testrunner

import (
	"os"
	"path/filepath"
	"testing"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// AC-1: when go test fails because the module cache cannot be written, the
// finding gives the line that fixes it. The tests gate adds that line only
// when the suite's summary names the cache as unwritable, so the summary
// must keep the go command's line that does. With GOMODCACHE an existing
// read-only directory (a read-only home in a sandbox, with a writable
// GOCACHE), go test reports it on a `file:line:col:` line, not a `go:` one.
func TestGoTestSummaryNamesAnUnwritableModuleCache(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a 0555 directory")
	}
	modCache := filepath.Join(t.TempDir(), "mod")
	if err := os.Mkdir(modCache, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(modCache, 0o755) })
	t.Setenv("GOMODCACHE", modCache)
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOPROXY", "off") // the mkdir fails first; no network either way
	root := repoWith(t, map[string]string{
		"go.mod":      "module example.com/m\n\ngo 1.22\n\nrequire example.com/dep v1.0.0\n",
		"go.sum":      "example.com/dep v1.0.0 h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nexample.com/dep v1.0.0/go.mod h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n",
		"a/a.go":      "package a\n\nimport _ \"example.com/dep\"\n",
		"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n",
	})
	result, err := New(root, nil, toolpathtest.Trusted()).GoTest(t.Context(), "")
	if err != nil || !result.Failed {
		t.Fatalf("GoTest = %+v, %v; want a failed suite", result, err)
	}
	caches := domain.GoCaches{Build: os.Getenv("GOCACHE"), Modules: modCache}
	if caches.GoCacheHint(result.Summary) == "" {
		t.Fatalf("summary %q names no unwritable cache, so the finding gives no fix line", result.Summary)
	}
}

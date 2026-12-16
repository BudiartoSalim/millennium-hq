package testrunner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/infrastructure/goenv/fakego"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

const (
	// fakeReport names what the fake suite, the test binary run as go,
	// leaves where its report goes: one of fakeReports.
	fakeReport = "MILLENNIUM_TEST_FAKE_REPORT"
	// fakeReportPath names the file the fake writes its report's path to.
	fakeReportPath = "MILLENNIUM_TEST_FAKE_REPORT_PATH"
)

// fakeReports are what the fake suite can leave where its report goes.
var fakeReports = map[string]func(path string) error{
	"go-pass":     writeReport("mode: set\n"),
	"python-pass": writeReport(`{"failed": false, "summary": "ok", "coverage": {}}`),
	"nothing":     func(string) error { return nil },
	"directory":   func(path string) error { return os.Mkdir(path, 0o700) },
	"oversized":   oversizedReport,
	"fifo":        makeFIFO,
	"link":        linkToForgedReport,
}

func writeReport(content string) func(string) error {
	return func(path string) error { return os.WriteFile(path, []byte(content), 0o600) }
}

// oversizedReport is a file one byte past the bound, without writing it.
func oversizedReport(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := f.Truncate(maxReportBytes + 1); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// linkToForgedReport makes the report a link to a profile that would pass.
func linkToForgedReport(path string) error {
	forged := filepath.Join(filepath.Dir(path), "forged")
	if err := os.WriteFile(forged, []byte("mode: set\n"), 0o600); err != nil {
		return err
	}
	return os.Symlink(forged, path)
}

// playReport is the fake suite: it leaves what fakeReport names where the
// engine asked for the report, says the tests passed, and returns its exit
// status.
func playReport() int {
	path := reportPathOf(os.Args[1:])
	if out := os.Getenv(fakeReportPath); out != "" {
		if err := os.WriteFile(out, []byte(path), 0o600); err != nil {
			return 3
		}
	}
	leave, ok := fakeReports[os.Getenv(fakeReport)]
	if !ok || leave(path) != nil {
		return 3
	}
	fmt.Println("ok  \tm\t0.1s")
	return 0
}

// reportPathOf is where the engine asked for the report: go test's
// -coverprofile, or the Python runner's last argument.
func reportPathOf(args []string) string {
	for _, arg := range args {
		if path, ok := strings.CutPrefix(arg, "-coverprofile="); ok {
			return path
		}
	}
	return args[len(args)-1]
}

// fakeSuite runs a Go or Python suite with the fake leaving report, with
// its report directory under a base of its own, and returns the result,
// the error, how long it took and the base.
func fakeSuite(t *testing.T, suite, report string) (port.TestResult, error, time.Duration, string) {
	t.Helper()
	fakego.Install(t)
	t.Setenv(fakeReport, report)
	root := repoWith(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n"})
	base := t.TempDir()
	runner := New(root, []string{"go"}, toolpathtest.Trusted()).WithReportBases(base)
	start := time.Now()
	var result port.TestResult
	var err error
	if suite == "go" {
		result, err = runner.GoTest(t.Context(), "")
	} else {
		result, err = runner.PythonTest(t.Context(), "")
	}
	return result, err, time.Since(start), base
}

// assertEmpty fails unless dir holds nothing: the run's report directory
// is gone.
func assertEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("%s holds %v, %v; want the run's report directory removed", dir, entries, err)
	}
}

// A report that is not a regular file within the bound blocks the suite,
// at once, and the run's directory is still removed (SR-31). FIFOs and
// links are in reports_unix_test.go.
func TestReportsAreReadOnlyFromRegularFiles(t *testing.T) {
	tests := []struct{ report, want string }{
		{"oversized", "is larger than 268435456 bytes"},
		{"directory", "must be a regular file, found a directory"},
	}
	for _, tt := range tests {
		for _, suite := range []string{"go", "python"} {
			t.Run(suite+" "+tt.report, func(t *testing.T) {
				assertRefused(t, suite, tt.report, tt.want)
			})
		}
	}
}

// assertRefused runs a fake suite leaving report and fails unless the run
// is an error mentioning want, within a second, its directory removed.
func assertRefused(t *testing.T, suite, report, want string) {
	t.Helper()
	result, err, took, base := fakeSuite(t, suite, report)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("%s suite = %+v, %v; want an error mentioning %q", suite, result, err, want)
	}
	if took > time.Second {
		t.Fatalf("the %s suite took %s, want it refused within a second", suite, took)
	}
	assertEmpty(t, base)
}

// Each run writes its report in a directory of its own under the base, and
// the directory is gone afterwards: after a pass, a failure and an error,
// for Go and for Python (SR-30).
func TestReportDirectoryIsRemovedOnEveryPath(t *testing.T) {
	tests := []struct {
		suite, report string
		wantErr       bool
	}{
		{"go", "go-pass", false},
		{"go", "nothing", true},
		{"python", "python-pass", false},
		{"python", "nothing", true},
	}
	for _, tt := range tests {
		t.Run(tt.suite+" "+tt.report, func(t *testing.T) {
			pathFile := filepath.Join(t.TempDir(), "path")
			t.Setenv(fakeReportPath, pathFile)
			_, err, _, base := fakeSuite(t, tt.suite, tt.report)
			if (err != nil) != tt.wantErr {
				t.Fatalf("suite error = %v, want an error: %v", err, tt.wantErr)
			}
			path, readErr := os.ReadFile(pathFile)
			if readErr != nil || !strings.HasPrefix(string(path), filepath.Join(base, "millennium-run-")) {
				t.Fatalf("the report went to %q, %v; want a new directory under %s", path, readErr, base)
			}
			assertEmpty(t, base)
		})
	}
	failing := repoWith(t, map[string]string{
		"go.mod":      "module m\n\ngo 1.25\n",
		"lib_test.go": "package m\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { t.Fatal(\"fails\") }\n",
	})
	base := t.TempDir()
	result, err := New(failing, nil, toolpathtest.Trusted()).WithReportBases(base).GoTest(t.Context(), "")
	if err != nil || !result.Failed {
		t.Fatalf("GoTest = %+v, %v; want a failing suite", result, err)
	}
	assertEmpty(t, base)
}

// The report directory goes under the first base where one can be made:
// a base that is a file, or not absolute, is passed over; with none
// usable, the suite cannot run and the error names each.
func TestReportBases(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	usable := t.TempDir()
	runner := New(t.TempDir(), nil, toolpathtest.Trusted()).WithReportBases(file, "relative", filepath.Join(usable, "new"))
	dir, err := runner.reportDir()
	if err != nil || filepath.Dir(dir) != filepath.Join(usable, "new") {
		t.Fatalf("reportDir = %q, %v; want a directory under %s", dir, err, filepath.Join(usable, "new"))
	}
	info, err := os.Stat(filepath.Join(usable, "new"))
	if err != nil || !info.IsDir() {
		t.Fatalf("the missing base was not created: %v", err)
	}
	runner.WithReportBases(file, "relative")
	if dir, err := runner.reportDir(); err == nil || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "relative is not an absolute path") {
		t.Fatalf("reportDir = %q, %v; want an error naming each base", dir, err)
	}
	if _, err := runner.GoTest(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "create a directory for the test report") {
		t.Fatalf("GoTest = %v; want the suite refused", err)
	}
}

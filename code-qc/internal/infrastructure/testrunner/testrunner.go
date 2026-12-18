// Package testrunner runs test suites and reads their line coverage: go test
// with a coverage profile, an embedded Python helper around unittest, and a
// component's own command writing an lcov report. Commands run without a
// shell and with a time limit. They run the project's own code, so they are
// found on and given the user's PATH, an active virtualenv's included; only
// the go that runs go test is not found there: it is the go command of the
// toolchain pinned in the module (see goenv.Toolchains).
package testrunner

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/goanalyzer"
	"millennium-code-qc/internal/infrastructure/goenv"
	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/strictfile"
)

//go:embed scripts/run_tests.py
var pythonRunner string

// suiteTimeout bounds one suite: a hanging test blocks instead of hanging
// the run.
const suiteTimeout = 15 * time.Minute

// maxReportBytes bounds a coverage profile, an lcov report or a Python
// test report.
const maxReportBytes = 256 << 20

// maxGoModBytes bounds the read of a go.mod; real ones are a few
// kilobytes.
const maxGoModBytes = 1 << 20

// Runner runs the suites of the repository at root.
type Runner struct {
	root   string
	python []string
	// toolchains gives the Go toolchain go test runs from in each module.
	toolchains goenv.Pinner
	// reportBases are where a run's report directory may go, most private
	// first (see WithReportBases).
	reportBases []string
}

// New returns a runner; python is the command of the project's interpreter
// (see toolpath.ProjectPython), nil when none was found, and toolchains
// gives the Go toolchain go test runs from in each module (see
// goenv.Toolchains). Its runs write their reports under the temporary
// directory until WithReportBases names better places.
func New(root string, python []string, toolchains goenv.Pinner) *Runner {
	return &Runner{root: root, python: python, toolchains: toolchains, reportBases: []string{os.TempDir()}}
}

// WithReportBases sets where the runs write their coverage profiles and
// test reports: each run creates its own directory under the first base,
// an absolute path, where it can, and removes it when done. A base agents
// cannot write keeps them from forging a report; the temporary directory,
// which they share, is the last resort.
func (r *Runner) WithReportBases(bases ...string) *Runner {
	r.reportBases = bases
	return r
}

// goTestOutputFlags turn off what would keep go test from running the
// tests or from printing their results as lines the engine reads: with
// -json it prints JSON, with -n the commands it would run, with -c it only
// builds the test binaries and with -list it only lists the tests, each of
// the last three exiting 0 with no test run.
var goTestOutputFlags = []string{"-json=false", "-n=false", "-c=false", "-list="}

// GoTest runs `go test -cover` for every package of the module in dir,
// with the go command of the toolchain pinned there for run, by absolute
// path,
// with GOTOOLCHAIN=local and its GOROOT added to the engine's environment
// (see goenv.UserCommand): a go1.X on the user's PATH is never run.
// -coverpkg=./... counts a line as covered when any test of the module runs
// it, not only the tests of its own package. A flag on the command line
// takes precedence over GOFLAGS, so -mod=readonly keeps it from changing
// go.mod and goTestOutputFlags hold whatever GOFLAGS says, while the
// user's other GOFLAGS (build tags, for one) still apply.
func (r *Runner) GoTest(ctx context.Context, dir string, run domain.GoRun) (port.TestResult, error) {
	return r.inReportDir(func(reports string) (port.TestResult, error) {
		return r.goTest(ctx, dir, run, filepath.Join(reports, "cover.out"))
	})
}

// goTest runs go test with its coverage profile written to profile.
func (r *Runner) goTest(ctx context.Context, dir string, run domain.GoRun, profile string) (port.TestResult, error) {
	if r.toolchains == nil {
		return port.TestResult{}, errors.New("go test could not run: no Go toolchain was pinned for it (an engine bug)")
	}
	toolchain, err := r.toolchains.Pin(ctx, r.abs(dir), run)
	if err != nil {
		return port.TestResult{}, err
	}
	args := append([]string{"test", "-mod=readonly"}, goTestOutputFlags...)
	args = append(args, "-count=1", "-covermode=set", "-coverpkg=./...", "-coverprofile="+profile, "./...")
	out, code, err := r.execCommand("go test", goenv.UserCommand(ctx, r.abs(dir), toolchain, args...))
	if err != nil {
		return port.TestResult{}, err
	}
	result := port.TestResult{Failed: code != 0, Summary: goSummary(out, code)}
	modulePath, err := r.modulePath(dir)
	if err != nil {
		return port.TestResult{}, err
	}
	data, err := readReport(profile)
	if errors.Is(err, fs.ErrNotExist) && result.Failed {
		// A suite that does not compile writes no profile.
		return result, nil
	}
	if err != nil {
		return port.TestResult{}, fmt.Errorf("read the coverage profile: %w", err)
	}
	result.Coverage, err = parseGoProfile(data, modulePath, dir)
	if err != nil {
		return port.TestResult{}, err
	}
	return result, nil
}

// PythonTest runs the embedded unittest helper for the project in dir.
func (r *Runner) PythonTest(ctx context.Context, dir string) (port.TestResult, error) {
	if len(r.python) == 0 {
		return port.TestResult{}, errors.New("python3, python or py was not found on PATH, so the Python tests cannot run")
	}
	return r.inReportDir(func(reports string) (port.TestResult, error) {
		report := filepath.Join(reports, "report.json")
		args := append(append([]string{}, r.python[1:]...), "-I", "-c", pythonRunner, r.abs(dir), report)
		out, _, err := r.exec(ctx, dir, r.python[0], args...)
		if err != nil {
			return port.TestResult{}, err
		}
		data, err := readReport(report)
		if errors.Is(err, fs.ErrNotExist) || err == nil && len(data) == 0 {
			return port.TestResult{}, fmt.Errorf("the Python test runner wrote no report: %s", tail(out))
		}
		if err != nil {
			return port.TestResult{}, fmt.Errorf("read the Python test report: %w", err)
		}
		return parsePythonReport(data, dir)
	})
}

// Command runs a component's own test recipe and reads its lcov report.
func (r *Runner) Command(ctx context.Context, dir string, recipe domain.TestRecipe) (port.TestResult, error) {
	lcov := filepath.Join(r.abs(dir), filepath.FromSlash(recipe.LCOV))
	// A stale report from an earlier run must not pass for this one.
	if err := os.Remove(lcov); err != nil && !errors.Is(err, os.ErrNotExist) {
		return port.TestResult{}, fmt.Errorf("remove the old coverage report: %w", err)
	}
	out, code, err := r.exec(ctx, dir, recipe.Command[0], recipe.Command[1:]...)
	if err != nil {
		return port.TestResult{}, err
	}
	result := port.TestResult{Failed: code != 0, Summary: tail(out)}
	data, err := readReport(lcov)
	if err != nil {
		if result.Failed {
			return result, nil
		}
		return port.TestResult{}, fmt.Errorf("the test command did not write %s: %w", recipe.LCOV, err)
	}
	result.Coverage, err = parseLCOV(data, r.root, r.abs(dir))
	return result, err
}

// exec runs a suite's command from dir with the engine's environment,
// unchanged (a nil cmd.Env is the process's own): the engine never sets,
// overrides or appends a variable, so what the user set, a Go variable
// included, reaches the command as set. Options the engine needs go on the
// command line.
func (r *Runner) exec(ctx context.Context, dir string, name string, args ...string) (string, int, error) {
	cmd := starter.Command(ctx, name, args...)
	cmd.Dir = r.abs(dir)
	return r.execCommand(name, cmd)
}

// execCommand runs cmd, through the starter, with the suite's time limit,
// and returns its output and exit status; name names it in errors. Only a
// suite that exited by itself has a status: one that reached its deadline,
// was stopped or was ended by a signal is an error (see
// starter.Cmd.Wait).
func (r *Runner) execCommand(name string, cmd *starter.Cmd) (string, int, error) {
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.Limit = suiteTimeout
	cmd.Inputs.Root = r.root
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case errors.As(err, &exitErr):
		return output.String(), exitErr.ExitCode(), nil
	case err != nil:
		return "", 0, fmt.Errorf("run %s: %w", name, err)
	}
	return output.String(), 0, nil
}

// modulePath is the module path the go.mod in dir declares, read through
// strictfile's one opener: never through a link nor waiting on a pipe
// (SR-20a, U-23).
func (r *Runner) modulePath(dir string) (string, error) {
	data, err := strictfile.ReadRegular(filepath.Join(r.abs(dir), "go.mod"), maxGoModBytes)
	if err != nil {
		return "", fmt.Errorf("read go.mod: %w", err)
	}
	return goanalyzer.ModulePath(data)
}

func (r *Runner) abs(p string) string { return filepath.Join(r.root, filepath.FromSlash(p)) }

// inReportDir gives run a directory of its own to write its report in,
// and removes it on every return path.
func (r *Runner) inReportDir(run func(dir string) (port.TestResult, error)) (port.TestResult, error) {
	dir, err := r.reportDir()
	if err != nil {
		return port.TestResult{}, err
	}
	result, err := run(dir)
	if removeErr := os.RemoveAll(dir); removeErr != nil {
		return port.TestResult{}, errors.Join(err, fmt.Errorf("remove the test report directory: %w", removeErr))
	}
	return result, err
}

// reportDir creates a run's report directory, with a name no one can
// predict, under the first base it can create one in.
func (r *Runner) reportDir() (string, error) {
	var failures []string
	for _, base := range r.reportBases {
		dir, err := makeReportDir(base)
		if err == nil {
			return dir, nil
		}
		failures = append(failures, err.Error())
	}
	return "", fmt.Errorf("create a directory for the test report: %s", strings.Join(failures, "; "))
}

// makeReportDir creates base, owner-only, if it is missing, and a new
// directory in it.
func makeReportDir(base string) (string, error) {
	if !filepath.IsAbs(base) {
		return "", fmt.Errorf("%s is not an absolute path", base)
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(base, "millennium-run-*")
}

// readReport reads the profile or report a suite wrote, only if it is a
// regular file of at most maxReportBytes, never through a link nor waiting
// on a FIFO (see strictfile.ReadRegular). A missing file is an error
// wrapping fs.ErrNotExist.
func readReport(path string) ([]byte, error) {
	return strictfile.ReadRegular(path, maxReportBytes)
}

// parseGoProfile reads "import/path/file.go:10.2,12.3 2 1" lines: a block
// from line 10 to 12 with 2 statements that ran once. A line is covered
// when any block on it ran. The coverage is kept as cover wrote it, for
// files that do not exist too: after a //line directive, cover credits the
// code to the base name the directive gives, in the package's directory
// (goyacc's "//line yaccpar:1" gives parser/yaccpar). The tests gate checks
// the coverage of the files it judges. go test was asked to cover the
// module's own packages only, so a name outside the module is an error; a
// name no repository file can have (a backslash, the directory itself) is
// left out.
func parseGoProfile(data []byte, modulePath, moduleDir string) (domain.Coverage, error) {
	coverage := domain.Coverage{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "mode:") || strings.TrimSpace(line) == "" {
			continue
		}
		file, first, last, hits, err := parseProfileLine(line)
		if err != nil {
			return nil, err
		}
		rel, ok := strings.CutPrefix(file, modulePath+"/")
		if rel = path.Clean(rel); !ok || rel == ".." || strings.HasPrefix(rel, "../") {
			return nil, fmt.Errorf("the coverage profile names %s, which is not in module %s, though go test was asked to cover the module's own packages only", file, modulePath)
		}
		repoPath := path.Join(moduleDir, rel)
		if !domain.IsRepoRelative(repoPath) {
			continue
		}
		if coverage[repoPath] == nil {
			coverage[repoPath] = domain.FileCoverage{}
		}
		for l := first; l <= last; l++ {
			coverage[repoPath][l] = max(coverage[repoPath][l], hits)
		}
	}
	return coverage, scanner.Err()
}

// parseProfileLine reads one block. The name comes first and may hold
// spaces and colons, as a //line directive gives it, so the fields are
// taken from the end.
func parseProfileLine(line string) (file string, first, last, hits int, err error) {
	rest, hitsText, ok1 := cutLast(line, ' ')
	location, statements, ok2 := cutLast(rest, ' ')
	file, span, ok3 := cutLast(location, ':')
	if !ok1 || !ok2 || !ok3 {
		return "", 0, 0, 0, fmt.Errorf("unexpected coverage profile line %q", line)
	}
	start, end, _ := strings.Cut(span, ",")
	first, err1 := strconv.Atoi(strings.Split(start, ".")[0])
	last, err2 := strconv.Atoi(strings.Split(end, ".")[0])
	hits, err3 := strconv.Atoi(hitsText)
	_, err4 := strconv.Atoi(statements)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return "", 0, 0, 0, fmt.Errorf("unexpected coverage profile line %q: %w", line, err)
	}
	return file, first, last, hits, nil
}

// cutLast slices s around the last sep.
func cutLast(s string, sep byte) (before, after string, found bool) {
	i := strings.LastIndexByte(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+1:], true
}

type pythonReport struct {
	Failed   bool                      `json:"failed"`
	Summary  string                    `json:"summary"`
	Coverage map[string]map[string]int `json:"coverage"`
}

func parsePythonReport(data []byte, dir string) (port.TestResult, error) {
	var report pythonReport
	if err := json.Unmarshal(data, &report); err != nil {
		return port.TestResult{}, fmt.Errorf("read the Python test report: %w", err)
	}
	coverage := domain.Coverage{}
	for file, lines := range report.Coverage {
		repoPath := path.Join(dir, file)
		if !domain.IsRepoRelative(repoPath) {
			return port.TestResult{}, fmt.Errorf("the Python test report names a file outside the repository: %q", file)
		}
		coverage[repoPath] = domain.FileCoverage{}
		for lineText, hits := range lines {
			line, err := strconv.Atoi(lineText)
			if err != nil {
				return port.TestResult{}, fmt.Errorf("the Python test report has a bad line number %q", lineText)
			}
			coverage[repoPath][line] = hits
		}
	}
	return port.TestResult{Failed: report.Failed, Summary: report.Summary, Coverage: coverage}, nil
}

// parseLCOV reads "SF:<file>" and "DA:<line>,<hits>" records. Source paths
// are absolute or relative to the directory the command ran in.
func parseLCOV(data []byte, root, dir string) (domain.Coverage, error) {
	coverage := domain.Coverage{}
	var current domain.FileCoverage
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "SF:"):
			current = coverageFor(coverage, root, dir, strings.TrimPrefix(line, "SF:"))
		case strings.HasPrefix(line, "DA:") && current != nil:
			lineText, hitsText, _ := strings.Cut(strings.TrimPrefix(line, "DA:"), ",")
			hitsText, _, _ = strings.Cut(hitsText, ",")
			number, err1 := strconv.Atoi(lineText)
			hits, err2 := strconv.Atoi(hitsText)
			if err := errors.Join(err1, err2); err != nil {
				return nil, fmt.Errorf("unexpected lcov line %q", line)
			}
			current[number] = max(current[number], hits)
		case line == "end_of_record":
			current = nil
		}
	}
	return coverage, scanner.Err()
}

// coverageFor returns the coverage of an lcov source file, or nil for one
// outside the repository, whose lines are ignored.
func coverageFor(coverage domain.Coverage, root, dir, source string) domain.FileCoverage {
	abs := source
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(dir, filepath.FromSlash(source))
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil
	}
	key := filepath.ToSlash(rel)
	if coverage[key] == nil {
		coverage[key] = domain.FileCoverage{}
	}
	return coverage[key]
}

// goSummary names what failed: the failing tests and packages, panics, the
// go command's own errors (`go: …`), and why a package's setup failed, such
// as a module cache it cannot write.
func goSummary(out string, code int) string {
	if code == 0 {
		return "all tests passed"
	}
	summary := goSummaryReader{blocks: map[string][]string{}}
	for _, line := range strings.Split(out, "\n") {
		summary.read(strings.TrimSpace(line))
	}
	if len(summary.kept) == 0 {
		return tail(out)
	}
	return strings.Join(summary.kept[:min(len(summary.kept), 20)], "; ")
}

// maxSetupLines bounds the lines kept of one package whose setup failed.
const maxSetupLines = 5

// goSummaryReader reads go test's output a line at a time. go test prints
// why a package's setup failed under a `# <package>` header, on lines of
// the form `file:line:col: …` (`a/a.go:3:8: mkdir …/mod/cache: permission
// denied` for an import whose module cannot be downloaded), before its
// `FAIL <package> [setup failed]` line: those lines are kept, the first
// maxSetupLines of them, when that FAIL line comes.
type goSummaryReader struct {
	kept []string
	// blocks are the lines under each header; header is the one being read.
	blocks map[string][]string
	header string
}

// read takes the next line of output, trimmed.
func (s *goSummaryReader) read(line string) {
	if header, ok := strings.CutPrefix(line, "# "); ok {
		s.header = header
		return
	}
	if !goFailureLine(line) {
		if s.header != "" && line != "" && len(s.blocks[s.header]) < maxSetupLines {
			s.blocks[s.header] = append(s.blocks[s.header], line)
		}
		return
	}
	s.header = ""
	if failed, ok := strings.CutSuffix(line, " [setup failed]"); ok {
		s.kept = append(s.kept, s.blocks[strings.TrimSpace(strings.TrimPrefix(failed, "FAIL"))]...)
	}
	s.kept = append(s.kept, line)
}

// goFailureLine reports whether a line of go test's output says what
// failed, by itself.
func goFailureLine(line string) bool {
	return strings.HasPrefix(line, "--- FAIL") || strings.HasPrefix(line, "FAIL") || strings.HasPrefix(line, "panic:") || strings.HasPrefix(line, "go: ")
}

func tail(out string) string {
	out = strings.TrimSpace(out)
	if len(out) > 1500 {
		return "..." + out[len(out)-1500:]
	}
	return out
}

// Package helperanalyzer runs the TypeScript and Python analyzers. Each is a
// small script embedded in the engine, run with a trusted node or Python,
// never one from the repository (see toolpath): node with the compiler API
// of the engine's own copy of the project's TypeScript, a listed release
// (see tsrelease), Python with only its standard library. One process
// serves a whole run over a line-delimited JSON protocol, and its answers
// are validated like any untrusted input.
package helperanalyzer

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/boundedio"
	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/toolpath"
	"millennium-code-qc/internal/infrastructure/tsrelease"
)

//go:embed scripts/analyze.js
var typeScriptScript string

//go:embed scripts/analyze.py
var pythonScript string

// requestTimeout bounds one file's analysis; a helper that hangs blocks the
// file instead of the run. A request's context may give it less (see
// requestLimit).
const requestTimeout = 60 * time.Second

// maxResponseBytes bounds one answer line.
const maxResponseBytes = 16 << 20

// Analyzer is a lazily started helper process.
type Analyzer struct {
	language string
	// command makes the helper's command, or says why it cannot run.
	command func() (*starter.Cmd, error)
	// compiler is what a request about the file at a repository-relative
	// path names as its compiler, "" for a helper that needs none.
	compiler func(path string) (string, error)
	proc     *process
	failure  error
}

// TypeScript returns the TypeScript analyzer for the repository at root, run
// with the node of tools. Without one, every analysis fails with the reason;
// a file whose project has no TypeScript compilers accepts fails alone. The
// helper is started with ctx, the run's, and stopped when it ends.
func TypeScript(ctx context.Context, root string, tools *toolpath.Tools, compilers *tsrelease.Compilers) *Analyzer {
	loaded := &typeScriptAPIs{root: root, compilers: compilers, loaded: map[string]bool{}}
	return &Analyzer{
		language: "typescript",
		command: func() (*starter.Cmd, error) {
			return tsrelease.NodeCommand(ctx, tools, os.TempDir(), typeScriptScript, root)
		},
		compiler: loaded.api,
	}
}

// typeScriptAPIs are the compiler APIs a TypeScript helper process has
// loaded, by path.
type typeScriptAPIs struct {
	root      string
	compilers *tsrelease.Compilers
	loaded    map[string]bool
}

// api is the compiler API for the file at the repository-relative file:
// that of the engine's copy of the TypeScript of its project, checked
// before the helper first loads it.
func (t *typeScriptAPIs) api(file string) (string, error) {
	compiler, err := t.compilers.Find(filepath.Join(t.root, filepath.FromSlash(path.Dir(file))))
	if err != nil {
		return "", fmt.Errorf("the typescript package cannot be loaded for %s: %w", file, err)
	}
	if t.loaded[compiler.API()] {
		return compiler.API(), nil
	}
	if err := compiler.Ready(); err != nil {
		return "", fmt.Errorf("the typescript package cannot be loaded for %s: %w", file, err)
	}
	t.loaded[compiler.API()] = true
	return compiler.API(), nil
}

// Python returns the Python analyzer for the repository at root, run with
// the Python of tools. -I isolates the interpreter from the repository's own
// modules and the PYTHON* environment, so a planted json.py cannot run. -S
// skips site-packages, where a virtualenv's `.pth` file, or the
// sitecustomize.py of an editable install, which lies in the repository,
// would run before the script; -I alone does not. The helper is started
// with ctx, the run's, and stopped when it ends.
func Python(ctx context.Context, root string, tools *toolpath.Tools) *Analyzer {
	return &Analyzer{
		language: "python",
		command: func() (*starter.Cmd, error) {
			python, err := tools.Python()
			if err != nil {
				return nil, err
			}
			args := append(python[1:], "-I", "-S", "-c", pythonScript, root)
			return tools.Program(ctx, os.TempDir(), python[0], args...)
		},
		compiler: func(string) (string, error) { return "", nil },
	}
}

// depth is what a request asks the helper to establish.
type depth int

const (
	// plain leaves out the runtime code, which costs a TypeScript helper
	// several times the rest of the analysis.
	plain depth = iota
	// runtime asks for the runtime code too.
	runtime
)

// Analyze asks the helper for the facts of one file, without its runtime
// code, which stays unknown.
func (a *Analyzer) Analyze(ctx context.Context, path string, content []byte) (domain.FileFacts, error) {
	return a.analyze(ctx, path, content, plain)
}

// AnalyzeRuntime asks the helper for the facts of one file with its
// runtime code. An answer without it leaves the runtime code unknown.
func (a *Analyzer) AnalyzeRuntime(ctx context.Context, path string, content []byte) (domain.FileFacts, error) {
	return a.analyze(ctx, path, content, runtime)
}

func (a *Analyzer) analyze(ctx context.Context, path string, content []byte, d depth) (domain.FileFacts, error) {
	if a.failure != nil {
		return domain.FileFacts{}, a.failure
	}
	if a.proc == nil {
		proc, err := a.start()
		if err != nil {
			a.failure = fmt.Errorf("start the %s analyzer: %w", a.language, err)
			return domain.FileFacts{}, a.failure
		}
		a.proc = proc
	}
	compiler, err := a.compiler(path)
	if err != nil {
		return domain.FileFacts{}, err
	}
	line, err := a.proc.exchange(ctx, request{Path: path, Content: string(content), Runtime: d == runtime, Compiler: compiler})
	if err != nil {
		// A helper that died or hung cannot be trusted with the next file.
		a.failure = fmt.Errorf("the %s analyzer stopped: %w", a.language, err)
		a.Close()
		return domain.FileFacts{}, a.failure
	}
	return decode(path, content, line)
}

// Close stops the helper process.
func (a *Analyzer) Close() {
	if a.proc != nil {
		a.proc.stop()
		a.proc = nil
	}
}

// request is one line to the helper. Runtime asks for the runtime code, and
// Compiler names the compiler to parse with.
type request struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Runtime  bool   `json:"runtime"`
	Compiler string `json:"compiler,omitempty"`
}

type process struct {
	cmd    *starter.Cmd
	stdin  io.WriteCloser
	lines  chan readResult
	stderr *boundedio.Buffer
}

type readResult struct {
	line []byte
	err  error
}

// helperStderrLimit bounds what is kept of a helper's stderr. It only goes
// into error messages, so its head is enough and the helper writes on.
const helperStderrLimit = 8 << 10

// start starts the helper, which runs until it is stopped or its context
// ends: with no limit of its own, since each request has one.
func (a *Analyzer) start() (*process, error) {
	cmd, err := a.command()
	if err != nil {
		return nil, err
	}
	cmd.Limit = 0
	cmd.Env = helperEnv(cmd.Env, goruntime.GOOS)
	stderr := boundedio.New(helperStderrLimit, boundedio.KeepHead)
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &process{cmd: cmd, stdin: stdin, lines: make(chan readResult), stderr: stderr}
	go p.readLines(stdout)
	return p, nil
}

// helperEnv is environ without the PYTHON* variables, as goos compares
// names, which would make Python load other code; -I ignores them too. The
// variables that steer node are gone already (see tsrelease.NodeCommand).
func helperEnv(environ []string, goos string) []string {
	return toolpath.WithoutVariables(environ, goos, func(name string) bool { return strings.HasPrefix(name, "PYTHON") })
}

func (p *process) readLines(stdout io.Reader) {
	reader := bufio.NewReaderSize(stdout, 64<<10)
	for {
		line, err := readLine(reader)
		p.lines <- readResult{line: line, err: err}
		if err != nil {
			close(p.lines)
			return
		}
	}
}

func readLine(reader *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, err := reader.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxResponseBytes {
			return nil, fmt.Errorf("answer longer than %d bytes", maxResponseBytes)
		}
		if err == nil {
			return line, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

func (p *process) exchange(ctx context.Context, req request) ([]byte, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if _, err := p.stdin.Write(append(payload, '\n')); err != nil {
		return nil, p.describe(err)
	}
	limit := requestLimit(ctx, time.Now())
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case result, ok := <-p.lines:
		if !ok {
			return nil, p.describe(io.EOF)
		}
		if result.err != nil {
			return nil, p.describe(result.err)
		}
		return result.line, nil
	case <-timer.C:
		return nil, fmt.Errorf("no answer within %s", limit.Round(time.Millisecond))
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// requestLimit is how long a request made at now may wait for its answer:
// requestTimeout, or what is left of ctx's deadline when that is sooner
// (SR-22d).
func requestLimit(ctx context.Context, now time.Time) time.Duration {
	if end, ok := ctx.Deadline(); ok && end.Sub(now) < requestTimeout {
		return max(end.Sub(now), 0)
	}
	return requestTimeout
}

func (p *process) describe(err error) error {
	if tail := strings.TrimSpace(p.stderr.String()); tail != "" {
		return fmt.Errorf("%w: %s", err, tail)
	}
	return err
}

func (p *process) stop() {
	_ = p.stdin.Close()
	p.cmd.Kill()
	_ = p.cmd.Wait() // a *starter.StoppedError: the engine stopped it
	// Drain so the reader goroutine can finish.
	for range p.lines {
	}
}

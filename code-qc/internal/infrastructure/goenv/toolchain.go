package goenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/toolpath"
)

// Pinner gives the Go toolchain of a folder: the adapters that run go vet
// and go test run the go command of the one it gives, never the trusted go
// itself, which would switch on its own. Toolchains is the engine's.
type Pinner interface {
	// Pin is the toolchain of dir, an absolute path, picked for run, or why
	// none may run there.
	Pin(ctx context.Context, dir string, run domain.GoRun) (domain.GoToolchain, error)
}

// Toolchains picks and pins the Go toolchain of each folder go vet and go
// test run in ("pick, then pin", U-7): the trusted go picks it, run in the
// folder with the PATH of a trusted tool and its checksum checks forced on
// (domain.GoVerificationFor), and every later go call there runs the
// picked toolchain's go with GOTOOLCHAIN=local (see TrustedCommand and
// UserCommand). A pick takes the domain.GoRun of the gates' Go preflight,
// which checked GOFLAGS, the GOENV file's programs and what holds for every
// folder: the trusted go, the module cache and the file's GOTOOLCHAIN. Each
// folder is picked once per run. It is safe for concurrent use.
type Toolchains struct {
	env *Environment

	mu   sync.Mutex
	pins map[string]pin
}

// pin is a folder's toolchain, or why it has none.
type pin struct {
	toolchain domain.GoToolchain
	err       error
}

// errUncheckedRun is the error of a pick asked for with a run whose checks
// did not pass: an engine bug, which picks nothing.
var errUncheckedRun = errors.New("no Go toolchain may be picked before the checks of the trusted go passed (an engine bug), so no Go tool ran")

// NewToolchains returns the toolchains of the go command of env, none
// picked yet.
func NewToolchains(env *Environment) *Toolchains {
	return &Toolchains{env: env, pins: map[string]pin{}}
}

// Pin is the toolchain of dir, picked the first time it is asked for.
func (c *Toolchains) Pin(ctx context.Context, dir string, run domain.GoRun) (domain.GoToolchain, error) {
	if !run.Checked() {
		return domain.GoToolchain{}, errUncheckedRun
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if p, ok := c.pins[dir]; ok {
		return p.toolchain, p.err
	}
	var p pin
	p.toolchain, p.err = c.pick(ctx, dir, run)
	c.pins[dir] = p
	return p.toolchain, p.err
}

// switchVariables are what the pick runs without: GIT_HTTP_USER_AGENT,
// which switches the checksum check of a toolchain off when it names
// proxy.golang.org (T-16c), and the variables a go sets for the toolchain
// it switches to, which would tell the trusted go it is one.
var switchVariables = []string{"GIT_HTTP_USER_AGENT", "GOTOOLCHAIN_INTERNAL_SWITCH_VERSION", "GOTOOLCHAIN_INTERNAL_SWITCH_COUNT"}

// pick asks the trusted go, in dir, which toolchain it runs there: `go env
// -json GOROOT GOVERSION`, with the PATH of a trusted tool, GOTOOLCHAIN as
// the user set it, and the checksum checks forced on. The answer is
// accepted only as exactly those two names, a GOROOT that is absolute and
// clean, a release name, and a go command below it that lies in no folder
// agents can write.
func (c *Toolchains) pick(ctx context.Context, dir string, run domain.GoRun) (domain.GoToolchain, error) {
	cmd, err := c.env.tools.Program(ctx, dir, "go", "env", "-json", "GOROOT", "GOVERSION")
	if err != nil {
		return domain.GoToolchain{}, errors.New(domain.GoPickFailed(dir, err))
	}
	verify := run.Verification()
	cmd.Env = append(withoutVariables(cmd.Env, switchVariables, runtime.GOOS), "GOSUMDB="+verify.SumDB, "GOPROXY="+verify.Proxy)
	out, err := runEnv(cmd)
	if err != nil {
		return domain.GoToolchain{}, c.unavailable(ctx, dir, run, err)
	}
	picked, err := decodeExactly(out, "GOROOT", "GOVERSION")
	if err != nil {
		return domain.GoToolchain{}, errors.New(domain.GoPickUnreadable(dir, string(out), err.Error()))
	}
	toolchain := domain.GoToolchain{Root: picked["GOROOT"], Version: picked["GOVERSION"]}
	if message, bad := domain.GoToolchainProblem(toolchain, dir); bad {
		return domain.GoToolchain{}, errors.New(message)
	}
	toolchain.Command = filepath.Join(toolchain.Root, "bin", goExecutable(runtime.GOOS))
	if err := c.env.tools.Check(toolchain.Command); err != nil {
		return domain.GoToolchain{}, errors.New(domain.GoToolchainUntrusted(toolchain, dir, err))
	}
	return toolchain, nil
}

// unavailable is the error of a pick that failed with err: when the go
// command says which toolchain it could not have, it names who asked for
// it, a copy on PATH the engine does not run, and the fixes, which go
// online only when GOTOOLCHAIN lets the go command download (SR-11f).
func (c *Toolchains) unavailable(ctx context.Context, dir string, run domain.GoRun, err error) error {
	if !exitedByItself(err) {
		// A timeout or a signal is no answer, whatever go env printed.
		return fmt.Errorf("go env, asked which Go toolchain to run in %s: %w; so no Go tool ran there", domain.QuoteUntrusted(dir, 200), err)
	}
	version, ok := domain.GoToolchainWanted(err.Error())
	if !ok {
		return errors.New(domain.GoPickFailed(dir, err))
	}
	unavailable := domain.GoUnavailable{
		Version: version, AskedBy: c.askedBy(ctx, dir, version, run), Folder: dir, Output: err.Error(),
		Source: domain.GoToolchainSourceOf(run.GoToolchain(os.Getenv("GOTOOLCHAIN"))),
	}
	// The pick looked for version only in the folders the engine trusts;
	// the go command would have run the first on the user's PATH.
	var ignored *toolpath.IgnoredError
	if _, findErr := c.env.tools.Find(version); errors.As(findErr, &ignored) {
		unavailable.Ignored, unavailable.IgnoredWhy = ignored.Path, ignored.Reason.Error()
	}
	return errors.New(unavailable.Message())
}

// askedBy says who asked for the toolchain version in dir: GOTOOLCHAIN,
// in the environment or, when that is empty, in the GOENV file; otherwise
// go.work, when dir is in a workspace, or go.mod.
func (c *Toolchains) askedBy(ctx context.Context, dir, version string, run domain.GoRun) string {
	if environment := os.Getenv("GOTOOLCHAIN"); environment != "" {
		if domain.GoToolchainNames(environment, version) {
			return "GOTOOLCHAIN, set in the environment,"
		}
	} else if domain.GoToolchainNames(run.FileToolchain(), version) {
		return "GOTOOLCHAIN, set in the GOENV file (go env -w),"
	}
	env, err := read(ctx, c.env.tools, dir, nil, "GOWORK", "GOMOD")
	switch {
	case err != nil:
		return "go.mod or go.work"
	case env["GOWORK"] != "" && env["GOWORK"] != "off":
		return "go.work, at " + domain.QuoteUntrusted(env["GOWORK"], maxShown) + ","
	}
	return "go.mod, at " + domain.QuoteUntrusted(env["GOMOD"], maxShown) + ","
}

// goExecutable is the go command's file name on goos: go.exe on Windows,
// named exactly, so no other extension PATHEXT lists is tried.
func goExecutable(goos string) string {
	if goos == "windows" {
		return "go.exe"
	}
	return "go"
}

// withoutVariables is env without the variables names, upper-case names
// compared without case on Windows, as it reads them (see
// toolpath.WithoutVariables).
func withoutVariables(env, names []string, goos string) []string {
	return toolpath.WithoutVariables(env, goos, func(name string) bool { return slices.Contains(names, name) })
}

// decodeExactly reads a JSON object of exactly names, each once, each a
// string, and nothing after it. Its errors say what is wrong with data
// without showing it; a name of data they show is quoted and escaped (see
// domain.QuoteUntrusted).
func decodeExactly(data []byte, names ...string) (map[string]string, error) {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("it is not a JSON object")
	}
	values := map[string]string{}
	for dec.More() {
		name, value, err := nameAndValue(dec)
		if err != nil {
			return nil, err
		}
		if _, seen := values[name]; seen || !slices.Contains(names, name) {
			return nil, fmt.Errorf("it holds %s, which go env was not asked for or printed twice", domain.QuoteUntrusted(name, maxShown))
		}
		values[name] = value
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("it has more after its JSON object")
	}
	if len(values) != len(names) {
		return nil, fmt.Errorf("it does not hold all of %s", strings.Join(names, " and "))
	}
	return values, nil
}

// nameAndValue reads one member of a JSON object whose values are strings.
func nameAndValue(dec *json.Decoder) (string, string, error) {
	tok, err := dec.Token()
	if err != nil {
		return "", "", err
	}
	name, _ := tok.(string) // a key is always a string token
	var value string
	if err := dec.Decode(&value); err != nil {
		return "", "", fmt.Errorf("the value of %s: %w", domain.QuoteUntrusted(name, maxShown), err)
	}
	return name, value, nil
}

// maxShown is how many characters of a value an error shows.
const maxShown = 200

// PinnedEnvironment is what a go call of toolchain adds to its
// environment: GOTOOLCHAIN=local, so it switches to no other toolchain, and
// its own GOROOT, so it runs its own tree's tools and no GOROOT the
// environment names (T-20).
func PinnedEnvironment(toolchain domain.GoToolchain) []string {
	return []string{"GOTOOLCHAIN=local", "GOROOT=" + toolchain.Root}
}

// TrustedCommand runs toolchain's go with args in dir as a trusted tool
// (go vet, go env): by absolute path, with the environment toolpath gives
// one, the PATH of the folders it trusts, and PinnedEnvironment.
// tools is only asked for that environment: the trusted go it finds is not
// what runs.
func TrustedCommand(ctx context.Context, tools *toolpath.Tools, dir string, toolchain domain.GoToolchain, args ...string) (*starter.Cmd, error) {
	cmd, err := tools.Program(ctx, dir, "go", args...)
	if err != nil {
		return nil, err
	}
	runExactly(cmd, toolchain.Command)
	cmd.Env = append(cmd.Env, PinnedEnvironment(toolchain)...)
	loadingPackages(cmd)
	return cmd, nil
}

// UserCommand runs toolchain's go with args in dir as a project tool (go
// test, which runs the project's code), through the starter: by absolute
// path, with the engine's environment, the user's PATH included, and
// PinnedEnvironment.
func UserCommand(ctx context.Context, dir string, toolchain domain.GoToolchain, args ...string) *starter.Cmd {
	cmd := starter.Command(ctx, toolchain.Command, args...)
	runExactly(cmd, toolchain.Command)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), PinnedEnvironment(toolchain)...)
	if runtime.GOOS != "windows" {
		// exec sets PWD to Dir only when it builds the environment itself.
		cmd.Env = append(cmd.Env, "PWD="+dir)
	}
	loadingPackages(cmd)
	return cmd
}

// loadingPackages gives cmd, a go command run in a module, the module's
// folder as a tree it loads whole: go vet ./... and go test read every
// package's files, so a timeout's message names a named pipe left as a
// .go file in any of them (SR-22g). The tree is looked at only on a
// timeout.
func loadingPackages(cmd *starter.Cmd) {
	cmd.Inputs.Trees = []string{cmd.Dir}
}

// runExactly makes cmd run the file path, absolute, and no other: on
// Windows exec would try the extensions PATHEXT lists after a path that is
// missing (T-25).
func runExactly(cmd *starter.Cmd, path string) {
	cmd.Path, cmd.Err = path, nil
	cmd.Args[0] = path
}

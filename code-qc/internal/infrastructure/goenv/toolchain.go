package goenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/toolpath"
)

// Pinner gives the Go toolchain of a folder: the adapters that run go vet
// and go test run the go command of the one it gives, never the trusted go
// itself, which would switch on its own. Toolchains is the engine's.
type Pinner interface {
	// Pin is the toolchain of dir, an absolute path, or why none may run
	// there.
	Pin(ctx context.Context, dir string) (domain.GoToolchain, error)
}

// Toolchains picks and pins the Go toolchain of each folder go vet and go
// test run in ("pick, then pin", U-7): the trusted go picks it, run in the
// folder with the PATH of a trusted tool and its checksum checks forced on
// (domain.GoVerificationFor), and every later go call there runs the
// picked toolchain's go with GOTOOLCHAIN=local (see TrustedCommand and
// UserCommand). Before the first pick of a run it checks, once, that the
// trusted go is new enough, that the module cache a toolchain would be
// downloaded to lies outside every folder agents can write, and that the
// GOENV file picks no toolchain older than the trusted go. Each folder is
// picked once per run. It assumes the gates' GoPreflight passed: GOFLAGS
// and the GOENV file's programs are checked before any go vet or go test
// asks for a pin. It is safe for concurrent use.
type Toolchains struct {
	env *Environment

	mu      sync.Mutex
	checked bool
	// refused is why no toolchain may be picked in this run, nil when the
	// checks passed.
	refused error
	trusted trustedGo
	pins    map[string]pin
}

// trustedGo is what the trusted go reports with GOTOOLCHAIN=local, and the
// GOTOOLCHAIN the GOENV file sets.
type trustedGo struct {
	version, modCache, sumDB, proxy string
	fileToolchain                   string
}

// pin is a folder's toolchain, or why it has none.
type pin struct {
	toolchain domain.GoToolchain
	err       error
}

// NewToolchains returns the toolchains of the go command of env, none
// picked yet.
func NewToolchains(env *Environment) *Toolchains {
	return &Toolchains{env: env, pins: map[string]pin{}}
}

// Pin is the toolchain of dir, picked the first time it is asked for.
func (c *Toolchains) Pin(ctx context.Context, dir string) (domain.GoToolchain, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p, ok := c.pins[dir]; ok {
		return p.toolchain, p.err
	}
	if !c.checked {
		c.checked, c.refused = true, c.check(ctx)
	}
	p := pin{err: c.refused}
	if p.err == nil {
		p.toolchain, p.err = c.pick(ctx, dir)
	}
	c.pins[dir] = p
	return p.toolchain, p.err
}

// check reads the trusted go's settings and refuses a run whose trusted go
// is too old, whose module cache agents could have planted a toolchain in,
// or whose GOENV file picks an older toolchain.
func (c *Toolchains) check(ctx context.Context) error {
	settings, err := read(ctx, c.env.tools, c.env.root, nil, "GOVERSION", "GOMODCACHE", "GOSUMDB", "GOPROXY")
	if err != nil {
		return fmt.Errorf("go env, asked for the go command's version, module cache and checksum settings: %w", err)
	}
	c.trusted = trustedGo{version: settings["GOVERSION"], modCache: settings["GOMODCACHE"], sumDB: settings["GOSUMDB"], proxy: settings["GOPROXY"]}
	if message, ok := domain.GoTrustedProblem(c.trusted.version); ok {
		return errors.New(message)
	}
	if err := c.checkModCache(ctx); err != nil {
		return err
	}
	c.trusted.fileToolchain, err = c.env.goEnvFileToolchain(ctx, c.trusted.version)
	if err != nil {
		return fmt.Errorf("go env, asked for the GOENV file's GOTOOLCHAIN: %w", err)
	}
	if message, ok := domain.GoToolchainDowngrade(c.trusted.fileToolchain, c.trusted.version); ok {
		return errors.New(message)
	}
	return nil
}

// checkModCache refuses a module cache that is not absolute, or that lies
// in, or is reached through, a folder agents can write (SR-2), naming where
// GOMODCACHE was set.
func (c *Toolchains) checkModCache(ctx context.Context) error {
	location := c.trusted.modCache
	reason := "it is not an absolute path"
	if filepath.IsAbs(location) {
		err := c.env.tools.Check(location)
		if err == nil {
			return nil
		}
		reason = fmt.Sprintf("it lies in, or is reached through, a folder agents can write (%v)", err)
	}
	origin, err := c.modCacheOrigin(ctx)
	if err != nil {
		return fmt.Errorf("the module cache, GOMODCACHE, is %q, and %s, so no Go tool ran; where it was set cannot be told: %w", location, reason, err)
	}
	return errors.New(domain.GoModCacheRefused(location, reason, origin))
}

// modCacheOrigin is where GOMODCACHE was set, from the environment's
// values and the GOENV file's.
func (c *Toolchains) modCacheOrigin(ctx context.Context) (domain.GoModCacheOrigin, error) {
	settings, err := c.env.GoEnvFile(ctx, []string{"GOMODCACHE", "GOPATH"})
	if err != nil {
		return "", err
	}
	return domain.GoModCacheOriginOf(os.Getenv("GOMODCACHE"), os.Getenv("GOPATH"), settings[0], settings[1]), nil
}

// goEnvFileToolchain is GOTOOLCHAIN as the go command reads it with the
// GOENV file: the file's value, or $GOROOT/go.env's where the file sets
// none. go env would switch to the toolchain the value names before it
// prints it, so it runs as the toolchain it is, trusted, which the go
// command checks: GOTOOLCHAIN_INTERNAL_SWITCH_VERSION, which a go sets for
// the toolchain it switches to, tells it not to switch again. GOPROXY=off
// keeps a go that switched all the same from downloading anything.
func (e *Environment) goEnvFileToolchain(ctx context.Context, trusted string) (string, error) {
	env, err := read(ctx, e.tools, e.root, []string{"GOTOOLCHAIN=", "GOTOOLCHAIN_INTERNAL_SWITCH_VERSION=" + trusted, "GOPROXY=off"}, "GOTOOLCHAIN")
	if err != nil {
		return "", err
	}
	return env["GOTOOLCHAIN"], nil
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
func (c *Toolchains) pick(ctx context.Context, dir string) (domain.GoToolchain, error) {
	cmd, err := c.env.tools.Command(ctx, dir, "go", "env", "-json", "GOROOT", "GOVERSION")
	if err != nil {
		return domain.GoToolchain{}, errors.New(domain.GoPickFailed(dir, err))
	}
	verify := domain.GoVerificationFor(c.trusted.sumDB, c.trusted.proxy)
	cmd.Env = append(withoutVariables(cmd.Env, switchVariables, runtime.GOOS), "GOSUMDB="+verify.SumDB, "GOPROXY="+verify.Proxy)
	out, err := runEnv(cmd)
	if err != nil {
		return domain.GoToolchain{}, c.unavailable(ctx, dir, err)
	}
	picked, err := decodeExactly(out, "GOROOT", "GOVERSION")
	if err != nil {
		return domain.GoToolchain{}, errors.New(domain.GoPickFailed(dir, err))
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
// it and the fixes (SR-11f).
func (c *Toolchains) unavailable(ctx context.Context, dir string, err error) error {
	version, ok := domain.GoToolchainWanted(err.Error())
	if !ok {
		return errors.New(domain.GoPickFailed(dir, err))
	}
	return errors.New(domain.GoToolchainUnavailable(version, c.askedBy(ctx, dir, version), dir, err.Error()))
}

// askedBy says who asked for the toolchain version in dir: GOTOOLCHAIN,
// in the environment or, when that is empty, in the GOENV file; otherwise
// go.work, when dir is in a workspace, or go.mod.
func (c *Toolchains) askedBy(ctx context.Context, dir, version string) string {
	if environment := os.Getenv("GOTOOLCHAIN"); environment != "" {
		if domain.GoToolchainNames(environment, version) {
			return "GOTOOLCHAIN, set in the environment,"
		}
	} else if domain.GoToolchainNames(c.trusted.fileToolchain, version) {
		return "GOTOOLCHAIN, set in the GOENV file (go env -w),"
	}
	env, err := read(ctx, c.env.tools, dir, nil, "GOWORK", "GOMOD")
	switch {
	case err != nil:
		return "go.mod or go.work"
	case env["GOWORK"] != "" && env["GOWORK"] != "off":
		return "go.work, at " + fmt.Sprintf("%q", env["GOWORK"]) + ","
	}
	return "go.mod, at " + fmt.Sprintf("%q", env["GOMOD"]) + ","
}

// goExecutable is the go command's file name on goos: go.exe on Windows,
// named exactly, so no other extension PATHEXT lists is tried.
func goExecutable(goos string) string {
	if goos == "windows" {
		return "go.exe"
	}
	return "go"
}

// withoutVariables is env without the variables names, compared without
// case on Windows, as it reads them.
func withoutVariables(env, names []string, goos string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.ContainsFunc(names, func(n string) bool { return n == name || goos == "windows" && strings.EqualFold(n, name) })
	})
}

// decodeExactly reads a JSON object of exactly names, each once, each a
// string, and nothing after it.
func decodeExactly(data []byte, names ...string) (map[string]string, error) {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("go env printed %s, not a JSON object", goOutputShown(data))
	}
	values := map[string]string{}
	for dec.More() {
		name, value, err := nameAndValue(dec)
		if err != nil {
			return nil, fmt.Errorf("go env printed %s: %w", goOutputShown(data), err)
		}
		if _, seen := values[name]; seen || !slices.Contains(names, name) {
			return nil, fmt.Errorf("go env printed %s, with %s, which it was not asked for or printed twice", goOutputShown(data), name)
		}
		values[name] = value
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("go env printed %s: %w", goOutputShown(data), err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("go env printed %s, with more after its JSON object", goOutputShown(data))
	}
	if len(values) != len(names) {
		return nil, fmt.Errorf("go env printed %s, without all of %s", goOutputShown(data), strings.Join(names, " and "))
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
		return "", "", fmt.Errorf("the value of %s: %w", name, err)
	}
	return name, value, nil
}

// goOutputShown is go env's output as an error quotes it: shortened. The
// message that shows the error escapes it (domain.GoPickFailed).
func goOutputShown(data []byte) string {
	const limit = 200
	if len(data) > limit {
		return string(data[:limit]) + "..."
	}
	return string(data)
}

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
func TrustedCommand(ctx context.Context, tools *toolpath.Tools, dir string, toolchain domain.GoToolchain, args ...string) (*exec.Cmd, error) {
	cmd, err := tools.Command(ctx, dir, "go", args...)
	if err != nil {
		return nil, err
	}
	runExactly(cmd, toolchain.Command)
	cmd.Env = append(cmd.Env, PinnedEnvironment(toolchain)...)
	return cmd, nil
}

// UserCommand runs toolchain's go with args in dir as a project tool (go
// test, which runs the project's code): by absolute path, with the
// engine's environment, the user's PATH included, and PinnedEnvironment.
func UserCommand(ctx context.Context, dir string, toolchain domain.GoToolchain, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, toolchain.Command, args...)
	runExactly(cmd, toolchain.Command)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), PinnedEnvironment(toolchain)...)
	if runtime.GOOS != "windows" {
		// exec sets PWD to Dir only when it builds the environment itself.
		cmd.Env = append(cmd.Env, "PWD="+dir)
	}
	return cmd
}

// runExactly makes cmd run the file path, absolute, and no other: on
// Windows exec would try the extensions PATHEXT lists after a path that is
// missing (T-25).
func runExactly(cmd *exec.Cmd, path string) {
	cmd.Path, cmd.Err = path, nil
	cmd.Args[0] = path
}

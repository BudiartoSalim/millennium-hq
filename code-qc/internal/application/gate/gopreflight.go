package gate

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// GoPreflight checks the go command's settings before the first Go tool of
// a run: that GOFLAGS, in every place it is set, holds only flags on the
// allowlist (domain.GoFlags), that the GOENV file sets no setting that
// chooses a program the go command runs (domain.GoProgramSettings), that
// the go command can write the build cache it would use, the one `go env
// GOCACHE` reports, so a `go env -w` setting counts, and the checks of the
// trusted go that hold for every folder (see domain.GoRun). GOFLAGS applies
// to every go command the engine runs, so a flag off the allowlist could
// choose which tests run or swap the tools go runs; a GOENV file's CC or
// GOCACHEPROG would make go vet and go test run that program. A sandbox
// with a read-only home leaves the default cache unwritable, and every
// build would fail with an error that does not say how to go on. GOFLAGS
// is checked first, since a GOFLAGS can make go env itself fail; the cgo
// settings after the build cache, since go env would run the C compiler
// and open the build cache to work them out (see domain.GoCgoSettings);
// the trusted go last. The check runs once per run, whichever gate asks
// first, and only when a Go tool is about to run; its domain.GoRun is what
// go vet and go test take their toolchains with, so none is picked before
// it passed. It sets nothing: the fix is a line the user runs.
type GoPreflight struct {
	env port.GoEnvironment

	once    sync.Once
	caches  domain.GoCaches
	run     domain.GoRun
	problem *domain.Finding
}

// NewGoPreflight returns the check, which has probed nothing yet.
func NewGoPreflight(env port.GoEnvironment) *GoPreflight { return &GoPreflight{env: env} }

// goCacheRule is the rule of the finding of a build cache the go command
// cannot write. It is never disableable: the Go tools did not run.
var goCacheRule = port.Rule{Name: "go-cache", Disableable: false}

// goEnvFileRule is the rule of the finding of a GOENV file that sets a
// setting that chooses a program the go command runs. It is never
// disableable: the Go tools did not run.
var goEnvFileRule = port.Rule{Name: "goenv-file", Disableable: false}

// goFlagsRule is the rule of the finding of a GOFLAGS that holds a flag off
// the allowlist. It is never disableable: the Go tools did not run.
var goFlagsRule = port.Rule{Name: "goflags", Disableable: false}

// goToolchainRule is the rule of the finding of a trusted go the engine
// picks no toolchain with: one too old or no release, one whose module
// cache agents can write, or a GOENV file that picks an older toolchain.
// It is never disableable: the Go tools did not run.
var goToolchainRule = port.Rule{Name: "go-toolchain", Disableable: false}

// check is the run the Go tools take their toolchains with, or the finding
// that blocks them: GOFLAGS holds a flag off the allowlist, the GOENV file
// sets a program, the build cache cannot be written, the trusted go is
// refused, or any of them cannot be read.
func (c *GoPreflight) check(ctx context.Context) (domain.GoRun, *domain.Finding) {
	c.once.Do(func() { c.problem = c.probe(ctx) })
	if c.problem == nil {
		return c.run, nil
	}
	problem := *c.problem
	return domain.GoRun{}, &problem
}

// probe asks the go command what GOFLAGS it applies, where its caches are
// and what it is, checks GOFLAGS and the GOENV file's programs, tries to
// write the build cache, and checks the trusted go. GOFLAGS is checked
// first, even when go env failed: the environment's value is known without
// it, and a GOFLAGS of go env's own flags (-changed, -u, -w) is what makes
// it fail. The GOENV file's programs are checked before go env's error is
// reported, since a GOROOT there that does not exist is what makes it
// fail. go env's error is kept in the GOFLAGS finding, since it may come
// from a place whose GOFLAGS could not be read.
func (c *GoPreflight) probe(ctx context.Context) *domain.Finding {
	settings, err := c.env.GoSettings(ctx)
	if problems := settings.Flags.Problems(); len(problems) > 0 {
		message := strings.Join(problems, "; ")
		if err != nil {
			message += fmt.Sprintf("; go env failed as well: %v", err)
		}
		return &domain.Finding{Rule: goFlagsRule.Name, Message: message}
	}
	if problem := c.goEnvFile(ctx, domain.GoProgramSettings()); problem != nil {
		return problem
	}
	if err != nil {
		message := fmt.Sprintf("go env, asked where the build cache is: %v", err)
		return &domain.Finding{Rule: "tool-failed", Message: message + domain.GoEnvFailureHint(message)}
	}
	c.caches = settings.Caches
	if err := c.env.ProbeWritable(c.caches.Build); err != nil {
		return &domain.Finding{Rule: goCacheRule.Name, Message: domain.GoCacheUnwritable(c.caches.Build, err)}
	}
	if problem := c.goEnvFile(ctx, domain.GoCgoSettings()); problem != nil {
		return problem
	}
	run, problem := c.trustedGo(ctx, settings)
	c.run = run
	return problem
}

// goEnvFile is the finding of the GOENV file's settings of names that are
// not at their defaults, or of a go env that could not read them.
func (c *GoPreflight) goEnvFile(ctx context.Context, names []string) *domain.Finding {
	settings, err := c.env.GoEnvFile(ctx, names)
	if err != nil {
		return &domain.Finding{Rule: "tool-failed", Message: fmt.Sprintf("asked whether the GOENV file (go env -w) sets a program the go command runs, or its flags: %v", err)}
	}
	if message, ok := domain.GoEnvFileProblem(settings); ok {
		return &domain.Finding{Rule: goEnvFileRule.Name, Message: message}
	}
	return nil
}

// trustedGo is the run of the trusted go, or the finding that refuses it,
// checked in the order each check needs: its version first, since the
// GOENV file's GOTOOLCHAIN is read by telling it the version it is; then
// the module cache, where a pick could find a planted toolchain; then that
// GOTOOLCHAIN (SR-11a, SR-11b, SR-11e).
func (c *GoPreflight) trustedGo(ctx context.Context, settings domain.GoSettings) (domain.GoRun, *domain.Finding) {
	version := settings.Trusted.Version
	if message, refused := domain.GoTrustedProblem(version); refused {
		return domain.GoRun{}, &domain.Finding{Rule: goToolchainRule.Name, Message: message}
	}
	if problem := c.modCache(ctx, settings.Caches.Modules); problem != nil {
		return domain.GoRun{}, problem
	}
	file, err := c.env.GoEnvFileToolchain(ctx, version)
	if err != nil {
		return domain.GoRun{}, &domain.Finding{Rule: "tool-failed", Message: fmt.Sprintf("go env, asked for the GOENV file's GOTOOLCHAIN: %v", err)}
	}
	run, message, refused := domain.NewGoRun(settings.Trusted, file)
	if refused {
		return domain.GoRun{}, &domain.Finding{Rule: goToolchainRule.Name, Message: message}
	}
	return run, nil
}

// modCache is the finding of a module cache that is not absolute, or that
// lies in, or is reached through, a folder agents can write (SR-2), naming
// where GOMODCACHE was set.
func (c *GoPreflight) modCache(ctx context.Context, location string) *domain.Finding {
	reason := "it is not an absolute path"
	if filepath.IsAbs(location) {
		err := c.env.CheckOutsideAgentFolders(location)
		if err == nil {
			return nil
		}
		reason = fmt.Sprintf("it lies in, or is reached through, a folder agents can write (%v)", err)
	}
	origin, err := c.env.GoModCacheOrigin(ctx)
	if err != nil {
		return &domain.Finding{Rule: goToolchainRule.Name, Message: domain.GoModCacheRefusedFromUnknown(location, reason, err)}
	}
	return &domain.Finding{Rule: goToolchainRule.Name, Message: domain.GoModCacheRefused(location, reason, origin)}
}

// withHint is message with the line that fixes the caches added, when it
// names one of them as unwritable (see domain.GoCaches.GoCacheHint).
func (c *GoPreflight) withHint(message string) string {
	return message + c.caches.GoCacheHint(message)
}

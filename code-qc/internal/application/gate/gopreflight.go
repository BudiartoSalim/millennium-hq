package gate

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// GoPreflight checks the go command's settings before the first Go tool of
// a run: that GOFLAGS, in every place it is set, holds only flags on the
// allowlist (domain.GoFlags), that the GOENV file sets no setting that
// chooses a program the go command runs (domain.GoProgramSettings), and
// that the go command can write the build cache it would use, the one `go
// env GOCACHE` reports, so a `go env -w` setting counts. GOFLAGS applies to
// every go command the engine runs, so a flag off the allowlist could
// choose which tests run or swap the tools go runs; a GOENV file's CC or
// GOCACHEPROG would make go vet and go test run that program. A sandbox
// with a read-only home leaves the default cache unwritable, and every
// build would fail with an error that does not say how to go on. GOFLAGS
// is checked first, since a GOFLAGS can make go env itself fail; the cgo
// settings last, since go env would run the C compiler and open the build
// cache to work them out (see domain.GoCgoSettings). The check runs once per run, whichever gate asks first,
// and only when a Go tool is about to run. It sets nothing: the fix is a
// line the user runs.
type GoPreflight struct {
	env port.GoEnvironment

	once    sync.Once
	caches  domain.GoCaches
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

// check is the finding that blocks the Go tools, if GOFLAGS holds a flag
// off the allowlist, the GOENV file sets a program, the build cache cannot
// be written, or any of them cannot be read.
func (c *GoPreflight) check(ctx context.Context) (domain.Finding, bool) {
	c.once.Do(func() { c.problem = c.probe(ctx) })
	if c.problem == nil {
		return domain.Finding{}, false
	}
	return *c.problem, true
}

// probe asks the go command what GOFLAGS it applies and where its caches
// are, checks GOFLAGS and the GOENV file's programs, and tries to write the
// build cache. GOFLAGS is checked first, even when go env failed: the
// environment's value is known without it, and a GOFLAGS of go env's own
// flags (-changed, -u, -w) is what makes it fail. The GOENV file's programs
// are checked before go env's error is reported, since a GOROOT there that
// does not exist is what makes it fail. go env's error is kept in the
// GOFLAGS finding, since it may come from a place whose GOFLAGS could not
// be read.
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
	return c.goEnvFile(ctx, domain.GoCgoSettings())
}

// goEnvFile is the finding of the GOENV file's settings of names that are
// not at their defaults, or of a go env that could not read them.
func (c *GoPreflight) goEnvFile(ctx context.Context, names []string) *domain.Finding {
	settings, err := c.env.GoEnvFile(ctx, names)
	if err != nil {
		return &domain.Finding{Rule: "tool-failed", Message: fmt.Sprintf("go env, asked for the GOENV file's %s: %v", strings.Join(names, ", "), err)}
	}
	if message, ok := domain.GoEnvFileProblem(settings); ok {
		return &domain.Finding{Rule: goEnvFileRule.Name, Message: message}
	}
	return nil
}

// withHint is message with the line that fixes the caches added, when it
// names one of them as unwritable (see domain.GoCaches.GoCacheHint).
func (c *GoPreflight) withHint(message string) string {
	return message + c.caches.GoCacheHint(message)
}

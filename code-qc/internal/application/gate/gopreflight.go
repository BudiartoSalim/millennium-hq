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
// allowlist (domain.GoFlags), and that the go command can write the build
// cache it would use, the one `go env GOCACHE` reports, so a `go env -w`
// setting counts. GOFLAGS applies to every go command the engine runs, so
// a flag off the allowlist could choose which tests run or swap the tools
// go runs. A sandbox with a read-only home leaves the default cache
// unwritable, and every build would fail with an error that does not say
// how to go on. Both are read by one go env reader, and GOFLAGS is checked
// first, since a GOFLAGS can make go env itself fail. The check runs once
// per run, whichever gate asks first, and only when a Go tool is about to
// run. It sets nothing: the fix is a line the user runs.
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

// goFlagsRule is the rule of the finding of a GOFLAGS that holds a flag off
// the allowlist. It is never disableable: the Go tools did not run.
var goFlagsRule = port.Rule{Name: "goflags", Disableable: false}

// check is the finding that blocks the Go tools, if GOFLAGS holds a flag
// off the allowlist, the build cache cannot be written, or either cannot
// be read.
func (c *GoPreflight) check(ctx context.Context) (domain.Finding, bool) {
	c.once.Do(func() { c.problem = c.probe(ctx) })
	if c.problem == nil {
		return domain.Finding{}, false
	}
	return *c.problem, true
}

// probe asks the go command what GOFLAGS it applies and where its caches
// are, checks GOFLAGS, and tries to write the build cache. GOFLAGS is
// checked first, even when go env failed: the environment's value is known
// without it, and a GOFLAGS of go env's own flags (-changed, -u, -w) is
// what makes it fail. go env's error is kept in the finding, since it may
// come from a place whose GOFLAGS could not be read.
func (c *GoPreflight) probe(ctx context.Context) *domain.Finding {
	settings, err := c.env.GoSettings(ctx)
	if problems := settings.Flags.Problems(); len(problems) > 0 {
		message := strings.Join(problems, "; ")
		if err != nil {
			message += fmt.Sprintf("; go env failed as well: %v", err)
		}
		return &domain.Finding{Rule: goFlagsRule.Name, Message: message}
	}
	if err != nil {
		message := fmt.Sprintf("go env, asked where the build cache is: %v", err)
		return &domain.Finding{Rule: "tool-failed", Message: message + domain.GoEnvFailureHint(message)}
	}
	c.caches = settings.Caches
	if err := c.env.ProbeWritable(c.caches.Build); err != nil {
		return &domain.Finding{Rule: goCacheRule.Name, Message: domain.GoCacheUnwritable(c.caches.Build, err)}
	}
	return nil
}

// withHint is message with the line that fixes the caches added, when it
// names one of them as unwritable (see domain.GoCaches.GoCacheHint).
func (c *GoPreflight) withHint(message string) string {
	return message + c.caches.GoCacheHint(message)
}

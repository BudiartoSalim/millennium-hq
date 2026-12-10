package gate

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// GoCache checks, before the first Go tool of a run, that GOFLAGS holds
// only flags on the allowlist (domain.GoFlags), and that the go command can
// write the build cache it would use: the one `go env GOCACHE` reports, so
// a `go env -w` setting counts. GOFLAGS applies to every go command the
// engine runs, so a flag off the allowlist could choose which tests run or
// swap the tools go runs. A sandbox with a read-only home leaves the
// default cache unwritable, and every build would fail with an error that
// does not say how to go on. The check runs once per run, whichever gate
// asks first, and only when a Go tool is about to run. It sets nothing:
// the fix is a line the user runs.
type GoCache struct {
	env port.GoEnvironment

	once    sync.Once
	caches  domain.GoCaches
	problem *domain.Finding
}

// NewGoCache returns the check, which has probed nothing yet.
func NewGoCache(env port.GoEnvironment) *GoCache { return &GoCache{env: env} }

// goCacheRule is the rule of the finding of a build cache the go command
// cannot write. It is never disableable: the Go tools did not run.
var goCacheRule = port.Rule{Name: "go-cache", Disableable: false}

// goFlagsRule is the rule of the finding of a GOFLAGS that holds a flag off
// the allowlist. It is never disableable: the Go tools did not run.
var goFlagsRule = port.Rule{Name: "goflags", Disableable: false}

// check is the finding that blocks the Go tools, if the build cache cannot
// be written or where it lies cannot be read.
func (c *GoCache) check(ctx context.Context) (domain.Finding, bool) {
	c.once.Do(func() { c.problem = c.probe(ctx) })
	if c.problem == nil {
		return domain.Finding{}, false
	}
	return *c.problem, true
}

// probe asks the go command where its caches are and what GOFLAGS it
// applies, checks GOFLAGS, and tries to write the build cache. GOFLAGS is
// checked first, even when go env failed: the environment's value is known
// without it, and a GOFLAGS of go env's own flags (-changed, -u, -w) is
// what makes it fail.
func (c *GoCache) probe(ctx context.Context) *domain.Finding {
	caches, err := c.env.GoCaches(ctx)
	if problems := caches.Flags.Problems(); len(problems) > 0 {
		return &domain.Finding{Rule: goFlagsRule.Name, Message: strings.Join(problems, "; ")}
	}
	if err != nil {
		message := fmt.Sprintf("go env, asked where the build cache is: %v", err)
		return &domain.Finding{Rule: "tool-failed", Message: message + domain.GoEnvFailureHint(message)}
	}
	c.caches = caches
	if err := c.env.ProbeWritable(caches.Build); err != nil {
		return &domain.Finding{Rule: goCacheRule.Name, Message: domain.GoCacheUnwritable(caches.Build, err)}
	}
	return nil
}

// withHint is message with the line that fixes the caches added, when it
// names one of them as unwritable (see domain.GoCaches.GoCacheHint).
func (c *GoCache) withHint(message string) string {
	return message + c.caches.GoCacheHint(message)
}

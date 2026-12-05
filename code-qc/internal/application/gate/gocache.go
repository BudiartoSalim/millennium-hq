package gate

import (
	"context"
	"fmt"
	"sync"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// GoCache checks, before the first Go tool of a run, that the go command
// can write the build cache it would use: the one `go env GOCACHE` reports,
// so a `go env -w` setting counts. A sandbox with a read-only home leaves
// the default cache unwritable, and every build would fail with an error
// that does not say how to go on. The check runs once per run, whichever
// gate asks first, and only when a Go tool is about to run. It sets
// nothing: the fix is a line the user runs.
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

// check is the finding that blocks the Go tools, if the build cache cannot
// be written or where it lies cannot be read.
func (c *GoCache) check(ctx context.Context) (domain.Finding, bool) {
	c.once.Do(func() { c.problem = c.probe(ctx) })
	if c.problem == nil {
		return domain.Finding{}, false
	}
	return *c.problem, true
}

// probe asks the go command where its caches are and tries to write the
// build cache.
func (c *GoCache) probe(ctx context.Context) *domain.Finding {
	caches, err := c.env.GoCaches(ctx)
	if err != nil {
		message := fmt.Sprintf("go env, asked where the build cache is: %v", err)
		return &domain.Finding{Rule: "tool-failed", Message: message + domain.GoCaches{}.GoCacheHint(message)}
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

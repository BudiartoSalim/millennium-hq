package starter

import (
	"os"
	"sync"
	"time"

	"millennium-code-qc/internal/domain"
)

// registry is the programs that are running, so that KillAll finds them,
// and the lock under which a program is started, stopped and let go: a
// group is signalled only while its leader is not yet reaped.
type registry struct {
	mu      sync.Mutex
	running map[*Cmd]struct{}
	// closed is set by KillAll: no program starts after it.
	closed bool
}

// live is the engine's one registry.
var live = newRegistry()

func newRegistry() *registry { return &registry{running: map[*Cmd]struct{}{}} }

// KillAll kills every program the starter started that is still running,
// each with its whole process group on Linux and macOS, and lets no
// program start after it: Start then returns an error wrapping
// ErrStopped. The Wait of each program it killed returns a *StoppedError
// wrapping ErrStopped. It does not wait for them to end, and returns what
// it killed, each with its deadline and the special files found where it
// reads, as a timeout's message names them (SR-22g), looked at after the
// kill.
//
// It is for a watchdog that gives the hook's one answer when the hook's
// budget runs out, whatever the engine is doing (SR-22a), and for the
// engine's exit after SIGINT or SIGTERM (SR-22c): call it, then answer
// and exit. It is safe to call from any goroutine, and more than once.
func KillAll() []domain.ProgramTimeout {
	killed := live.killAll()
	described := make([]domain.ProgramTimeout, len(killed))
	for i, c := range killed {
		described[i] = c.described()
	}
	return described
}

// killAll is KillAll's kill: it returns the programs it killed.
func (r *registry) killAll() []*Cmd {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	killed := make([]*Cmd, 0, len(r.running))
	for c := range r.running {
		if c.cause == nil {
			c.cause = ErrStopped
		}
		killGroup(c.Process)
		killed = append(killed, c)
	}
	return killed
}

// start starts c, records it as running and starts its timer, or says why
// it did not start.
func (r *registry) start(c *Cmd) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return &StoppedError{Program: c.name(), Cause: ErrStopped}
	}
	c.deadline = c.deadlineFrom(time.Now())
	if err := c.Cmd.Start(); err != nil {
		if cause := c.ctx.Err(); cause != nil {
			return c.stopped(cause)
		}
		return err
	}
	if c.Limit > 0 {
		c.timer = time.AfterFunc(c.Limit, func() { _ = r.stop(c, errLimit) })
	}
	r.running[c] = struct{}{}
	return nil
}

// stop kills c's group for cause, the first cause it is given being the
// one kept, unless c's leader exited already: then it returns
// os.ErrProcessDone, as exec expects of a Cancel that found nothing to do.
func (r *registry) stop(c *Cmd, cause error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c.Process == nil || c.done {
		return os.ErrProcessDone
	}
	if c.cause == nil {
		c.cause = cause
	}
	killGroup(c.Process)
	return nil
}

// retire lets c go once its leader exited and before it is reaped: what is
// left of its group is killed, a process that outlived the program having
// no part in its answer, and the group is never signalled again.
func (r *registry) retire(c *Cmd) {
	r.mu.Lock()
	defer r.mu.Unlock()
	killRest(c.Process)
	c.done = true
	delete(r.running, c)
}

// forget lets c go after it was reaped, where the OS could not tell the
// engine when its leader exited without reaping it.
func (r *registry) forget(c *Cmd) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c.done = true
	delete(r.running, c)
}

// causeOf is why the engine stopped c, nil if it did not.
func (r *registry) causeOf(c *Cmd) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return c.cause
}

package usecase

import (
	"errors"
	"sync"
	"testing"
	"time"

	"millennium-code-qc/internal/domain"
)

// gatedAttempts is an attempt store whose Increment waits until the test
// lets it end, and says when it started, as a slow file system does.
type gatedAttempts struct {
	memoryAttempts
	started chan struct{}
	release chan struct{}
}

func newGatedAttempts() *gatedAttempts {
	return &gatedAttempts{memoryAttempts: memoryAttempts{counts: map[string]int{}}, started: make(chan struct{}, 8), release: make(chan struct{})}
}

func (g *gatedAttempts) Increment(key string) (int, error) {
	g.started <- struct{}{}
	<-g.release
	return g.memoryAttempts.Increment(key)
}

// passed is a run of an opted-in repository that passed.
var passed = []StopRun{{Report: domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "g"}}}}}

// SR-22f1: the timer's count and the Stop's decision take one lock. A pass
// that comes while the count is being written waits for it and then
// removes it; a decision at the budget does not wait but blocks uncounted;
// and once the Stop is decided the timer writes nothing.
func TestAStopIsCountedAtMostOnceAndAPassRemovesItsCount(t *testing.T) {
	store := newGatedAttempts()
	count := NewStopAttempts(store).Begin("k")
	timer := make(chan struct{})
	go func() { count.Count(); close(timer) }()
	<-store.started
	if v := count.DecideNow(passed); !v.Block || !errors.Is(v.Uncounted, ErrCountInFlight) {
		t.Fatalf("at the budget, with the count being written: %+v; want blocked uncounted, without waiting", v)
	}
	decided := make(chan StopVerdict)
	go func() { decided <- count.Decide(passed) }()
	select {
	case v := <-decided:
		t.Fatalf("the pass decided before the count was written: %+v", v)
	case <-time.After(50 * time.Millisecond):
	}
	close(store.release)
	<-timer
	if v := <-decided; v.Block || v.Uncounted != nil || store.counts["k"] != 0 {
		t.Fatalf("the pass after the count: %+v, count %d; want a pass that removed the count", v, store.counts["k"])
	}
	count.Count()
	if store.increments != 1 || store.counts["k"] != 0 {
		t.Fatalf("%d counts written, count %d; want the decided Stop never counted again", store.increments, store.counts["k"])
	}
}

// SR-22f1: a timer and a decision racing each other count a blocked Stop
// once, whichever comes first.
func TestATimerAndADecisionCountAStopOnce(t *testing.T) {
	failing := []StopRun{{Problem: errors.New("broken")}}
	for range 50 {
		store := &memoryAttempts{counts: map[string]int{}}
		count := NewStopAttempts(store).Begin("k")
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); count.Count() }()
		v := count.Decide(failing)
		wg.Wait()
		if store.increments != 1 || v.Attempt != 1 || !v.Block {
			t.Fatalf("%d counts written, verdict %+v; want one, attempt 1", store.increments, v)
		}
	}
}

// SR-22f4: at the budget, a Stop the timer counted is decided from that
// count, and one it had not counted is blocked uncounted; neither writes.
func TestDecideNowWritesNothing(t *testing.T) {
	store := &memoryAttempts{counts: map[string]int{"k": MaxStopAttempts}}
	counted := NewStopAttempts(store).Begin("k")
	counted.Count()
	if v := counted.DecideNow(nil); !v.Escalate || v.Attempt != MaxStopAttempts+1 {
		t.Fatalf("a counted Stop at the budget: %+v; want it escalated", v)
	}
	uncounted := NewStopAttempts(store).Begin("other")
	if v := uncounted.DecideNow(nil); !v.Block || !errors.Is(v.Uncounted, ErrNotCounted) || store.increments != 1 {
		t.Fatalf("an uncounted Stop at the budget: %+v, %d writes; want blocked uncounted, nothing written", v, store.increments)
	}
	failing := NewStopAttempts(&memoryAttempts{err: errors.New("disk full")}).Begin("k")
	failing.Count()
	if v := failing.DecideNow(nil); !v.Block || v.Uncounted == nil || errors.Is(v.Uncounted, ErrNotCounted) {
		t.Fatalf("a Stop whose count failed, at the budget: %+v; want the counter's error", v)
	}
}

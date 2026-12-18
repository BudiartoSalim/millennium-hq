package toolpath

import (
	"sync/atomic"
	"testing"
)

// EachInParallel calls f once for each index, none when there is none, and
// never has more than MaxInFlight calls running at once.
func TestEachInParallel(t *testing.T) {
	for _, n := range []int{0, 1, MaxInFlight, 3*MaxInFlight + 1} {
		calls := make([]int, n)
		var running, most atomic.Int32
		EachInParallel(n, func(i int) {
			now := running.Add(1)
			for seen := most.Load(); now > seen && !most.CompareAndSwap(seen, now); seen = most.Load() {
			}
			calls[i]++
			running.Add(-1)
		})
		for i, c := range calls {
			if c != 1 {
				t.Errorf("n=%d: index %d called %d times", n, i, c)
			}
		}
		if most.Load() > MaxInFlight {
			t.Errorf("n=%d: %d calls ran at once, more than %d", n, most.Load(), MaxInFlight)
		}
	}
}

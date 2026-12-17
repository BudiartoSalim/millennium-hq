package toolpath

import "sync"

// maxInFlight bounds the calls eachInParallel makes at once. On a Windows
// drive under WSL each file system call is a round trip to Windows of
// about half a millisecond, and calls in flight together overlap: looking
// up 30 worktrees, or following 20 PATH folders there, one after the other
// took 40 to 60 ms, and several at once a quarter of that or less. gitrepo
// bounds its reads alike.
const maxInFlight = 16

// eachInParallel calls f with each index below n, at most maxInFlight at a
// time, and returns once every call has. Each call writes only its own
// result, which the caller reads after.
func eachInParallel(n int, f func(i int)) {
	indexes := make(chan int)
	var wg sync.WaitGroup
	for range min(n, maxInFlight) {
		wg.Go(func() {
			for i := range indexes {
				f(i)
			}
		})
	}
	for i := range n {
		indexes <- i
	}
	close(indexes)
	wg.Wait()
}

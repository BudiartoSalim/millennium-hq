package toolpath

import "sync"

// MaxInFlight bounds the calls EachInParallel makes at once. On a Windows
// drive under WSL each file system call is a round trip to Windows of
// about half a millisecond, and calls in flight together overlap: reading
// 30 worktree records, which every hook does before its first git call,
// took 85 to 145 ms one after the other, and 22 ms with 8 or more at once;
// looking up 30 worktrees, or following 20 PATH folders there, took 40 to
// 60 ms, and several at once a quarter of that or less. More gained
// nothing there.
const MaxInFlight = 16

// EachInParallel calls f with each index below n, at most MaxInFlight at a
// time, and returns once every call has. Each call writes only its own
// result, which the caller reads after. gitrepo reads the worktree records
// with it too, so both walks are bounded alike.
func EachInParallel(n int, f func(i int)) {
	indexes := make(chan int)
	var wg sync.WaitGroup
	for range min(n, MaxInFlight) {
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

 1	package application
 2
 3	import (
 4		"context"
 5		"time"
 6	)
 7
 8	// Clock tells the use cases the time.
 9	type Clock func() time.Time
10
11	// CastVote records one vote on a poll and saves it. It returns the
12	// domain's errors unchanged.
13	func CastVote(ctx context.Context, store PollStore, now Clock, pollID string, option int) error {
14		poll, err := store.Poll(ctx, pollID)
15		if err != nil {
16			return err
17		}
18		if err := poll.Vote(option, now()); err != nil {
19			return err
20		}
21		return store.Save(ctx, poll)
22	}

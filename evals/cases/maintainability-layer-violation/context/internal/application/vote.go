 1	package application
 2
 3	import (
 4		"context"
 5
 6		"example.com/pollbox/internal/domain"
 7	)
 8
 9	// VoteStore is the port the vote use case saves through.
10	type VoteStore interface {
11		Poll(ctx context.Context, id string) (domain.Poll, error)
12		SaveVote(ctx context.Context, poll domain.Poll, vote domain.Vote) error
13	}
14
15	// CastVote records one vote on a poll.
16	func CastVote(ctx context.Context, store VoteStore, pollID string, vote domain.Vote) error {
17		poll, err := store.Poll(ctx, pollID)
18		if err != nil {
19			return err
20		}
21		return store.SaveVote(ctx, poll, vote)
22	}

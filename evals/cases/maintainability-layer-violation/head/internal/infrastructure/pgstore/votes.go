 1	package pgstore
 2
 3	import (
 4		"context"
 5		"time"
 6
 7		"example.com/pollbox/internal/domain"
 8	)
 9
10	// SaveVote stores a vote. Votes after the poll's deadline are refused.
11	func (s *Store) SaveVote(ctx context.Context, poll domain.Poll, vote domain.Vote) error {
12		if time.Now().After(poll.Deadline) {
13			return domain.ErrPollClosed
14		}
15		_, err := s.db.ExecContext(ctx,
16			`INSERT INTO votes (poll_id, voter_id, option) VALUES ($1, $2, $3)`,
17			poll.ID, vote.VoterID, vote.Option)
18		return err
19	}

 1	package memstore
 2
 3	import (
 4		"context"
 5
 6		"example.com/pollbox/internal/domain"
 7	)
 8
 9	// SaveVote stores a vote in memory.
10	func (s *Store) SaveVote(_ context.Context, poll domain.Poll, vote domain.Vote) error {
11		s.mu.Lock()
12		defer s.mu.Unlock()
13		s.votes[poll.ID] = append(s.votes[poll.ID], vote)
14		return nil
15	}

// Package memstore keeps polls in memory, for a single instance.
package memstore

import (
	"context"
	"fmt"
	"sync"

	"example.com/pollbox/internal/application"
	"example.com/pollbox/internal/domain"
)

// Store is an application.PollStore safe for concurrent use.
type Store struct {
	mu    sync.Mutex
	polls map[string]*domain.Poll
}

// New returns an empty store.
func New() *Store {
	return &Store{polls: map[string]*domain.Poll{}}
}

// Add stores a copy of poll; an id already in use is an error.
func (s *Store) Add(_ context.Context, poll *domain.Poll) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.polls[poll.ID]; taken {
		return fmt.Errorf("poll id %s is already in use", poll.ID)
	}
	s.polls[poll.ID] = poll.Clone()
	return nil
}

// Get returns a copy of the poll.
func (s *Store) Get(_ context.Context, id string) (*domain.Poll, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	poll, ok := s.polls[id]
	if !ok {
		return nil, application.ErrNoSuchPoll
	}
	return poll.Clone(), nil
}

// Update runs change on a copy and keeps it only when change succeeds.
func (s *Store) Update(_ context.Context, id string, change func(*domain.Poll) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	poll, ok := s.polls[id]
	if !ok {
		return application.ErrNoSuchPoll
	}
	changed := poll.Clone()
	if err := change(changed); err != nil {
		return err
	}
	s.polls[id] = changed
	return nil
}

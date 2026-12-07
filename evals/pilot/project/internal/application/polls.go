// Package application holds pollbox's use cases and the ports they need.
package application

import (
	"context"
	"errors"
	"fmt"

	"example.com/pollbox/internal/domain"
)

// ErrNoSuchPoll is returned when a poll id names no poll.
var ErrNoSuchPoll = errors.New("no such poll")

// PollStore keeps polls. Update runs change on the stored poll and saves
// the result only if change returns nil, with no other update in between.
type PollStore interface {
	Add(ctx context.Context, poll *domain.Poll) error
	Get(ctx context.Context, id string) (*domain.Poll, error)
	Update(ctx context.Context, id string, change func(*domain.Poll) error) error
}

// IDs returns a new, unguessable poll id.
type IDs func() (string, error)

// Polls are the use cases on polls.
type Polls struct {
	Store PollStore
	NewID IDs
}

// Create stores a new poll and returns its id.
func (p Polls) Create(ctx context.Context, question string, options []string) (string, error) {
	id, err := p.NewID()
	if err != nil {
		return "", fmt.Errorf("new poll id: %w", err)
	}
	poll, err := domain.NewPoll(id, question, options)
	if err != nil {
		return "", err
	}
	if err := p.Store.Add(ctx, poll); err != nil {
		return "", fmt.Errorf("store poll %s: %w", id, err)
	}
	return id, nil
}

// Vote counts one vote on a poll.
func (p Polls) Vote(ctx context.Context, id string, option int) error {
	return p.Store.Update(ctx, id, func(poll *domain.Poll) error {
		return poll.Vote(option)
	})
}

// Get returns a poll, with its results.
func (p Polls) Get(ctx context.Context, id string) (*domain.Poll, error) {
	return p.Store.Get(ctx, id)
}

package application

import (
	"context"
	"errors"
	"testing"

	"example.com/pollbox/internal/domain"
)

// fakeStore is a PollStore over a map; addErr fails every Add.
type fakeStore struct {
	polls  map[string]*domain.Poll
	addErr error
}

func (f *fakeStore) Add(_ context.Context, poll *domain.Poll) error {
	if f.addErr != nil {
		return f.addErr
	}
	f.polls[poll.ID] = poll
	return nil
}

func (f *fakeStore) Get(_ context.Context, id string) (*domain.Poll, error) {
	poll, ok := f.polls[id]
	if !ok {
		return nil, ErrNoSuchPoll
	}
	return poll.Clone(), nil
}

func (f *fakeStore) Update(_ context.Context, id string, change func(*domain.Poll) error) error {
	poll, ok := f.polls[id]
	if !ok {
		return ErrNoSuchPoll
	}
	return change(poll)
}

func fixedID() (string, error) { return "p1", nil }

func newPolls() (Polls, *fakeStore) {
	store := &fakeStore{polls: map[string]*domain.Poll{}}
	return Polls{Store: store, NewID: fixedID}, store
}

func TestCreateThenVoteThenGet(t *testing.T) {
	polls, _ := newPolls()
	ctx := context.Background()
	id, err := polls.Create(ctx, "Lunch?", []string{"pizza", "soup"})
	if err != nil || id != "p1" {
		t.Fatalf("create: %q, %v", id, err)
	}
	if err := polls.Vote(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	poll, err := polls.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got := poll.Results()[1].Votes; got != 1 {
		t.Fatalf("soup has %d votes, want 1", got)
	}
}

func TestCreateFailures(t *testing.T) {
	idErr := errors.New("no entropy")
	storeErr := errors.New("disk full")
	tests := []struct {
		name    string
		ids     IDs
		addErr  error
		options []string
		want    error
	}{
		{"id source fails", func() (string, error) { return "", idErr }, nil, []string{"a", "b"}, idErr},
		{"invalid poll", fixedID, nil, []string{"a"}, domain.ErrInvalidPoll},
		{"store fails", fixedID, storeErr, []string{"a", "b"}, storeErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			polls, store := newPolls()
			polls.NewID = tt.ids
			store.addErr = tt.addErr
			if _, err := polls.Create(context.Background(), "q", tt.options); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestVoteReturnsDomainAndStoreErrors(t *testing.T) {
	polls, _ := newPolls()
	ctx := context.Background()
	if _, err := polls.Create(ctx, "q", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := polls.Vote(ctx, "p1", 5); !errors.Is(err, domain.ErrNoSuchOption) {
		t.Errorf("bad option: got %v", err)
	}
	if err := polls.Vote(ctx, "nope", 0); !errors.Is(err, ErrNoSuchPoll) {
		t.Errorf("missing poll: got %v", err)
	}
}

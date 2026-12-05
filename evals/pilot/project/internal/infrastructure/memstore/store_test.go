package memstore

import (
	"context"
	"errors"
	"sync"
	"testing"

	"example.com/pollbox/internal/application"
	"example.com/pollbox/internal/domain"
)

func newPoll(t *testing.T) *domain.Poll {
	t.Helper()
	poll, err := domain.NewPoll("p1", "q", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	return poll
}

func TestAddRefusesATakenID(t *testing.T) {
	s, ctx := New(), context.Background()
	if err := s.Add(ctx, newPoll(t)); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(ctx, newPoll(t)); err == nil {
		t.Fatal("a second poll with the same id was accepted")
	}
}

func TestMissingPoll(t *testing.T) {
	s, ctx := New(), context.Background()
	if _, err := s.Get(ctx, "none"); !errors.Is(err, application.ErrNoSuchPoll) {
		t.Errorf("get: %v", err)
	}
	if err := s.Update(ctx, "none", func(*domain.Poll) error { return nil }); !errors.Is(err, application.ErrNoSuchPoll) {
		t.Errorf("update: %v", err)
	}
}

func TestFailedUpdateKeepsThePoll(t *testing.T) {
	s, ctx := New(), context.Background()
	if err := s.Add(ctx, newPoll(t)); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	err := s.Update(ctx, "p1", func(p *domain.Poll) error {
		_ = p.Vote(0)
		return refused
	})
	if !errors.Is(err, refused) {
		t.Fatalf("got %v", err)
	}
	poll, err := s.Get(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if poll.Results()[0].Votes != 0 {
		t.Fatal("a failed update was kept")
	}
}

func TestConcurrentVotesAreAllCounted(t *testing.T) {
	s, ctx := New(), context.Background()
	if err := s.Add(ctx, newPoll(t)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.Update(ctx, "p1", func(p *domain.Poll) error { return p.Vote(1) })
		}()
	}
	wg.Wait()
	poll, err := s.Get(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if got := poll.Results()[1].Votes; got != 100 {
		t.Fatalf("%d votes, want 100", got)
	}
}

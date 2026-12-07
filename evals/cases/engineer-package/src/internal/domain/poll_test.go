 1	package domain
 2
 3	import (
 4		"errors"
 5		"testing"
 6		"time"
 7	)
 8
 9	var deadline = time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)
10
11	func newPoll() *Poll {
12		return &Poll{ID: "p1", Options: []string{"yes", "no"}, Deadline: deadline}
13	}
14
15	func TestVoteCountsTheOption(t *testing.T) {
16		p := newPoll()
17		if err := p.Vote(1, deadline.Add(-time.Hour)); err != nil {
18			t.Fatal(err)
19		}
20		if p.Count(1) != 1 || p.Count(0) != 0 {
21			t.Fatalf("counts %d, %d", p.Count(0), p.Count(1))
22		}
23	}
24
25	func TestVoteRefusesAnUnknownOption(t *testing.T) {
26		for _, option := range []int{-1, 2} {
27			if err := newPoll().Vote(option, deadline.Add(-time.Hour)); !errors.Is(err, ErrNoSuchOption) {
28				t.Errorf("option %d: got %v", option, err)
29			}
30		}
31	}

package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestNewPollRefusesBadShapes(t *testing.T) {
	long := strings.Repeat("x", MaxTextLength+1)
	tests := []struct {
		name     string
		question string
		options  []string
	}{
		{"empty question", " ", []string{"a", "b"}},
		{"long question", long, []string{"a", "b"}},
		{"one option", "q", []string{"a"}},
		{"eleven options", "q", strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",")},
		{"empty option", "q", []string{"a", ""}},
		{"long option", "q", []string{"a", long}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewPoll("p1", tt.question, tt.options); !errors.Is(err, ErrInvalidPoll) {
				t.Fatalf("got %v, want ErrInvalidPoll", err)
			}
		})
	}
}

func TestVoteCountsAndResultsKeepOrder(t *testing.T) {
	p, err := NewPoll("p1", "Lunch?", []string{"pizza", "salad", "soup"})
	if err != nil {
		t.Fatal(err)
	}
	for _, option := range []int{2, 0, 2} {
		if err := p.Vote(option); err != nil {
			t.Fatal(err)
		}
	}
	want := []Result{{"pizza", 1}, {"salad", 0}, {"soup", 2}}
	if got := p.Results(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestVoteRefusesUnknownOptions(t *testing.T) {
	p, err := NewPoll("p1", "q", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	for _, option := range []int{-1, 2, MaxOptions} {
		if err := p.Vote(option); !errors.Is(err, ErrNoSuchOption) {
			t.Errorf("option %d: got %v", option, err)
		}
	}
}

func TestCloneSharesNothing(t *testing.T) {
	p, err := NewPoll("p1", "q", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	c := p.Clone()
	if err := c.Vote(0); err != nil {
		t.Fatal(err)
	}
	c.Options[1] = "changed"
	if p.Results()[0].Votes != 0 || p.Options[1] != "b" {
		t.Fatalf("the original changed: %v", p.Results())
	}
}

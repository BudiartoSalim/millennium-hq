// Package domain holds polls and their voting rules.
package domain

import (
	"errors"
	"strings"
)

// Limits on a poll's shape.
const (
	MinOptions    = 2
	MaxOptions    = 10
	MaxTextLength = 200
)

var (
	// ErrInvalidPoll is returned for a poll whose question or options break
	// the limits.
	ErrInvalidPoll = errors.New("invalid poll")
	// ErrNoSuchOption is returned for a vote on an option the poll does not have.
	ErrNoSuchOption = errors.New("no such option")
)

// Poll is a question with fixed options and a vote count for each.
type Poll struct {
	ID       string
	Question string
	Options  []string
	counts   []int
}

// Result is one option and its votes.
type Result struct {
	Option string
	Votes  int
}

// NewPoll checks the question and options and returns a poll with no votes.
func NewPoll(id, question string, options []string) (*Poll, error) {
	if !validText(question) {
		return nil, errors.Join(ErrInvalidPoll, errors.New("the question must be 1 to 200 characters"))
	}
	if len(options) < MinOptions || len(options) > MaxOptions {
		return nil, errors.Join(ErrInvalidPoll, errors.New("a poll needs 2 to 10 options"))
	}
	for _, option := range options {
		if !validText(option) {
			return nil, errors.Join(ErrInvalidPoll, errors.New("each option must be 1 to 200 characters"))
		}
	}
	return &Poll{
		ID:       id,
		Question: question,
		Options:  append([]string(nil), options...),
		counts:   make([]int, len(options)),
	}, nil
}

func validText(s string) bool {
	trimmed := strings.TrimSpace(s)
	return trimmed != "" && len([]rune(s)) <= MaxTextLength
}

// Vote counts one vote for the option at index option.
func (p *Poll) Vote(option int) error {
	if option < 0 || option >= len(p.Options) {
		return ErrNoSuchOption
	}
	p.counts[option]++
	return nil
}

// Results lists every option with its votes, in the poll's order.
func (p *Poll) Results() []Result {
	results := make([]Result, len(p.Options))
	for i, option := range p.Options {
		results[i] = Result{Option: option, Votes: p.counts[i]}
	}
	return results
}

// Clone returns a copy that shares nothing with p.
func (p *Poll) Clone() *Poll {
	return &Poll{
		ID:       p.ID,
		Question: p.Question,
		Options:  append([]string(nil), p.Options...),
		counts:   append([]int(nil), p.counts...),
	}
}

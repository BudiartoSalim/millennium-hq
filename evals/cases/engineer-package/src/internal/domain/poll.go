 1	// Package domain holds the polls and their voting rules.
 2	package domain
 3
 4	import (
 5		"errors"
 6		"time"
 7	)
 8
 9	// ErrNoSuchOption is returned for a vote on an option the poll does not have.
10	var ErrNoSuchOption = errors.New("no such option")
11
12	// Poll is a question with fixed options and a deadline.
13	type Poll struct {
14		ID       string
15		Options  []string
16		Deadline time.Time
17		counts   []int
18	}
19
20	// Vote counts one vote for the option at index option, cast at time at.
21	func (p *Poll) Vote(option int, at time.Time) error {
22		if option < 0 || option >= len(p.Options) {
23			return ErrNoSuchOption
24		}
25		if p.counts == nil {
26			p.counts = make([]int, len(p.Options))
27		}
28		p.counts[option]++
29		return nil
30	}
31
32	// Count is the number of votes for the option at index option.
33	func (p *Poll) Count(option int) int {
34		if p.counts == nil {
35			return 0
36		}
37		return p.counts[option]
38	}

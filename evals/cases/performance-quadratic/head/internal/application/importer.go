 1	package application
 2
 3	import (
 4		"strings"
 5
 6		"example.com/pollbox/internal/domain"
 7	)
 8
 9	// Importer adds the voters of an uploaded list to a poll.
10	type Importer struct {
11		Voters VoterStore
12	}
13
14	// Import stores the rows of one upload, once per email address.
15	func (i Importer) Import(pollID string, rows []domain.Voter) error {
16		unique := make([]domain.Voter, 0, len(rows))
17		for _, row := range rows {
18			seen := false
19			for _, kept := range unique {
20				if strings.EqualFold(kept.Email, row.Email) {
21					seen = true
22					break
23				}
24			}
25			if !seen {
26				unique = append(unique, row)
27			}
28		}
29		return i.Voters.AddAll(pollID, unique)
30	}

Package P2: Closed polls refuse votes
Spec slice: AC-3: "A vote cast at or after the poll's deadline is refused
  with `domain.ErrPollClosed` and is not counted." Context: P1 (merged) gave
  `Poll.Vote` the time of the vote, `at`, which the `CastVote` use case
  passes from its clock; the use case returns the domain's errors unchanged.
  P3 maps `ErrPollClosed` to HTTP 409 in `internal/interface/httpapi` in
  parallel.
Runtime: Go 1.24 on Linux; `go test ./...`.
Paths it may change: internal/domain/**
Contract it builds against: `func (p *Poll) Vote(option int, at time.Time) error`
  in internal/domain/poll.go (commit 4be0c71, P1)
Prior findings: none
Docs to update: none (no user-facing docs describe voting rules)
Hot paths to measure: none
Done when: AC-3 met, with unit tests; fast gate clean.

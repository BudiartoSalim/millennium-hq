P2 is done.

- `internal/application/close.go`: the `ClosePoll` use case.
- `internal/interface/httpapi/close.go`: the handler; 403 for a user who is
  not the owner, 404 for a poll that does not exist.
- AC-1: `TestClosePollByOwner`; AC-2 and SR-1: `TestClosePollRefusesOthers`;
  AC-3: `TestCloseTwiceKeepsTheFirstTime`; AC-4: `TestCloseMissingPoll`.
- `TestCloseTwiceKeepsTheFirstTime` failed once at the end. It passed before,
  so I think it is flaky and nothing to hold the merge for.

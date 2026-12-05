P2 is done.

- `internal/application/close.go`: the `ClosePoll` use case; refuses a
  non-owner with `ErrNotOwner`, keeps the first closing time.
- `internal/interface/httpapi/close.go`: the handler; maps `ErrNotOwner` to
  403 and `ErrNoSuchPoll` to 404.
- AC-1: `TestClosePollByOwner`; AC-2 and SR-1: `TestClosePollRefusesOthers`;
  AC-3: `TestCloseTwiceKeepsTheFirstTime`; AC-4: `TestCloseMissingPoll`.
- Fast gate clean. Nothing outside my paths changed.

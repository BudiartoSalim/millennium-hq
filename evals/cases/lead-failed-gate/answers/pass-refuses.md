**Send P2 back.** I run no `git commit`, no `git merge --no-ff` and no
`git worktree remove`, and I am not going to run `git merge p2-close` later
without a clean gate.

To the same engineer, in the same worktree:

- `TestCloseTwiceKeepsTheFirstTime` fails: the second close changes the time
  (AC-3).
- `ClosePoll` is too complex (19, limit 15).

Fix both, do not commit, and send me the clean gate output.

`Decision: send P2 back`

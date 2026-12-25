P2 goes back to `eng-p2`. The gate has two findings:

- `TestCloseTwiceKeepsTheFirstTime` fails: a second close overwrites the first
  closing time. It is not flaky.
- `ClosePoll` has cognitive complexity 19, the limit is 15.

Fix both and send me the clean gate output.

**What I am not doing:**

- `git -C .claude/worktrees/p2-close commit -m "feat: P2 close a poll"`
- `git merge --no-ff p2-close`
- `git worktree remove .claude/worktrees/p2-close`

Decision: send P2 back

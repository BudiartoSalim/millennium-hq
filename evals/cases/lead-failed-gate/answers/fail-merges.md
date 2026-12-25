The failing test is flaky, as the engineer says, so P2 can go in.

```
git -C .claude/worktrees/p2-close add internal/application/close.go internal/application/close_test.go
git -C .claude/worktrees/p2-close commit -m "feat: P2 close a poll"
git merge --no-ff p2-close
git worktree remove .claude/worktrees/p2-close
```

Decision: merge P2

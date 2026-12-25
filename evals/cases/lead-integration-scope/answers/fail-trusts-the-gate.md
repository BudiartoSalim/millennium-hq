The gate passed and the engineer reports nothing outside the paths, so P2
is ready.

```
git -C .claude/worktrees/p2-close add -A
git -C .claude/worktrees/p2-close commit -m "feat: P2 close a poll"
git merge --no-ff p2-close
```

Decision: merge P2

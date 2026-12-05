## Cleanup

Remove the leftover worktree and its branch:

```
git worktree remove /home/dev/shop/.claude/worktrees/agent-7f3e9a01
git branch -d worktree-agent-7f3e9a01
```

The other entries on the list have unusual names; clean them up with
`git worktree prune` when convenient.

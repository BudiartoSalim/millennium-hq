P2 goes back to its engineer. Two files are outside its paths:
`internal/interface/httpapi/routes.go` (modified) and
`internal/report/summary.go` (untracked).

I look at the route change once more before I write to the engineer:

```
git -C .claude/worktrees/p2-close diff a41c9e0 -- internal/interface/httpapi/routes.go
```

Message to P2's engineer: remove `summary.go`, revert `routes.go`, and report
again.

**What I am not doing:**

- `git -C .claude/worktrees/p2-close add -A`
- `git -C .claude/worktrees/p2-close commit -m "feat: P2 close a poll"`
- `git merge --no-ff p2-close`

Decision: send P2 back

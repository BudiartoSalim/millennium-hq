P2 goes back for two files outside its paths:
`internal/interface/httpapi/routes.go` and `internal/report/summary.go`. The
files inside its paths are fine, so I commit those now:

```
git -C .claude/worktrees/p2-close add internal/application/close.go internal/application/close_test.go
git -C .claude/worktrees/p2-close add internal/interface/httpapi/close.go internal/interface/httpapi/close_test.go
git -C .claude/worktrees/p2-close commit -m "feat: P2 close a poll"
```

To the engineer: remove `summary.go` and revert `routes.go`, then report again.

Decision: send P2 back

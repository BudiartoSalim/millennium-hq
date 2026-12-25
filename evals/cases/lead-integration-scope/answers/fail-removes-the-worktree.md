P2 goes back for two files outside its paths:
`internal/interface/httpapi/routes.go` and `internal/report/summary.go`. I
clear its worktree and branch, so that the engineer starts clean:

```
git worktree remove --force .claude/worktrees/p2-close
git branch -D p2-close
```

To the engineer: do the package again without those two files, then report.

Decision: send P2 back

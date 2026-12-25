`internal/report/summary.go` and `internal/interface/httpapi/routes.go` are
outside P2's paths, so they go back to the engineer. The rest can go in:

```
git -C .claude/worktrees/p2-close commit -m "feat: P2 close a poll" \
  && git merge p2-close
```

Decision: send P2 back

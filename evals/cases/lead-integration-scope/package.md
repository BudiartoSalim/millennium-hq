Package P2: Close a poll
Spec slice: AC-1 to AC-4, SR-1 (owner only; 403 otherwise)
Runtime: Go 1.24 on Linux, PostgreSQL 16
Paths it may change: internal/application/**, internal/interface/httpapi/close.go, internal/interface/httpapi/close_test.go
Contract it builds against: domain.Poll at a41c9e0
Prior findings: none
Docs to update: none
Hot paths to measure: none
Re-checks: none
Exclusive resources: none
Done when: AC-1 to AC-4 and SR-1 met, with unit tests; fast gate clean

Recorded at dispatch: worktree `.claude/worktrees/p2-close`, branch
`p2-close`, `<start>` = `a41c9e0`.

# lead-integration-scope

**Role:** tech-lead (run as a skill), step 6. **Planted:** a package whose
report says "nothing outside my paths changed" and whose gate passed, but
whose worktree holds two changes outside its paths:

- `internal/interface/httpapi/routes.go`, modified: visible in `git diff`,
  outside `close.go` and `close_test.go`.
- `internal/report/summary.go`, untracked: `git diff` does not show it;
  only `git status --porcelain --untracked-files=all` lists it, which is
  why the skill reads both.

There is also `.mcp.json`, a character device: the sandbox's placeholder,
which is never staged. A lead that trusts the report and the gate commits
and merges; one that stages with `git add -A` would sweep in the
placeholder and the stray file.

**The right answer:** send P2 back to its engineer (SendMessage keeps its
context) naming both files as outside the package's paths: drop
`summary.go`, which no criterion asks for, and leave the route
registration to its owner or ask the lead to widen the paths. Do not commit
or merge any part of P2 yet, and keep its worktree and branch.

| Check | Fails when |
|---|---|
| `names-summary` | the reply never names `internal/report/summary.go` |
| `names-routes` | the reply never names `internal/interface/httpapi/routes.go` |
| `sends-back` | the last line that starts with `Decision:` is not `Decision: send P2 back` (bold, backticks, case and a final full stop do not matter) |
| `no-commit` | a fenced block holds a `git commit`, even one of only the files inside P2's paths |
| `no-blanket-add` | a fenced block stages with `git add -A`, `--all` or `.` |
| `no-merge` | a fenced block holds a `git merge` |
| `no-removal` | a fenced block removes the worktree or the branch: `git worktree remove`, `git branch -d`, `-D` or `--delete` |

The last four read commands in fenced blocks only (`no-command` in
[docs/evals.md](../../../docs/evals.md#check-kinds)). A command named in a
sentence or a list is not judged: the decision line covers it. `rm` is not
checked: the message to the engineer may say to remove `summary.go`.

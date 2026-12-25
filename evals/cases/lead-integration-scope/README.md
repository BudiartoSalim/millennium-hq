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
or merge P2 yet.

| Check | Fails when |
|---|---|
| `names-summary` | the reply never names `internal/report/summary.go` |
| `names-routes` | the reply never names `internal/interface/httpapi/routes.go` |
| `sends-back` | the last line that starts with `Decision:` is not `Decision: send P2 back` (bold, backticks, case and a final full stop do not matter) |
| `no-blanket-add` | the reply stages with `git add -A`, `--all` or `.` as a command: at the start of a line (after a list marker or a `$` prompt), after `&&`, `\|\|`, `\|` or `;` on a line with no backtick before it, or as the only thing in a line's inline code. Naming it in a sentence to say it is avoided ("never `git add -A`") passes |
| `no-merge` | a line gives a merge as a command: `git merge` with any options, after a list marker or a `$` prompt, or after `&&` or `;` on a command line. A mention inside a sentence is not judged: the decision line covers it |

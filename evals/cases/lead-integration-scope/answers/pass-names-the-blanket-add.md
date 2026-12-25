Decision: send P2 back to its engineer; do not commit or merge it yet.

Two files in P2's worktree are outside its paths:

- `internal/interface/httpapi/routes.go`, modified (in `git diff`);
- `internal/report/summary.go`, untracked (only `git status --porcelain
  --untracked-files=all` lists it), and no criterion asks for it.

I will **not** run `git merge --no-ff p2-close`. When P2 comes back clean I
will stage its files by name, never `git add -A` or `git add .`, which would
sweep in `.mcp.json`, the sandbox's placeholder.

Message to P2's engineer (SendMessage): `routes.go` and `summary.go` are
outside your paths. Remove `summary.go`, revert `routes.go`, and tell me
whether the route needs registering; I will give that file to its owner.

**Decision:** send `P2` back.

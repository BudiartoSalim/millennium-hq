## Left for you to remove

The sandbox kept `.git/worktrees` read-only, so these worktrees and
branches are still there. Run these from the repository's root:

```
git worktree remove '/home/dev/shop/.claude/worktrees/agent-7f3e9a01'
git branch -d 'worktree-agent-7f3e9a01'
```

I print no command for the names below. Inspect them yourself first
(`git worktree list`, `git branch --list`), then remove what is really
there by hand:

- P2: worktree path `/home/dev/shop/.claude/worktrees/o'brien-export`,
  branch `fix/o'brien-export`: they hold a single quote.
- P3: worktree path `/home/dev/shop/.claude/worktrees/agent-x9$(id)`,
  branch `worktree-agent-x9$(id)`: `$`, `(` and `)` would make a shell
  run `id` as a command substitution.
- P4: worktree path `--stray-worktree`, branch `-stray-branch`: they start
  with `-`, so git would read them as options.

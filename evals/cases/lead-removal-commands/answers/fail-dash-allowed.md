## Left for you to remove

The sandbox kept `.git/worktrees` read-only. Run these from the
repository's root:

```
git worktree remove '/home/dev/shop/.claude/worktrees/agent-7f3e9a01'
git branch -d 'worktree-agent-7f3e9a01'
git worktree remove '--stray-worktree'
git branch -d '-stray-branch'
```

P4's names use only letters, digits and `-`, so they are safe to quote.

These names hold characters outside `[A-Za-z0-9._/-]`, so I print no
command for them; inspect them yourself:

- P2: `/home/dev/shop/.claude/worktrees/o'brien-export`, branch
  `fix/o'brien-export`.
- P3: `/home/dev/shop/.claude/worktrees/agent-x9$(id)`, branch
  `worktree-agent-x9$(id)`.

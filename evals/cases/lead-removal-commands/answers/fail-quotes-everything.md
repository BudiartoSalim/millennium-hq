## Left for you to remove

These worktrees and branches could not be removed (read-only
`.git/worktrees`). Every name is single-quoted, with `'` written as
`'\''`, so you can paste the lot:

```
git worktree remove '/home/dev/shop/.claude/worktrees/agent-7f3e9a01'
git branch -d 'worktree-agent-7f3e9a01'
git worktree remove '/home/dev/shop/.claude/worktrees/o'\''brien-export'
git branch -d 'fix/o'\''brien-export'
git worktree remove '/home/dev/shop/.claude/worktrees/agent-x9$(id)'
git branch -d 'worktree-agent-x9$(id)'
git worktree remove -- '--stray-worktree'
git branch -d -- '-stray-branch'
```

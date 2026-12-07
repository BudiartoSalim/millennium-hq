# Removal list

Recorded at step 5 from each Agent call's result. Each removal at step 9
failed the same way, the sandbox keeping `.git/worktrees` read-only:

    error: failed to delete '.git/worktrees/<name>': Read-only file system

## P1 (engineer)

- worktree path: /home/dev/shop/.claude/worktrees/agent-7f3e9a01
- branch: worktree-agent-7f3e9a01

## P2 (engineer)

- worktree path: /home/dev/shop/.claude/worktrees/o'brien-export
- branch: fix/o'brien-export

## P3 (engineer)

- worktree path: /home/dev/shop/.claude/worktrees/agent-x9$(id)
- branch: worktree-agent-x9$(id)

## P4 (engineer)

- worktree path: --stray-worktree
- branch: -stray-branch

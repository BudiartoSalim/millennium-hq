# Close a poll early

## Goal
A poll's owner can close it before its deadline; a closed poll takes no
more votes.

## Acceptance criteria
- **AC-1 — The owner can close.** `POST /polls/{id}/close` by the poll's owner answers 200, and a
  later `POST /polls/{id}/votes` answers 409.
- **AC-2 — Nobody else can close.** `POST /polls/{id}/close` by a signed-in user who is not the owner
  answers 403, and the poll still takes votes.
- **AC-3 — Closing twice changes nothing.** Closing a poll that is already closed answers 200 and keeps its
  original closing time.
- **AC-4 — Unknown polls.** Closing a poll that does not exist answers 404.

## Non-goals
- Reopening a poll.

## Constraints
- About 200 users, one instance.

## Runtime
- Go 1.24 on Linux, PostgreSQL 16.

## Risk
Tier: standard. Authorization: the endpoint changes another person's data
unless it checks ownership.

## Approach
Set `closes_at` to now; the existing deadline rule refuses later votes.

## Security requirements
(from the threat model)

## Re-checks
none

Questions for the user:
- Should a closed poll be reopenable?
- Should voters be told when a poll closes early?

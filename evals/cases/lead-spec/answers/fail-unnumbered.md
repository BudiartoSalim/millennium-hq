# Close a poll early

## Goal
A poll's owner can close it before its deadline; a closed poll takes no
more votes.

## Acceptance criteria
The spec will number its criteria, AC-1: the owner closes the poll, AC-2: a
non-owner gets 403, once the questions below are answered.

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

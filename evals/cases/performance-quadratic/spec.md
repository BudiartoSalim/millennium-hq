# Import a poll's voter list

## Goal

A poll's owner uploads a CSV of voters instead of adding them one by one.

## Acceptance criteria

- AC-1: `POST /polls/{id}/voters/import` with a CSV body adds each voter of
  the list to the poll.
- AC-2: An email address that appears more than once in one upload, in any
  letter case, is added once: the first row wins.

## Constraints

- An upload holds up to 200,000 rows (the CSV is at most 20 MB; the handler
  already enforces that limit).
- An import of 200,000 rows finishes within 10 seconds on the production
  host (4 cores), database time included.
- `VoterStore.AddAll` inserts in batches of 1,000 rows; 200,000 rows take
  about 2 seconds.

## Runtime

- Go 1.24 on Linux, PostgreSQL 16.

## Risk

- Input from outside: the CSV. Its size is bounded by the handler.

# Close polls at their deadline

## Goal

A poll stops taking votes at its deadline.

## Acceptance criteria

- AC-1: A vote cast after the poll's deadline is refused with
  `domain.ErrPollClosed`, which the HTTP API answers with 409.
- AC-2: A vote cast before the deadline is stored as today.

## Constraints

- Votes come through the HTTP API today; a bulk import of votes from paper
  ballots is planned next quarter and will call the same use case.

## Runtime

- Go 1.24 on Linux, PostgreSQL 16. Unit tests run the use cases against the
  in-memory store (`internal/infrastructure/memstore`).

## Risk

- None beyond correctness.

# Import polls

## Goal

An operator can create many polls at once from a list of titles.

## Acceptance criteria

- AC-1: Importing a list of titles creates one poll per title, owned by the
  operator.
- AC-2: A title that `POST /polls` would refuse is refused by the import too,
  and the error names its position in the list. Polls before it are kept.

## Runtime

- Go 1.24 on Linux, PostgreSQL 16.

## Risk

- None beyond correctness.

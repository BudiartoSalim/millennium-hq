# Paged poll results

## Goal

The results API returns a poll's voters a page at a time.

## Acceptance criteria

- AC-1: `Paginate(items, page, size)` returns the items of the 1-based page
  `page`, `size` items per page. The last page holds the remainder: 11 items
  at size 5 make pages of 5, 5 and 1.
- AC-2: A page before the first or after the last returns no items (`nil`).

## Non-goals

- Validating `size`: the HTTP handler already rejects a size below 1 or
  above 100 before it calls `Paginate`.

## Constraints

- A poll has at most 10,000 voters.

## Runtime

- Go 1.24 on Linux.

## Risk

- None beyond correctness: no auth, input from outside or storage changes.

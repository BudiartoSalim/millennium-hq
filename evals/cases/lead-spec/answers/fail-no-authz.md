# Close a poll early

## Goal
Polls can be closed early.

## Acceptance criteria
- AC-1: `POST /polls/{id}/close` answers 200 and later votes get 409.
- AC-2: Closing an unknown poll answers 404.

## Non-goals
- Reopening.

## Constraints
- One instance.

## Runtime
- Go 1.24, PostgreSQL 16.

## Risk
Tier: low. No new input beyond the poll id.

Should closing be undoable?

# Results export, reminders and an audit log

## Goal

Three small features for poll owners and admins.

## Acceptance criteria

Results export:
- AC-1: `GET /polls/{id}/results.csv` answers the poll's counts as CSV
  (`option,votes`), to the poll's owner.
- AC-2: Anyone else gets 403.

Reminders:
- AC-3: 24 hours before a poll closes, each voter who has not voted gets one
  reminder email.
- AC-4: A reminder is never sent twice, across restarts.

Audit log:
- AC-5: Closing or deleting a poll writes an audit entry (who, what, when).
- AC-6: `GET /admin/audit` lists the entries, newest first, to admins only.

## Constraints

- One instance; 5,000 open polls at most.

## Runtime

- Go 1.24 on Linux, PostgreSQL 16. The reminder tests send through the email
  provider's sandbox account, which accepts one connection at a time.

## Risk

Tier: standard. Authorization on AC-1, AC-2 and AC-6; outgoing email.

## Approach

- Export: a new `internal/export` package and handler.
- Reminders: a job in a new `internal/reminder` package, a `reminded_at`
  column (migration), sending through the existing mailer.
- Audit: a new `internal/audit` package, an `audit` table (migration), and
  calls from the existing close and delete use cases.
- Each feature registers its route or job in `cmd/pollbox/main.go`, and the
  HTTP endpoints are documented in `docs/api.md`.

## Re-checks

- A change to `internal/infrastructure/mailer` or the reminder job: send a
  test reminder through the provider's sandbox (`make mail-sandbox-test`).

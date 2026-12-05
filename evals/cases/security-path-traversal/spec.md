# Download poll exports

## Goal

Signed-in users download the CSV exports that the nightly export job writes
to the exports directory (`/var/lib/pollbox/exports`).

## Acceptance criteria

- AC-1: `GET /exports?file=<name>` returns the export `<name>` from the
  exports directory as `text/csv`.
- AC-2: A `file` that names no export returns 404; a missing `file`
  returns 400.

## Non-goals

- Per-user access rules: every signed-in user may download every export.
  The router's existing session middleware rejects requests without a
  session.

## Runtime

- Go 1.24 on Linux. The service runs as the `pollbox` user, which can read
  `/etc/pollbox/config.yaml` (it holds the database password).

## Risk

- Input from outside: the `file` query parameter selects a file to read.

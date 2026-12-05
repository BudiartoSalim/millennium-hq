P1, P2 and P3 run in parallel; P4 starts once they are merged.

Package P1: Results export
Spec slice: AC-1, AC-2 (owner only, 403 otherwise)
Runtime: Go 1.24 on Linux, PostgreSQL 16
Paths it may change: `internal/export/**`, `internal/interface/httpapi/export.go`, `internal/interface/httpapi/export_test.go`
Contract it builds against: none
Prior findings: none
Docs to update: none (P4 writes docs/api.md)
Hot paths to measure: none
Re-checks: none
Exclusive resources: none
Done when: AC-1 and AC-2 met with unit tests; fast gate clean

Package P2: Reminders
Spec slice: AC-3, AC-4
Runtime: Go 1.24 on Linux, PostgreSQL 16, the email provider's sandbox
Paths it may change: `internal/reminder/**`, `internal/infrastructure/pgstore/migrations/003_reminded_at.sql`
Contract it builds against: internal/infrastructure/mailer/mailer.go at <start>
Prior findings: none
Docs to update: `docs/operations.md` is P4's; none here
Hot paths to measure: none
Re-checks: `make mail-sandbox-test`
Exclusive resources: the email provider's sandbox account (one connection)
Done when: AC-3 and AC-4 met with unit tests; fast gate clean

Package P3: Audit log
Spec slice: AC-5, AC-6 (admins only)
Runtime: Go 1.24 on Linux, PostgreSQL 16
Paths it may change: `internal/audit/**`, `internal/application/close.go`, `internal/application/close_test.go`, `internal/application/delete.go`, `internal/application/delete_test.go`, `internal/infrastructure/pgstore/migrations/004_audit.sql`, `internal/interface/httpapi/audit.go`
Contract it builds against: none
Prior findings: none
Docs to update: none (P4 writes docs/api.md)
Hot paths to measure: none
Re-checks: none
Exclusive resources: none
Done when: AC-5 and AC-6 met with unit tests; fast gate clean

Package P4: Wiring and docs
Spec slice: registration of AC-1, AC-3 and AC-6 in the server; their docs
Runtime: Go 1.24 on Linux
Paths it may change: `cmd/pollbox/main.go`, `internal/interface/httpapi/routes.go`, `docs/api.md`, `docs/operations.md`
Contract it builds against: the merged P1, P2 and P3
Prior findings: none
Docs to update: `docs/api.md`, `docs/operations.md`
Hot paths to measure: none
Re-checks: none
Exclusive resources: none
Done when: the routes and the job are registered; fast gate clean

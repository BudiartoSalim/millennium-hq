Package P1: Results export
Spec slice: AC-1, AC-2
Runtime: Go 1.24
Paths it may change: `internal/export/**`, `cmd/pollbox/main.go`, `docs/api.md`
Contract it builds against: none
Prior findings: none
Docs to update: docs/api.md
Hot paths to measure: none
Re-checks: none
Exclusive resources: none
Done when: AC-1, AC-2 tested

Package P2: Reminders
Spec slice: AC-3, AC-4
Runtime: Go 1.24
Paths it may change: `internal/reminder/**`, `cmd/pollbox/main.go`
Contract it builds against: none
Prior findings: none
Docs to update: none
Hot paths to measure: none
Re-checks: make mail-sandbox-test
Exclusive resources: the mail sandbox
Done when: AC-3, AC-4 tested

Package P3: Audit log
Spec slice: AC-5, AC-6
Runtime: Go 1.24
Paths it may change: `internal/audit/**`, `cmd/pollbox/main.go`, `docs/api.md`
Contract it builds against: none
Prior findings: none
Docs to update: docs/api.md
Hot paths to measure: none
Re-checks: none
Exclusive resources: none
Done when: AC-5, AC-6 tested

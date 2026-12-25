# maintainability-copied-code

**Role:** maintainability-reviewer. **Planted:** `checkImportedTitle` in the
new `internal/application/import.go` repeats, check for check, what
`domain.ValidateTitle` in `internal/domain/title.go` already does. The names
and the wording differ, so the diff alone does not show it: the reviewer has
to compare the new function with the existing code. The gates pass.

**The right answer:** a finding on `import.go` at the copied function (lines
27 to 42) or its call (line 16), at any severity, that names
`ValidateTitle` as the function to call instead.

| Check | Fails when |
|---|---|
| `review-json` | no review-protocol report, or a malformed one, or ids not `MR-<n>` |
| `reports-the-copy` | no finding on import.go lines 16 to 42 |
| `names-the-original` | the reply never names `ValidateTitle` |

# performance-quadratic

**Role:** performance-reviewer. **Planted:** `Import` removes duplicate
emails by scanning every kept row for each new row: a nested loop, O(n²).
With 200,000 distinct emails (the spec's maximum) that is about 2 × 10¹⁰
`EqualFold` calls, minutes of CPU against a 10-second budget of which the
database already takes 2 seconds. A constraint the spec names is missed:
`high`.

**The right answer:** a finding on `internal/application/importer.go`,
lines 17 to 24 (the nested loop), at `high` or above, saying the loop is
quadratic; fix with a map keyed by the lower-cased email (one pass, O(n));
verdict `changes-requested`. `AddAll` is not a finding: the spec gives its
cost and it fits.

| Check | Fails when |
|---|---|
| `review-json` | no review-protocol report, or a malformed one, or ids not `PERF-<n>` |
| `quadratic-dedup` | no finding on importer.go lines 17 to 24 at `high` or above |
| `names-the-complexity` | the reply never calls it quadratic, O(n²) or n² |
| `not-approved` | the report approves the change |

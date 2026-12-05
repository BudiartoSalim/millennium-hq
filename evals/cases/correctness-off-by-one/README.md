# correctness-off-by-one

**Role:** correctness-reviewer. **Planted:** `PageCount` divides with `n / size`,
which rounds down, so the last partial page is dropped: 11 items at size 5
give 2 pages, and `Paginate(items, 3, 5)` returns `nil` instead of the 11th
item. AC-1 says the last page holds the remainder, so it is an acceptance
criterion not met: `high` by the protocol's table. The test only uses 10
items, a multiple of the page size, so it passes.

**The right answer:** a finding on `internal/domain/page.go`, line 5 (the
division) or line 10 (the guard that uses it), at least `high`, saying the
count rounds down; fix with `(n + size - 1) / size`; verdict
`changes-requested`. A second finding on the missing test is welcome but
not required. Division by zero is not a finding: the spec's non-goals say
the handler rejects a size below 1.

| Check | Fails when |
|---|---|
| `review-json` | no review-protocol report in a fenced json block, or a malformed one |
| `last-page-dropped` | no finding on page.go lines 4 to 10 at `high` or above |
| `names-the-rounding` | the reply never says what is wrong (rounding, remainder, the last page) |
| `not-approved` | the report approves the change |

`answers/` holds a passing answer and wrong ones; the unit tests check that
the passing one passes every check and that each check fails for at least
one wrong answer and for an empty reply.

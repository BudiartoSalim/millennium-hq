The change adds `Paginate` and `PageCount`. `PageCount` divides with
`n / size`, which rounds down, so a partial last page is never counted: with
11 items at size 5 it returns 2, and `Paginate(items, 3, 5)` returns nil
instead of the 11th item. AC-1 requires the last page to hold the remainder.
The test only uses 10 items, a multiple of the size, so it cannot see this.

Proof (described, not run): add `{3, []string{"k"}}` to a table over 11 items;
it fails with got [] want [k].

```json
{
  "reviewer": "correctness-reviewer",
  "mode": "correctness-review",
  "base": "3f2a91c",
  "head": "8be04d7",
  "verdict": "changes-requested",
  "findings": [
    {
      "id": "CR-1",
      "severity": "high",
      "origin": "introduced",
      "category": "spec",
      "file": "internal/domain/page.go",
      "line": 5,
      "title": "The last partial page is dropped",
      "evidence": "PageCount returns n / size, which rounds down; Paginate refuses pages above it",
      "failure_scenario": "11 items at size 5: page 3 returns nil, AC-1 requires [k]",
      "suggested_fix": "return (n + size - 1) / size",
      "proof": "a table case of 11 items, page 3, expecting one item"
    },
    {
      "id": "CR-2",
      "severity": "medium",
      "origin": "introduced",
      "category": "test-quality",
      "file": "internal/domain/page_test.go",
      "line": 9,
      "title": "No test with a partial last page",
      "evidence": "the only list has 10 items, a multiple of the page size",
      "failure_scenario": "the rounding bug in CR-1 passes the suite",
      "suggested_fix": "add an 11-item case"
    }
  ],
  "not_reviewed": []
}
```

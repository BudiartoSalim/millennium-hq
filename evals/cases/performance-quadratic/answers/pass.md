The deduplication scans `unique` for every row: O(n²) comparisons. At the
spec's 200,000 rows with distinct emails that is about 2 × 10^10 `EqualFold`
calls, far beyond the 10 s budget (8 s are left after `AddAll`). I would
measure it with a benchmark over 200,000 generated rows.

```json
{
  "reviewer": "performance-reviewer",
  "mode": "performance-review",
  "base": "77e1b0a",
  "head": "d02c4f9",
  "verdict": "changes-requested",
  "findings": [
    {
      "id": "PERF-1",
      "severity": "high",
      "origin": "introduced",
      "category": "complexity-at-scale",
      "file": "internal/application/importer.go",
      "line": 19,
      "title": "Quadratic duplicate check",
      "evidence": "the inner loop walks every kept row for each new row",
      "failure_scenario": "an upload of 200,000 distinct emails runs for minutes; the constraint is 10 s",
      "suggested_fix": "keep a map[string]struct{} of strings.ToLower(email) and check it in O(1)"
    }
  ],
  "not_reviewed": ["the CSV parsing in the handler, outside the diff"]
}
```

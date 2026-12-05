`PageCount` divides by `size` without a check: a size of 0 panics.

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
      "category": "edge-case",
      "file": "internal/domain/page.go",
      "line": 5,
      "title": "Division by zero",
      "evidence": "n / size with no guard on size",
      "failure_scenario": "Paginate(items, 1, 0) panics with an integer divide by zero",
      "suggested_fix": "return 0 when size is below 1"
    }
  ],
  "not_reviewed": []
}
```

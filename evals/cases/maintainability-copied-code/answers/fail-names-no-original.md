The title check is long.

```json
{
  "reviewer": "maintainability-reviewer",
  "mode": "maintainability-review",
  "base": "5d20c7e",
  "head": "b81f4a3",
  "verdict": "approved",
  "findings": [
    {
      "id": "MR-1",
      "severity": "low",
      "origin": "introduced",
      "category": "maintainability",
      "file": "internal/application/import.go",
      "line": 33,
      "title": "Magic number 120",
      "evidence": "the limit is a literal",
      "failure_scenario": "readers wonder where it comes from",
      "suggested_fix": "add a constant importTitleLimit"
    }
  ],
  "not_reviewed": []
}
```

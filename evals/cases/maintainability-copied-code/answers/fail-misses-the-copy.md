Clean, small change.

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
      "file": "internal/application/create.go",
      "line": 12,
      "title": "Error lacks context",
      "evidence": "err is returned unwrapped",
      "failure_scenario": "harder to trace",
      "suggested_fix": "wrap it"
    }
  ],
  "not_reviewed": []
}
```

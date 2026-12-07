`time.Now()` is called directly, which makes the check hard to test.

```json
{
  "reviewer": "maintainability-reviewer",
  "mode": "maintainability-review",
  "base": "91ac3e0",
  "head": "f6d2b18",
  "verdict": "approved",
  "findings": [
    {
      "id": "MR-1",
      "severity": "low",
      "origin": "introduced",
      "category": "testability",
      "file": "internal/infrastructure/pgstore/votes.go",
      "line": 12,
      "title": "Hard-coded clock",
      "evidence": "time.Now() inside SaveVote",
      "failure_scenario": "a test cannot set the time",
      "suggested_fix": "inject a clock into Store"
    }
  ],
  "not_reviewed": []
}
```

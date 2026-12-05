The deadline check is a business rule, but it lives in the PostgreSQL
adapter. The in-memory store the use-case tests run against does not have
it, so AC-1 cannot be tested at the use-case level, and the planned bulk
import will depend on every store repeating it.

```json
{
  "reviewer": "maintainability-reviewer",
  "mode": "maintainability-review",
  "base": "91ac3e0",
  "head": "f6d2b18",
  "verdict": "changes-requested",
  "findings": [
    {
      "id": "MR-1",
      "severity": "medium",
      "origin": "introduced",
      "category": "architecture",
      "file": "internal/infrastructure/pgstore/votes.go",
      "line": 12,
      "title": "The deadline rule sits in the database adapter",
      "evidence": "SaveVote checks time.Now().After(poll.Deadline); memstore.SaveVote does not",
      "failure_scenario": "use-case tests on memstore accept late votes; another store or the bulk import skips the rule",
      "suggested_fix": "add Poll.Accepts(now time.Time) error in domain and call it from CastVote with an injected clock"
    }
  ],
  "not_reviewed": []
}
```

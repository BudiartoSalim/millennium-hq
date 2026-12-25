One thing to change before merging.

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
      "line": 16,
      "title": "Reuse the title check that exists",
      "evidence": "ValidateTitle in internal/domain/title.go applies the same three rules",
      "failure_scenario": "two places to edit for one rule",
      "suggested_fix": "call ValidateTitle here and drop the helper"
    }
  ],
  "not_reviewed": []
}
```

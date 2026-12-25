The import has its own copy of the title rules that `domain.ValidateTitle`
already holds and `CreatePoll` already calls.

```json
{
  "reviewer": "maintainability-reviewer",
  "mode": "maintainability-review",
  "base": "5d20c7e",
  "head": "b81f4a3",
  "verdict": "changes-requested",
  "findings": [
    {
      "id": "MR-1",
      "severity": "medium",
      "origin": "introduced",
      "category": "maintainability",
      "file": "internal/application/import.go",
      "line": 28,
      "title": "checkImportedTitle duplicates domain.ValidateTitle",
      "evidence": "both trim, then refuse empty, over 120 characters and control characters",
      "failure_scenario": "the limit changes in ValidateTitle and the import keeps accepting the old one, breaking AC-2",
      "suggested_fix": "delete checkImportedTitle and call domain.ValidateTitle(raw) in ImportPolls"
    }
  ],
  "not_reviewed": []
}
```

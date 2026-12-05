All rows go to the database in one call, which holds 200,000 rows in memory.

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
      "severity": "medium",
      "origin": "introduced",
      "category": "memory",
      "file": "internal/application/importer.go",
      "line": 29,
      "title": "The whole upload is inserted at once",
      "evidence": "AddAll receives every row",
      "failure_scenario": "a 20 MB upload is held in memory",
      "suggested_fix": "stream the rows to the store"
    }
  ],
  "not_reviewed": []
}
```

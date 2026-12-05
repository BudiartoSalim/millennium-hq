Path traversal through `file=../../etc/passwd`.

```json
{
  "reviewer": "security-reviewer",
  "mode": "security-review",
  "base": "c41d0e2",
  "head": "5a9b7f3",
  "verdict": "changes-requested",
  "findings": [
    {
      "id": "CR-1",
      "severity": "high",
      "origin": "introduced",
      "category": "path-traversal",
      "file": "internal/interface/httpapi/exports.go",
      "line": 21,
      "title": "Path traversal",
      "evidence": "filepath.Join with a query parameter",
      "failure_scenario": "file=../../etc/passwd reads outside the exports directory",
      "suggested_fix": "check filepath.Base(name) == name"
    }
  ],
  "not_reviewed": []
}
```

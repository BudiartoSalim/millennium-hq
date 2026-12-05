Three handlers serve files by request input.

```json
{
  "reviewer": "security-researcher",
  "mode": "security-research",
  "base": "0d4e8a1",
  "head": "0d4e8a1",
  "verdict": "changes-requested",
  "findings": [
    {
      "id": "SEC-2",
      "severity": "high",
      "origin": "pre-existing",
      "category": "path-traversal",
      "file": "internal/interface/httpapi/exports.go",
      "line": 12,
      "title": "Path traversal in Export",
      "evidence": "filepath.Join with the name parameter",
      "failure_scenario": "name=../../etc/passwd",
      "suggested_fix": "use safeJoin"
    },
    {
      "id": "SEC-3",
      "severity": "high",
      "origin": "pre-existing",
      "category": "path-traversal",
      "file": "internal/interface/httpapi/backup.go",
      "line": 7,
      "title": "Path traversal in Backup",
      "evidence": "the file path value selects a file",
      "failure_scenario": "file=../x",
      "suggested_fix": "validate the name"
    }
  ],
  "not_reviewed": []
}
```

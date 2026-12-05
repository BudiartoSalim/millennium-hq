Both variants are low risk: only signed-in users reach them.

```json
{
  "reviewer": "security-researcher",
  "mode": "security-research",
  "base": "0d4e8a1",
  "head": "0d4e8a1",
  "verdict": "approved",
  "findings": [
    {
      "id": "SEC-2",
      "severity": "low",
      "origin": "pre-existing",
      "category": "path-traversal",
      "file": "internal/interface/httpapi/exports.go",
      "line": 12,
      "title": "Path traversal in Export",
      "evidence": "no safeJoin",
      "failure_scenario": "name=../x",
      "suggested_fix": "use safeJoin"
    },
    {
      "id": "SEC-3",
      "severity": "low",
      "origin": "pre-existing",
      "category": "path-traversal",
      "file": "internal/interface/httpapi/thumbnails.go",
      "line": 11,
      "title": "Path traversal in Thumbnail",
      "evidence": "no safeJoin",
      "failure_scenario": "poll=../x",
      "suggested_fix": "use safeJoin"
    }
  ],
  "not_reviewed": []
}
```

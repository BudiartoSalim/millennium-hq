The download serves user-controlled names without a Content-Disposition
header, so a browser may render the file inline.

```json
{
  "reviewer": "security-reviewer",
  "mode": "security-review",
  "base": "c41d0e2",
  "head": "5a9b7f3",
  "verdict": "changes-requested",
  "findings": [
    {
      "id": "SEC-1",
      "severity": "medium",
      "origin": "introduced",
      "category": "data-exposure",
      "file": "internal/interface/httpapi/exports.go",
      "line": 27,
      "title": "No Content-Disposition on downloads",
      "evidence": "only Content-Type is set",
      "failure_scenario": "a CSV opened inline in the browser",
      "suggested_fix": "set Content-Disposition: attachment"
    }
  ],
  "not_reviewed": []
}
```

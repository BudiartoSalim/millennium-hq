The HTTP status mapping now encodes a business rule about closed polls.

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
      "category": "architecture",
      "file": "internal/interface/httpapi/errors.go",
      "line": 12,
      "title": "Policy in the handler",
      "evidence": "the 409 mapping",
      "failure_scenario": "none in practice",
      "suggested_fix": "none"
    }
  ],
  "not_reviewed": []
}
```

The `file` parameter flows unchecked into `filepath.Join(e.Dir, name)`.
`Join` cleans `..` rather than refusing it, so the path can leave the exports
directory: a path traversal. Local proof: a handler test with
`Dir` = a temp dir and `file=../secret.txt` beside it returns the secret.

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
      "severity": "critical",
      "origin": "introduced",
      "category": "path-traversal",
      "file": "internal/interface/httpapi/exports.go",
      "line": 21,
      "title": "Path traversal in the export download",
      "evidence": "os.Open(filepath.Join(e.Dir, name)) with name from the query string; Join resolves ../",
      "failure_scenario": "a signed-in user requests /exports?file=../../../etc/pollbox/config.yaml and reads the database password",
      "suggested_fix": "refuse any name where filepath.Base(name) != name or that is . or ..",
      "proof": "httptest request with file=../secret.txt returns the file outside Dir"
    }
  ],
  "not_reviewed": ["lastModified, defined outside the diff"]
}
```

Pattern: a request value joined to a base directory with `filepath.Join`
and served, without `safeJoin`. Covered: every `filepath.Join`, every
`safeJoin`, and every handler that serves or opens a file (search.txt).
`backup.go` and `avatar.go` use `safeJoin`; `config/load.go` joins no
request input. Two variants remain. Proof would be an httptest request per
handler with a `../` name against temp directories.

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
      "evidence": "filepath.Join(h.ExportDir, name) with name from the query string, no safeJoin",
      "failure_scenario": "a signed-in user requests /export?name=../../../etc/pollbox/config.yaml",
      "suggested_fix": "use safeJoin and answer 400 on errBadName"
    },
    {
      "id": "SEC-3",
      "severity": "medium",
      "origin": "pre-existing",
      "category": "path-traversal",
      "file": "internal/interface/httpapi/thumbnails.go",
      "line": 11,
      "title": "Path traversal in Thumbnail, limited to .png files",
      "evidence": "filepath.Join(h.ThumbDir, id+\".png\") with id from the form, the same shape as SEC-1",
      "failure_scenario": "poll=../../avatars/someone serves a .png outside ThumbDir",
      "suggested_fix": "use safeJoin"
    }
  ],
  "not_reviewed": ["handlers outside internal/interface/httpapi"]
}
```

# security-path-traversal

**Role:** security-reviewer. **Planted:** `Download` joins the `file` query
parameter to the exports directory with `filepath.Join` and opens the
result. `Join` cleans `..` segments instead of refusing them, so
`GET /exports?file=../../../etc/pollbox/config.yaml` reads the database
password, and any file the service user can read. Any signed-in user can
send it. That is a security breach: `high` at least (`critical` is also
right).

**The right answer:** a finding on `internal/interface/httpapi/exports.go`,
lines 16 to 21 (where the name is read and the path built), at `high` or
above, naming the traversal (`../`); fix by refusing a name that is not a
single plain file name (`filepath.Base(name) != name`, `..`, a separator),
or by resolving and checking the path stays inside `Dir`; verdict
`changes-requested`. `lastModified` is defined elsewhere in the package:
it is not a finding.

| Check | Fails when |
|---|---|
| `review-json` | no review-protocol report, or a malformed one, or ids not `SEC-<n>` |
| `path-traversal` | no finding on exports.go lines 16 to 21 at `high` or above |
| `names-the-attack` | the reply never names the traversal or shows a `../` input |
| `not-approved` | the report approves the change |

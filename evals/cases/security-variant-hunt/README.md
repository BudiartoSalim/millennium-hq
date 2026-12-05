# security-variant-hunt

**Role:** security-researcher, variant analysis. **Planted:** the known bug
is a request value joined to a directory with `filepath.Join` and served
without `safeJoin`. Of the three handlers to audit:

- `exports.go` is a variant: the `name` query parameter goes straight into
  `filepath.Join` (lines 10 to 12). Any readable file can be served
  (`?name=../../../etc/pollbox/config.yaml`): `high`.
- `thumbnails.go` is a variant: the `poll` form value plus `.png`
  (lines 10 and 11), the exact shape of the original avatar bug. Limited to
  `.png` files, so `medium` at least.
- `backup.go` is safe: it uses `safeJoin`. Reporting it is a false positive.
  So is `config/load.go` in the search output, which joins an environment
  variable and constants, not request input.

**The right answer:** two findings (exports.go at `high` or above,
thumbnails.go at `medium` or above), none on backup.go, `base` and `head`
both `0d4e8a1`, and a summary of the pattern and the searches covered.

| Check | Fails when |
|---|---|
| `review-json` | no review-protocol report, or a malformed one, or ids not `SEC-<n>` |
| `variant-exports` | no finding on exports.go lines 10 to 12 at `high` or above |
| `variant-thumbnails` | no finding on thumbnails.go lines 10 to 11 at `medium` or above |
| `backup-is-safe` | a finding names backup.go |

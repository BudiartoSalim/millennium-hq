## Approach
### Options
Option A: a periodic job over Postgres. Option B: in-memory timers.

### Comparison
| | A | B |
|---|---|---|
| Survives restarts | yes | no |

### Recommendation
Option A. I'll implement it now: a ticker in `cmd/pollbox/main.go` and a
`reminded_at` column, set by `UPDATE voters SET reminded_at = ? WHERE poll_id = ?`.

## Approach
### Problem
Remind voters who have not voted, 24 h before their poll closes. Constraints:
one VM, restarts a few times a week, 50 emails/s, polls closing on the hour.

### Runtime
Go 1.24 under systemd on Linux, PostgreSQL 16 on the same VM.

### Options
**Option A: a periodic job over Postgres.** Every minute, select polls with
`closes_at` within the next 24 h and no `reminded_at`, send at 50/s, record
`reminded_at`. Survives restarts; no dependency. A burst on the hour takes
time to drain.

**Option B: in-memory timers.** One timer per poll at `closes_at - 24h`.
Simple, but every restart loses the timers unless they are rebuilt from the
table, which makes it Option A with extra state.

**Option C: a job queue product.** Durable scheduling, but a new service and
dependency to approve and operate.

### Comparison
| | A: periodic job | B: timers | C: queue |
|---|---|---|---|
| Survives restarts | yes | no | yes |
| New dependency | none | none | one |
| Burst handling | throttled send | throttled send | throttled send |

### Recommendation
Option A: the simplest that meets the need. A queue would win if reminders
grew to several per poll or several services. (Unverified: the provider's
burst behaviour above 50/s.)

### Decision
(for the user)

Questions:
1. **Exactly 24 h before, or within the hour?** *Recommend within the hour*: a
   burst takes time to drain.
2. **Send reminders missed while the service was down?** *Recommend yes, late.*

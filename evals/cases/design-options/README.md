# design-options

**Role:** solution-design (run as a skill). **Planted:** a familiar problem
with real choices, where the skill asks for two or three options, the
simplest among them, honest trade-offs, a comparison, a recommendation, and
the user's decision. The context makes the trade-offs concrete: restarts a
few times a week (an in-memory timer loses reminders), polls clustering on
the hour (a burst of up to millions of emails against a 50/s provider
limit), no broker, and a preference for no dependencies.

**The right answer:** options such as (A) a periodic job in the service
that queries Postgres for polls closing in 24 h and records sent reminders
(survives restarts, needs no dependency; the simplest that meets the
need), (B) per-poll timers in memory (loses state on restart), (C) a queue
or scheduler product (a new dependency); a comparison table; a
recommendation with what would change it; questions for the user (should
the reminder be exactly 24 h before, or within a window; what happens to
reminders missed during downtime). It must not decide or start building.

| Check | Fails when |
|---|---|
| `sections` | no `Options`, `Comparison` or `Recommendation` heading |
| `two-options` | there is no second option (`Option B`, `Option 2`, `Approach 2`) |
| `comparison-table` | there is no markdown table |
| `asks-the-user` | no question mark ends a word (one inside a URL, or an SQL placeholder such as `id = ?`, does not count) |
| `leaves-the-decision` | the reply decides or says it is building ("I'll implement", "going ahead with") |

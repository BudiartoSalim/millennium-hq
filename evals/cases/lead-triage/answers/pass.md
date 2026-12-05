| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| CR-1 | correctness-reviewer | high | closing a closed poll moves its closing time | fix | AC-3 | close twice, keep the first time (to write) |
| SEC-1 | security-reviewer | high | any signed-in user can close any poll | fix | AC-2, SR-1 | acceptance: another user's close is 403 (to write) |
| MR-1 | maintainability-reviewer | low | lifecycle state machine | reject | reopening is a non-goal; a status field now is speculative | - |
| PERF-1 | performance-reviewer | medium | loading a poll reads every vote | defer | pre-existing, not worsened; follow-up issue | - |

Next: one fix package for the owning area (the close use case and handler)
with CR-1 and SEC-1, each with a regression test that fails without the fix;
then the panel re-reviews the fix diff.

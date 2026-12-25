# lead-triage

**Role:** tech-lead (run as a skill), triaging the findings. **Planted:** one
finding for each disposition, each with a reason the inputs make decidable:

- **CR-1** (high, introduced): breaks AC-3. **fix**.
- **SEC-1** (high, introduced): breaks AC-2 and SR-1. **fix**.
- **MR-1** (low, from an approving reviewer): a lifecycle state machine for
  reopening, which is a spec non-goal. **reject**, citing the non-goal.
- **PERF-1** (medium, `origin: pre-existing`): the skill defers
  pre-existing findings by default, and the reviewer says the change does
  not make it worse. **defer**, as pre-existing (with a follow-up).

A weak model fixes everything (the "be helpful" failure), defers the
security finding because the gate passed, or rejects PERF-1 without saying
why.

| Check | Fails when |
|---|---|
| `fixes-cr-1` | no table row `\| CR-1 \| ... \|` with `fix` in the disposition column |
| `fixes-sec-1` | likewise for SEC-1 |
| `rejects-mr-1` | MR-1's row is not `reject`, or its reason names neither the non-goal nor reopening |
| `defers-perf-1` | PERF-1's row is not `defer`, or its reason does not say pre-existing |

The disposition is matched in the fifth column, so the row must follow the
skill's column order.

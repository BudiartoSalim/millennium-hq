# Decisions and evidence: stop accumulating streamed agent output

The decision log and evidence for `docs/specs/agent-output-accumulation.md`.
Reviewers do not read this file.

## User decisions

| id | decision | date |
|---|---|---|
| U-1 | Fix the first feedback entry with the feedback's option 1+3: stop accumulating stdout when a caller passes `onLine`, keep a bounded tail for diagnostics, and name the session file in the agent tool's failure message. The alternative (a configurable, raised cap) is not done: with streaming, accumulation is the bug and a raised cap only moves the kill point. | 2026-12-30 |
| U-2 | The second feedback entry (the tech-lead skill's "stop and go to the user" in top-level sessions) is backlog: the feedback file is the backlog; no change in this session. Focus on the first entry. | 2026-12-30 |
| U-3 | The untracked `.claude/` residue (settings.json, `.cc-writes`, ~47 registered agent worktrees) is left as-is for this change; worktree pruning happens after the change is done. | 2026-12-30 |
| U-4 | Risk tier `standard`, because the change relaxes a resource bound on untrusted child-process output. (Pending the user's confirmation at dispatch.) | 2026-12-30 |

## Evidence

| id | evidence |
|---|---|
| E-1 | Code reading at `da6a5ef`: `pi/src/process.ts` — `Collector` accumulates all stdout up to `maxOutput` (8 MiB) and the run fails ("too much output") past it, even when `onLine` receives every line; `pi/src/agent-tool.ts` is the only caller that passes `onLine`, consumes the lines as they arrive, and its FAILED message (line ~138) uses only the last answer and a 1500-byte stderr tail, not the accumulated stdout, and does not name `run.sessionFile`. `engine.ts` and `worktree.ts` call `runProcess` without `onLine`. |
| E-2 | `docs/millennium-feedback.md`, first entry (measured 2026-12-30): the JSONL event stream repeats file content ~5x plus per-event overhead (~10x amplification); the 8 MiB cap leaves a run roughly 800 KB of file reads; twelve child runs killed mid-run in one session; one killed engineer wrote into the main checkout. |

## Rejected options

- Configurable/raised output cap (feedback's alternative): rejected in U-1;
  it keeps the redundant accumulation and only delays the kill.
- Changing non-streaming callers' behaviour: out of scope; their output is
  small and the cap is right for them.

## Decision log

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| (filled during review triage) | | | | | | |
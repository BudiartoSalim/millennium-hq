# Decisions and evidence: stop accumulating streamed agent output

The decision log and evidence for `docs/specs/agent-output-accumulation.md`.
Reviewers do not read this file.

## User decisions

| id | decision | date |
|---|---|---|
| U-1 | Fix the first feedback entry with the feedback's option 1+3: stop accumulating stdout when a caller passes `onLine`, keep a bounded tail for diagnostics, and name the session file in the agent tool's failure message. The alternative (a configurable, raised cap) is not done: with streaming, accumulation is the bug and a raised cap only moves the kill point. | 2026-12-30 |
| U-2 | The second feedback entry (the tech-lead skill's "stop and go to the user" in top-level sessions) is backlog: the feedback file is the backlog; no change in this session. Focus on the first entry. | 2026-12-30 |
| U-3 | The untracked `.claude/` residue (settings.json, `.cc-writes`, ~47 registered agent worktrees) is left as-is for this change; worktree pruning happens after the change is done. | 2026-12-30 |
| U-4 | Risk tier `standard`, because the change relaxes a resource bound on untrusted child-process output. Confirmed with the dispatch approval. | 2026-12-30 |
| U-5 | Threat model (E-3) answers: T3 accepted — with the stdout cap gone a flooding streaming child is bounded only by the agent timeout; the parent's memory stays bounded, and a rate bound is scope creep. SR-4 adopted — a single stdout line longer than `maxOutput` fails the streaming run closed, the failure carrying none of the line's content; the per-line cap reuses `maxOutput` so the worst case is no worse than today; AC-1 amended with the one exception. T6 accepted — the session file path enters the model's transcript on every agent failure; it is parent-built and low-sensitivity, and naming it is what the feedback asked for. | 2026-12-30 |

## Evidence

| id | evidence |
|---|---|
| E-1 | Code reading at `da6a5ef`: `pi/src/process.ts` — `Collector` accumulates all stdout up to `maxOutput` (8 MiB) and the run fails ("too much output") past it, even when `onLine` receives every line; `pi/src/agent-tool.ts` is the only caller that passes `onLine`, consumes the lines as they arrive, and its FAILED message (line ~138) uses only the last answer and a 1500-byte stderr tail, not the accumulated stdout, and does not name `run.sessionFile`. `engine.ts` and `worktree.ts` call `runProcess` without `onLine`. |
| E-2 | `docs/millennium-feedback.md`, first entry (measured 2026-12-30): the JSONL event stream repeats file content ~5x plus per-event overhead (~10x amplification); the 8 MiB cap leaves a run roughly 800 KB of file reads; twelve child runs killed mid-run in one session; one killed engineer wrote into the main checkout. |
| E-3 | Threat model by `millennium:threat-modeler` (id `threat-modeler-93a1eecf`, 2026-12-30), read against the code at `928e942`. Found the real gap T2: `Collector.pending` (the in-progress line buffer) is bounded today only by the accumulate-and-fail path, so removing that path in streaming mode leaves one newline-free giant line unbounded (OOM of the parent, killing all concurrent runs). Table below. |

## Threat table (E-3)

| id | threat | disposition | mitigation |
|---|---|---|---|
| T1 | DoS (memory): unlimited child stdout floods parent memory once the stdout cap is gone | mitigate | SR-1: retained stdout bounded by `tailKeep` in streaming mode; test with a child writing past `maxOutput` |
| T2 | DoS (memory + CPU): the in-progress line buffer `pending` grows without bound on one newline-free giant line; later `JSON.parse` of a huge line is a CPU amplifier | mitigate | SR-4: a single line past `maxOutput` fails the run closed, message carries no line content; SR-1 covers all Collector state |
| T3 | DoS (duration): a flooding child is bounded only by the 3 h agent timeout, x4 parallel tasks | accept (U-5) | timeout and cancel unchanged (SR-2); parent memory stays bounded |
| T4 | Fail-open: a misbehaving child runs to completion past where it was killed before | accept by design (U-1) | SR-2 tests in both modes: stderr cap, timeout, abort still fail closed |
| T5 | Fail-closed regression: a tail-trim refactor drops the "never swallow a failure" invariant | mitigate | SR-2: table-driven tests per mode, incl. a final unterminated line delivered after trimming |
| T6 | Info disclosure: the session path enters the tool result and the model's transcript | accept (U-5) | parent-built, low-sensitivity, disclosed only on failure; SR-3 keeps the message bounded |
| T7 | Prompt injection: child stdout/answer flows into the tech-lead model's context | pre-existing, out of scope | unchanged by this change; follow-up candidate |

Implementation trap noted for SR-1's tests: trimming retained text with `slice`
can split a UTF-16 surrogate pair; tests must not assert codepoint integrity
of the tail.

## Rejected options

- Configurable/raised output cap (feedback's alternative): rejected in U-1;
  it keeps the redundant accumulation and only delays the kill.
- Changing non-streaming callers' behaviour: out of scope; their output is
  small and the cap is right for them.

## Decision log

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| (filled during review triage) | | | | | | |
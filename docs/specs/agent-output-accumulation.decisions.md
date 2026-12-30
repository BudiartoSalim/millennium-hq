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
| U-6 | The qa-tester's acceptance package cannot pass `scope`: `scope/acceptance-test-changed` fires unconditionally on any branch touching `tests/acceptance`, before the allowlist, with no identity mechanism (E-4), so no qa package can ever be scope-checked although the skill requires it. Chosen option A: document scope as applying to engineer packages; the qa package is verified by ancestry, the full gate, a diff read and the acceptance run, then merged. Making scope qa-aware goes to the backlog as a feedback entry — the user: "the scope seems like it will expand a lot". | 2026-12-30 |
| U-7 | Fix-round dispatch calls (tech lead): the note-before-code step is skipped for the pi/src fix because its location is prescribed by three reviewers' converging suggested fixes (no design discretion), with a regression test that fails without the fix as the gate instead; the fresh re-review of PERF-1 (same defect as SEC-1/CR-1, same fix, identical suggested fix) is merged into the fresh security-reviewer's scope — the fix adds only an O(1) per-line length check, no performance surface. | 2026-12-30 |

## Evidence

| id | evidence |
|---|---|
| E-1 | Code reading at `da6a5ef`: `pi/src/process.ts` — `Collector` accumulates all stdout up to `maxOutput` (8 MiB) and the run fails ("too much output") past it, even when `onLine` receives every line; `pi/src/agent-tool.ts` is the only caller that passes `onLine`, consumes the lines as they arrive, and its FAILED message (line ~138) uses only the last answer and a 1500-byte stderr tail, not the accumulated stdout, and does not name `run.sessionFile`. `engine.ts` and `worktree.ts` call `runProcess` without `onLine`. |
| E-2 | `docs/millennium-feedback.md`, first entry (measured 2026-12-30): the JSONL event stream repeats file content ~5x plus per-event overhead (~10x amplification); the 8 MiB cap leaves a run roughly 800 KB of file reads; twelve child runs killed mid-run in one session; one killed engineer wrote into the main checkout. |
| E-3 | Threat model by `millennium:threat-modeler` (id `threat-modeler-93a1eecf`, 2026-12-30), read against the code at `928e942`. Found the real gap T2: `Collector.pending` (the in-progress line buffer) is bounded today only by the accumulate-and-fail path, so removing that path in streaming mode leaves one newline-free giant line unbounded (OOM of the parent, killing all concurrent runs). Table below. |
| E-4 | The scope rule at `77da57e`: `scopeFinding` in `code-qc/internal/application/usecase/scope.go` returns `acceptance-test-changed` for any path inside `paths.acceptanceTests` before the `--allow` patterns are consulted; the command has no identity flag; the rule text predates every prior qa merge (`5c77898`, `c8071af`, `987aed3`). The guard (`domain/guard.go`) enforces the same intent with identity at write time: the software-engineer agent is denied acceptance-test paths. |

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
| SCOPE-1 | tech lead, step-6 integration of the qa package | process | `scope/acceptance-test-changed` blocks every qa-tester package unconditionally, although the tech-lead skill requires scope on every package | defer (backlog) | U-6, E-4: the user wants scope-qa-awareness in the backlog ("the scope seems like it will expand a lot"); write-time identity is enforced by the guard, and this package passed ancestry, the full gate, a diff read and the acceptance run | n/a (process; feedback entry records it) |
| SEC-1 | security-reviewer (step 7) | high | SR-4 fails open: `split` checks only the residual `pending`, never delivered lines — a newline-terminated over-long line is delivered and the run continues, repeatable every 8 MiB; proven with a real-pipe probe | fix (P-fix-1) | breaks SR-4/AC-1, introduced by this change; three independent proofs (SEC-1, PERF-1, CR-1) | regression: terminated over-long line fails closed (unit + acceptance); exactly-maxOutput line still passes |
| PERF-1 | performance-reviewer (step 7) | high | same defect as SEC-1, proven with a verbatim Collector replica at 64 KiB chunks: an 8421376-char terminated line delivered, overflow unset | fix (with SEC-1, one defect) | same defect, same fix, identical suggested fix as SEC-1 | same as SEC-1; re-review merged into the fresh security-reviewer (U-7) |
| CR-1 | correctness-reviewer (step 7) | medium | same defect as SEC-1, proven with a scratch test: an 8388708-char terminated line reached onLine, failure undefined | fix (with SEC-1, one defect) | same defect | same as SEC-1 |
| MR-2 | maintainability-reviewer (step 7) | low | `flush()` delivers the final unterminated line without the over-long check (its split always ends in a newline, so the residual check can never fire) | fix (with SEC-1, one defect) | the EOF variant of SEC-1; the delivery-loop check covers flush via split | regression: EOF variant (partial multibyte byte completes an over-cap line) fails closed |
| SEC-2 | security-reviewer (step 7) | low | SR-1's wording ("bounded by tailKeep … including the line buffer") contradicts the line buffer's maxOutput bound in SR-4/Approach | fix (spec reword, done in this change) | the spec must be internally consistent; three reviewers flagged the same wording (SEC-2, QT-1) | n/a (docs) |
| QT-1 | qa-tester (step 7) | low | same wording contradiction as SEC-2 | fix (with SEC-2, one wording) | same | n/a (docs) |
| PERF-2 | performance-reviewer (step 7) | low | the line cap counts UTF-16 code units but the failure message says "bytes"; a multibyte line passes at up to 2x the stated bound | fix (message reword, P-fix-1) | introduced by this change; the bound unit matches the file's existing length-based checks, so the message is what is wrong | the message-asserting test updated |
| CR-2 | correctness-reviewer (step 7) | low | same units mismatch as PERF-2 | fix (with PERF-2, one wording) | same | same |
| MR-1 | maintainability-reviewer (step 7) | low | the accumulating-cap test also floods stderr, so it does not isolate the stdout cap (AC-2) | fix (P-fix-1) | test introduced by this change; drop the stderr write, the matrix test covers the stderr cap | the accumulating test still pins AC-2 with stdout only |
| MR-3 | maintainability-reviewer (step 7) | low | `output-host.mjs` copies `pi-host.mjs`'s session scaffolding; the two hosts will drift | defer (backlog) | test-harness duplication; an abstraction over the two hosts would have to know per-caller special cases (repo convention allows this); low severity, test-only | n/a |
| QT-2 | qa-tester (step 7) | low | no test pins the SR-4 boundary (exactly maxOutput must not fail); the committed SR-4 test asserts only /FAILED/, not the reason | fix (P-fix-2) | a >= regression would pass every test silently; the probes proved the boundary correct today | boundary tests folded into the acceptance suite |
| OBS-1 | security-reviewer, fix-round re-review | observation | the spec describes `maxOutput` as "8 MiB"/bytes while the cap counts UTF-16 code units (the pre-existing length-based counting); the fix's "characters" message made the implementation honest | fix (spec wording) | the spec must not misdescribe the cap's unit; one-line clarification in the Goal section (U-7's re-review found it) | n/a (docs) |
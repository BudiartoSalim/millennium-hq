# Stop accumulating streamed agent output

## Goal

Child agents started through the `millennium_agent` tool are killed mid-run by
the pi extension's "too much output" cap: the process runner keeps a full copy
of the child's stdout in memory (up to `maxOutput`, 8 MiB — counted in UTF-16
code units, as the pre-existing cap does) even when the caller
consumes every line through `onLine`, and SIGKILLs the child past the cap. The
child's JSONL event stream repeats file content many times over, so a run
reads only a few hundred kilobytes of files before it dies
([E-2](agent-output-accumulation.decisions.md)).

The fix, from the first feedback entry
(`docs/millennium-feedback.md`, "Child agents are killed mid-run for 'too much
output'"): when a caller passes `onLine`, the runner stops accumulating stdout
and keeps only a bounded tail for failure diagnostics; the stdout kill goes
away. The agent tool's failure message also names the session file, so a killed
run's transcript is one command away.

Only the pi extension changes (`pi/src/`); the engine, the hooks and the
plugin's skills are untouched.

## Acceptance criteria

- AC-1: A streaming run (one that passes `onLine`) whose child writes more than
  `maxOutput` bytes to stdout, in lines no longer than the per-line cap,
  completes when the child exits: the run is not killed for output size,
  `ProcessResult.failure` does not say "too much output", and `onLine`
  receives every complete non-empty stdout line, in order. A single line
  longer than the per-line cap is the one exception: the run fails closed
  (SR-4).
- AC-2: For a streaming run, `ProcessResult.stdout` holds at most the bounded
  tail (a named constant, 64 KiB) — the end of the stream — and no more. For a
  non-streaming run (no `onLine`), behaviour is exactly as today: full
  accumulation, and the run fails with "too much output" past `maxOutput`.
- AC-3: When an agent run fails (non-zero exit or a `failure`), the message
  the `millennium_agent` tool returns names the run's session file path.
- AC-4: The bounds that are not about accumulated stdout are unchanged: the
  stderr cap still fails a run with "too much output", the timeout still fails
  it with the timeout message, and an aborted signal still fails it with
  "cancelled" — in both streaming and non-streaming runs.

## Non-goals

- A configurable or higher output cap (the feedback's alternative option):
  rejected in favour of removing the redundant accumulation.
- The second feedback entry (the tech-lead skill's stop rule in top-level
  sessions): backlog, no change here (U-2).
- Behaviour changes for non-streaming callers (`engine.ts`, `worktree.ts`):
  they keep today's accumulate-and-cap behaviour.
- Anything the child agent sees, and the event parsing in `agent-tool.ts`.

## Constraints

- pi extension: TypeScript, Node standard library only.
- Repo conventions: functions at most 50 lines, nesting at most 3, cognitive
  complexity under 15; tests beside the code, table-driven, `node --test`.
- Fail closed: every failure still surfaces as `failure` plus a null exit
  code; no path silently drops output or a failure.

## Runtime

- Node >= 22.19.0, as `pi/package.json` declares, as the pi extension runs;
  tests with `node --test` (verify.sh runs the type check and the tests).
  Child processes are spawned without a shell, with explicit arguments.

## Risk

Tier: standard. The change relaxes a resource bound on untrusted input — the
child process's stdout, whose content an agent shaped by repository files
controls. The bounds that protect the parent are kept: the retained stdout is
bounded by the tail constant, the stderr cap, timeout and cancel are unchanged.
Applies: input limits. The user confirmed the tier with the dispatch
approval. Two threats are accepted, not mitigated: T3 — with the stdout cap
gone, a flooding streaming child is bounded only by the agent timeout (the
parent's memory stays bounded); T6 — the session file path enters the model's
transcript on every agent failure (parent-built, low-sensitivity).

## Size

About 150 lines including tests; over 500 would mean the change grew beyond
its scope.

## Approach

- `pi/src/process.ts`: the stdout `Collector` gains a mode. With `onLine`
  (streaming): lines are split and delivered as today, but the retained text
  is trimmed to the tail constant (a named export, `tailKeep`, 64 KiB) and
  `add` never reports the output as too large — except a single line longer
  than `maxOutput`, which fails the run closed with a failure carrying none
  of the line's content (SR-4), bounding the in-progress line buffer. Without
  `onLine` (accumulating): exactly today's behaviour. The stderr collector is
  unchanged.
- `pi/src/agent-tool.ts`: the FAILED message includes `run.sessionFile`.
- Tests: `pi/src/process.test.ts` covers AC-1, AC-2 and AC-4 (a child that
  writes past the cap in each mode; stderr past its cap; timeout; abort);
  `pi/src/agent-tool.test.ts` covers AC-3.

## Security requirements

- SR-1: Memory retained for a streaming run's stdout is bounded per field:
  the retained text by `tailKeep`, the in-progress line buffer by `maxOutput`
  (a line longer than that fails the run closed, SR-4); no Collector state
  grows without bound regardless of stream length, and the process is never
  killed for accumulated stdout size in streaming mode.
- SR-2: The stderr cap, the timeout and cancellation fail closed exactly as
  today, in both modes; no trim or tail code path skips setting `failure`.
- SR-3: A failure message carries only bounded data (the bounded stderr tail,
  the failure reason, the parent-built session path); no unbounded stream
  content reaches the message.
- SR-4: A single stdout line longer than `maxOutput` fails the streaming run
  with a `failure` (fail closed) instead of growing the line buffer without
  bound; the failure message contains none of the line's content.

## Re-checks

- Any change under `pi/`: `bash scripts/verify.sh` (the project's full check:
  gofmt, vet, engine tests, launcher tests, the extension's type check and
  tests, and the engine's self-audit).
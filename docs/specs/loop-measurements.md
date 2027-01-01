# Loop measurements: measuring the development loop

Status: implemented on branch feat/loop-measurements (2026-12-31); the full
history — decisions, evidence and every finding — is in
loop-measurements.decisions.md.

## Goal

Give millennium's feedback and its owners measured data about where the
development loop spends time and tokens, so optimization targets are chosen
from evidence. Today the feedback skill writes `Cost: ... a number only if
measured` and nothing measures. The working hypothesis to test: the quality
gates dominate the loop.

The measurement is **local only**: records are appended to files in the
engine's plugin data directory. No measurement leaves the machine; the engine
performs no network I/O for anything in this change (U-1).

## Acceptance criteria

- **AC-1**: After any `gate` run (direct, or through a Stop/SubagentStop hook),
  `millennium-code-qc stats` shows a `gate_run` record for it: timestamp,
  harness, project, session, tier, outcome, total `duration_ms`, and each
  gate's own `duration_ms`.
- **AC-2**: The engine's `hook` command, given a `PostToolUse` event (Claude
  Code's native shape: `tool_name`, `duration_ms`, `tool_use_id`), appends a
  `tool_call` record and exits 0 with no output — and exits 0 even when the
  store is unwritable, missing or corrupt (SR-2).
- **AC-3**: The pi extension sends the engine an event per successful
  `tool_execution_end` (tool name, `durationMs`; a failed completion is not
  recorded, matching Claude Code, whose `PostToolUseFailure` millennium does
  not wire) and per assistant `message_end` (model, token usage) — in the
  main session only. A process started as an agent (`MILLENNIUM_AGENT` set)
  sends no observe events: the parent's `millennium_agent` tool summarizes
  that process's tool time and token usage into its `agent_run` record,
  and recording both would count them twice. A failing engine call never
  interrupts or noises the session.
- **AC-4**: Subagent runs are recorded as `agent_run` with duration and token
  counts: from Claude Code's `Task`/`Agent` `PostToolUse` `tool_response`
  counters ([E-1](loop-measurements.decisions.md)) and from pi's nested
  usage on the agent tool's `tool_execution_end` [E-2].
- **AC-5**: `millennium-code-qc stats [--project PATH] [--days N]
  [--format text|json]` aggregates the store: counts and totals by kind
  (gate, tool, agent, llm), per-gate time table, token totals; text report on
  stderr, JSON on stdout, exit 0. JSON numbers match the recorded lines.
- **AC-6**: `docs/millennium-feedback.md`'s skill (`/feedback`) instructs the
  writer to cite `stats` output in `Cost` when data covers the friction, and
  the docs describe the command and the store.
- **AC-7**: No network I/O exists in the measurement code path: the measurements
  and stats packages import no network packages, and no code in the change
  opens a connection (SR-1).
- **AC-8**: No record contains conversation content: the record types have no
  field for prompts, tool arguments, tool results, command text or file
  contents — only timestamps, kind, harness, project path, session id,
  gate/tool/model names, durations, token counts and outcome (SR-5).

## Non-goals

- Claude Code main-session token accounting (transcript JSONL parsing). Pi
  covers tokens natively; Claude users keep `/cost` and `/status`. Revisit as
  a follow-up if Claude-side data proves needed (R-3).
- Sending, syncing or exporting data anywhere. Local files, read locally.
- A config knob to disable the measurements. The store holds no content (SR-5) and
  lives where agents cannot write on sandboxes; a knob is a possible follow-up.
- Changing any gate's verdict, budget or output. The measurements never gate work.
- Measuring the user's non-millennium tools.

## Constraints

- Zero third-party dependencies: Go standard library for the engine, Node
  standard library for the pi extension.
- The observe path (AC-2) answers in well under a second: it appends one line
  and returns. It must not add perceptible latency to any tool completion.
- Store growth: one small line per event. `stats` stays fast and bounded with
  months of data (SR-3).
- Compatibility: `hookInput` already ignores unknown fields; JSON output
  changes are additive only. Old engine releases receiving the new events
  answer 0 neutrally today (unknown-event default, [E-3]); new engine
  releases accept old events unchanged.
- The engine remains the single collector; `hooks.json` and the pi extension
  stay thin adapters that translate harness events into the engine's hook
  protocol (the protocol becomes a superset: Claude Code's events plus the
  millennium-defined `MessageEnd` event pi emits).

## Runtime

- Linux and macOS (where the engine builds and verify.sh runs); Windows via
  WSL. Shells: POSIX sh (launcher), bash (acceptance tests).
- Claude Code: `PostToolUse` `duration_ms` and the `Agent`/`Task`
  `tool_response` counters are documented but version-gated; the
  minimum version is **not verified** and the engine treats every one of
  these fields as optional. `transcript_path` exists on all events.
- pi: extension API as documented in pi 1.11.0's `docs/extensions.md`
  (`message_end`, `tool_execution_end`, `session_start`). Node standard
  library only; tests via `node --test` under `scripts/verify.sh`.
- Go toolchain per `.millennium/config.json`; acceptance tests via
  `tests/acceptance/run.sh` against a built engine.

## Risk

**Tier: standard.** The change adds a hook that fires on every tool
completion in every opted-in repository and touches the engine's gate path; a
regression would degrade every session, not one feature. Apply: hot paths
(all tool calls run the engine; every gate run measures itself). Not applied:
auth, input handling beyond the existing bounded hook read, secrets, crypto,
permissions, money, concurrency, data loss (the store holds advisory data the
user can delete at any time). The user confirms the tier.

## Size

Planned: roughly 650 production lines — engine ~450 (measurements store, domain
record types, gate self-timing, observe events, `stats`), pi ~120 (two
listeners and their translation), skill and docs ~80 — as one change with two
sequential packages (engine first, pi second, each merged and gated before
the next starts).

Actuals: P1 (engine) landed at **1,081 production lines** (plus 1,083 test
lines, [U-7](loop-measurements.decisions.md)): the estimate missed the
lenient observe parsing, the stats aggregation, the statestore trust-rule
extraction and the retention scheme. The user confirmed continuing with the
planned packages. Final actuals after the fix rounds and the review:
**2,800 production lines**, 2,550 test lines, 520 doc lines — the fix
rounds (streaming stats, the lenient-scan walker, the store bounds and
their proofs) added more than the plan did.

## Approach

### Problem

Measure, locally and per project/session: wall time per phase of the dev loop
(gates vs tools vs subagents) and token usage of LLM inference (pi native,
Claude Code subagents), enough to tell the `/feedback` writer measured costs
and to show the user where the loop is slow.

### Reference behaviour

- Claude Code hooks (official reference, fetched 2026-12-30, [E-1]): every
  event carries `transcript_path`; `PostToolUse` carries `duration_ms`;
  `Agent`/`Task` `tool_response` carries `totalTokens`, `totalDurationMs`,
  `totalToolUseCount`, `usage`, `modelsUsed`. Needed: the first two plus the
  Agent counters. Not needed: transcript parsing (non-goal).
- pi extension API ([E-2]): `message_end` on assistant messages carries
  `usage` (input/output/cache tokens, cost); `tool_execution_end` carries
  `durationMs` and `usage` summed over nested calls. Needed: both.
- This repo [E-3]: the engine already runs on every hook event through the
  launcher; unknown hook events already answer 0 neutrally; `statestore`
  already keeps counters in the plugin data directory with owner-checked
  directory opens, outside the agent sandbox; the pi extension already starts
  the launcher per event (`pi/src/engine.ts`).

### Options surveyed

A. Engine-side local measurements, phased (chosen). The engine self-times gate
runs, accepts observe events (`PostToolUse`, `MessageEnd`) through its
existing `hook` command, stores records in the plugin data directory, and
reports via `stats`. Harnesses stay thin adapters.
B. Harness-side collector scripts per harness. Rejected (R-1).
C. No collection; cite `/cost`, `/status`, pi session stats in feedback
entries. Rejected (R-2): per-incident only, cannot answer the bottleneck
question.

### Chosen approach

1. **Engine: store and records.** A `measurements` infrastructure package
   appends one JSON line per record to per-day files in the engine's private
   locations (the same trusted-directory rules as `statestore`). Domain
   defines the record kinds: `gate_run`, `tool_call`, `agent_run`,
   `llm_usage` — typed, content-free (SR-5), with harness and optional
   session. Writes are best-effort: any failure drops the record silently
   (SR-2); nothing in the engine's exit status or reports depends on them.
2. **Engine: gate self-timing.** The gate use case times each gate and the
   whole run; the `gate` and `hook` commands append a `gate_run` record after
   producing their report. Harness/session come from the hook input (pi's
   translation carries a `harness` field; absent means Claude Code; direct
   runs mean `cli`).
3. **Engine: observe events.** `handleEvent` gains explicit `PostToolUse`
   and `MessageEnd` cases: parse the bounded input, append one record,
   answer 0 with no output. They run no gates and load no config. The input
   gains the optional fields `duration_ms`, `tool_use_id`, `tool_response`
   (the named counters only, from `Task`/`Agent` results) and the `MessageEnd`
   payload (`model`, `usage`).
4. **Engine: `stats` command.** Bounded reads (SR-3) over the store, filtered
   by project and days, aggregating counts, totals and per-gate times; text
   on stderr, JSON on stdout, exit 0.
5. **Claude Code wiring.** `hooks.json` gains a `PostToolUse` entry (all
   tools, short timeout) running the engine's `hook` command as today.
6. **pi wiring.** The extension listens to `tool_execution_end` and
   `message_end`, translates each into the engine's hook protocol
   (`PostToolUse`; `MessageEnd` with the assistant message's usage), and
   sends it through the existing `Engine.hook` path with a short timeout.
   A process started as an agent (`MILLENNIUM_AGENT` set) sends no observe
   events — the parent's agent tool summarizes the agent's tool time and
   token usage into the `agent_run` record, and both would double-count.
   Failures are dropped silently; the session is never interrupted. The agent
   tool's `tool_execution_end` carries the subagent's nested usage, becoming
   an `agent_run` record.
7. **Feedback skill and docs.** The feedback skill's Cost step cites `stats`;
   `docs/cli.md` documents `stats`; `docs/design.md` gains a short Measurements
   section (local-only, fail-open as an explicit exception to fail-closed,
   protocol superset); `docs/pi.md` lists the new events.

### Recommendation and decision

Option A, phased within one change (engine package first, pi package second),
per U-1 and U-2. Decision: confirmed by the user — the option, the tier, the
size handling and U-3..U-6 on 2026-12-30; see the decision log.

## Security requirements

- **SR-1**: No network I/O in the measurement path. The measurements and stats
  packages and everything they call perform no network operation; verified by
  review and the zero-third-party-dependency rule. Test: none possible
  offline beyond review; the package import list is asserted in a test where
  the analyzer allows it, otherwise a reviewer checks it.
- **SR-2**: Fail-open. A store write failure (unwritable directory, full
  disk, corrupt or missing files) never changes a gate verdict, never exits
  2, and never prints on a Stop hook's stderr. Test that fails when the
  protection is removed: a fake store that fails every write must still yield
  exit 0 and an unchanged report.
- **SR-3**: Bounded reads. `stats` bounds bytes read per file and skips
  malformed lines; a corrupt store degrades the report, never crashes it.
- **SR-4**: The store follows `statestore`'s trust rules: the directory is
  opened and owner-checked before use, so it cannot be swapped between check
  and use.
- **SR-5**: Content-free records. The record types carry no field that could
  hold prompts, tool arguments, tool results, command text or file contents;
  handlers copy only the named counters. A test asserts the serialized
  records of a full event contain none of the event's content fields.

## Re-checks

- Kind of change: engine (Go) and pi (TypeScript) code, hook wiring, docs.
  Commands: `bash scripts/verify.sh` (gofmt, vet, tests, pi type check and
  tests, self-audit) and `bash tests/acceptance/run.sh` (black-box engine
  checks; the change adds acceptance cases for AC-1, AC-2, AC-5 and the
  content-free, fail-open, bounded-read and no-network guards — the map in
  tests/acceptance/README.md is authoritative).
- These are the project's standing checks for this kind of change; the user
  may name more.
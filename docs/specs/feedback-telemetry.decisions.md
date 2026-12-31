# Decisions and evidence: feedback telemetry

The decision log and evidence for `docs/specs/feedback-telemetry.md`.
Reviewers do not read this file.

## User decisions

| id | decision | date |
|---|---|---|
| U-1 | Option A: engine-side collection, local only. Condition, word for word: "not an actual telemetry right? not sending any data over internet?" — answered: no data leaves the machine; the store is a local file in the plugin data directory; the engine performs no network I/O for anything this change adds (SR-1). The user approved the option with that condition. | 2026-12-30 |
| U-2 | Harness scope: pi first ("right now I want to enhance the support for pi, so make sure pi is supported"); Claude Code keeps its support; skills and hooks harness-agnostic where possible. The user observed the LLM server not always busy during work, consistent with pi running the gates through the engine (confirmed in code: `agent_before_settle` → Stop hook → fast tier). | 2026-12-30 |
| U-3 | Store location: the engine's plugin data directory, via the same trusted-directory rules as `statestore` (outside the agent sandbox on sandboxes; accumulates across projects; keyed by project path). Proposed by the tech lead; awaiting the user's confirmation with the spec. | 2026-12-30 (proposed) |
| U-4 | Claude Code main-session token counting (transcript JSONL parsing) is deferred: pi covers tokens natively, Claude users keep `/cost` and `/status`; transcript parsing is R-3. Awaiting the user's confirmation with the spec. | 2026-12-30 (proposed) |
| U-5 | Fail-open: a telemetry failure never blocks, never exits 2, never noises a Stop hook (SR-2) — an explicit, documented exception to fail-closed, because telemetry is advisory data, not a check. Awaiting the user's confirmation with the spec. | 2026-12-30 (proposed) |
| U-6 | Record content: timestamps, kind, harness, project path, session id, gate/tool/model names, durations, token counts, outcome — and nothing else; no prompts, arguments, results or command text (SR-5, AC-8). Awaiting the user's confirmation with the spec. | 2026-12-30 (proposed) |
| U-7 | Size overshoot: P1 landed at 1,081 production lines against the spec's ~650 for the whole change (engine estimate ~450). Options given (continue as planned / stop after P1 / split the change); the user chose "continue as planned": P2 (pi) and the QA acceptance package proceed, the spec's Size section amended with the actuals. | 2026-12-30 |

## Evidence

| id | evidence |
|---|---|
| E-1 | Claude Code hooks reference, https://code.claude.com/docs/en/hooks (fetched 2026-12-30): every event carries `transcript_path` (written asynchronously, may lag the live conversation); `PostToolUse` carries optional `duration_ms` (tool execution time, excluding permission prompts and PreToolUse hooks); when a foreground `Agent` call completes, its `PostToolUse` `tool_response` carries `totalTokens` (final request only), `totalDurationMs`, `totalToolUseCount`, per-type `usage`, `modelsUsed`; `SessionStart` on resume carries `context_tokens`, `seconds_since_last_response`, `estimated_cache_write_usd`. The minimum Claude Code version for `duration_ms` is not stated and was not verified; the engine treats the fields as optional. |
| E-2 | pi 1.11.0 `docs/extensions.md`: `message_end` fires for every message; assistant messages carry `usage` (input/output/cache tokens, cost); `tool_execution_end` carries `durationMs` ("absent when the tool did not run") and `usage` — nested tool calls' usage "at every depth, is added to the calling tool's result `usage`", so the agent tool's result carries its subagents' totals; `pi.on(event, handler)` is structural, so the extension can subscribe to events beyond the four it declares today. |
| E-3 | This repository at `9e0da99`: `plugin/hooks/hooks.json` wires PreToolUse, Stop, SubagentStop, SubagentStart, SessionStart — no PostToolUse. `code-qc/internal/interface/cli/hook.go`: `hookInput` ignores unknown fields; `handleEvent`'s default case returns nil, so unknown events already answer 0 with no output. `pi/src/engine.ts` starts the launcher per event with a per-event timeout map; `pi/src/hook-event.ts` translates pi events into Claude-shaped hook events (PreToolUse, Stop, SessionStart). `code-qc/internal/infrastructure/statestore/store.go`: counters live in the plugin data directory, reached through owner-checked directory opens, "outside the sandbox … sandboxed agents cannot write". No per-gate timing exists today (only budgets and the watchdog). |
| E-4 | `plugin/skills/feedback/SKILL.md`: the Cost field reads "a number only if measured" and no step measures anything; `docs/millennium-feedback.md` holds four entries, none with a measured cost. |

## Rejected options

- **R-1 — Harness-side collector scripts** (a PostToolUse script per harness
  writing metrics files, engine untouched): duplicates the collector in two
  harnesses and fights the project's rule that every hook runs the engine
  through the launcher; the protocol translation would live in scripts
  instead of the engine.
- **R-2 — Measure nothing; cite harness reports** (`/cost`, `/status`, pi
  session stats) in feedback entries: per-incident only, manual, no
  aggregates across sessions — cannot answer "are the gates the bottleneck".
- **R-3 — Claude Code transcript JSONL parsing in this change**: the format
  is undocumented and can change between Claude Code versions, the file lags
  the live conversation, and bounded strict reads of it are real work; pi
  needs no parsing (E-2), and Claude's subagent tokens already arrive via
  `tool_response` (E-1). Deferred as a follow-up, to revisit if Claude-side
  main-session data proves needed (U-4).

## Decision log

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| DEV-1 | tech lead, review of the P2 report | low | The P2 engineer skips `isError` tool completions; the spec's AC-3 said "every `tool_execution_end`". | accept; spec wording amended | Claude Code reports failures as `PostToolUseFailure`, which millennium does not wire (P1, docs/cli.md); pi matching that keeps the records consistent across harnesses. Recording failures would need an engine error field and the `PostToolUseFailure` wiring — a follow-up candidate, not this change. | pi test "a failed or unrun tool is not recorded" |
| SMOKE-1 | tech lead, step-6 smoke check | high | `stats --days N` covers N-1 days; `--days 1` covers none: `Records`' cutoff is `now.AddDate(0,0,-(days-1))`, a timestamp with a time-of-day, and a day file's date is midnight, so the newest in-window day is always `Before(cutoff)`. Proof: with records in today's file, `--days 1` reports 0, `--days 2` reports 673 (2026-12-31 16:58 UTC). | fix (P-fix-1) | breaks AC-5 (the `--days` bound); introduced by P1; the unit tests use a fake store, and the acceptance `--days` cases only bound a 45-day-old file, so neither caught it | regression: unit test in the telemetry store — today's file visible with `--days 1`, the day exactly N-1 back visible, N back not (fails without the fix) |
| TEST-1 | tech lead, step-6 smoke check | medium | Engine tests write telemetry into the real plugin data directory: 671 `gate_run` records with `/tmp` Go-test project paths and session `"s"` sat in `~/.cache/millennium/telemetry/` after verify/acceptance runs — tests run the hook/gate paths without isolating the store. | fix (P-fix-1) | test hygiene defect introduced by P1 (the store is new); pollutes the user's real data | regression: the isolating test setup; the junk records were removed from the user's store after the fix merged |
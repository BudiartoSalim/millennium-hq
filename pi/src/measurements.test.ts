import assert from "node:assert/strict";
import { test } from "node:test";
import { exited, fakeContext, fakeRun, type FakeContext } from "./__tests__/fakes.ts";
import { Engine } from "./engine.ts";
import type { ProcessResult } from "./process.ts";
import { observeMessageEnd, observeToolEnd } from "./measurements.ts";
import type { MessageEndEvent, ToolExecutionEndEvent } from "./pi-api.ts";

const launch = { shell: "/bin/sh", launcher: "/p/millennium-code-qc", env: {} };
// The events the tests send: a completed read whose result holds content no
// record may carry, and an assistant message with usage.
const completed: ToolExecutionEndEvent = { toolCallId: "c1", toolName: "read", result: { content: [{ type: "text", text: "SECRET-CONTENT" }] }, isError: false, durationMs: 42 };
const assistant: MessageEndEvent = { message: { role: "assistant", usage: { input: 100, output: 5, cacheRead: 7, cacheWrite: 9 } } };

function observeHarness(result: ProcessResult = exited("")) {
  const fake = fakeRun(() => result);
  const engine = new Engine(fake.run, launch);
  const ctx: FakeContext = fakeContext();
  return { onToolEnd: observeToolEnd(engine), onMessageEnd: observeMessageEnd(engine), calls: fake.calls, ctx };
}

// sent is the stdin of the first engine call: the event pi sent.
function sent(calls: Array<{ options: { input?: string } }>): Record<string, unknown> {
  return JSON.parse(calls[0]?.options.input ?? "");
}

test("a completed tool call becomes a PostToolUse event, and carries only the named fields", async () => {
  const { onToolEnd, calls, ctx } = observeHarness();
  await onToolEnd(completed, ctx);
  assert.equal(calls.length, 1);
  assert.deepEqual(calls[0]?.args, [launch.launcher, "hook"]);
  assert.equal(calls[0]?.options.timeoutMs, 10_000); // above the engine's 6 s PostToolUse budget
  // SR-5: exactly the named fields — none of the tool's args, none of its result.
  assert.deepEqual(sent(calls), {
    session_id: "session-1",
    cwd: "/repo",
    hook_event_name: "PostToolUse",
    harness: "pi",
    tool_name: "read",
    tool_use_id: "c1",
    duration_ms: 42,
  });
  assert.ok(!JSON.stringify(sent(calls)).includes("SECRET-CONTENT"));
});

test("a tool result's nested usage becomes the subagent counters of the event", async () => {
  const { onToolEnd, calls, ctx } = observeHarness();
  const result = { content: [], details: undefined, usage: { input: 10, output: 20, cacheRead: 3, cacheWrite: 4 } };
  await onToolEnd({ ...completed, toolName: "millennium_agent", result, durationMs: 5000 }, ctx);
  assert.deepEqual(sent(calls), {
    session_id: "session-1",
    cwd: "/repo",
    hook_event_name: "PostToolUse",
    harness: "pi",
    tool_name: "millennium_agent",
    tool_use_id: "c1",
    duration_ms: 5000,
    // No totalTokens: the engine sums this breakdown into a total.
    tool_response: { totalDurationMs: 5000, usage: { input_tokens: 10, output_tokens: 20, cache_read_input_tokens: 3, cache_creation_input_tokens: 4 } },
  });
});

test("a malformed or missing usage counter is sent as none, never as a value the engine would drop", async () => {
  const { onToolEnd, calls, ctx } = observeHarness();
  await onToolEnd({ ...completed, toolName: "millennium_agent", result: { usage: { input: "x", output: -5 } }, durationMs: 10 }, ctx);
  assert.deepEqual(sent(calls)["tool_response"], {
    totalDurationMs: 10,
    usage: { input_tokens: 0, output_tokens: 0, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
  });
  const notAUsage = observeHarness();
  await notAUsage.onToolEnd({ ...completed, toolName: "millennium_agent", result: { usage: 5 }, durationMs: 10 }, notAUsage.ctx);
  assert.equal("tool_response" in sent(notAUsage.calls), false);
});

test("a failed or unrun tool is not recorded", async () => {
  const { onToolEnd, calls, ctx } = observeHarness();
  await onToolEnd({ ...completed, isError: true }, ctx);
  assert.equal(calls.length, 0);
});

test("a completion without a duration sends no duration", async () => {
  const { onToolEnd, calls, ctx } = observeHarness();
  await onToolEnd({ ...completed, durationMs: undefined }, ctx);
  const event = sent(calls);
  assert.equal("duration_ms" in event, false);
  assert.equal("tool_response" in event, false);
});

test("an assistant message becomes a MessageEnd event with the model and its usage", async () => {
  const { onMessageEnd, calls, ctx } = observeHarness();
  await onMessageEnd(assistant, ctx);
  assert.equal(calls[0]?.options.timeoutMs, 25_000); // above the engine's smallest budget for MessageEnd
  assert.deepEqual(sent(calls), {
    session_id: "session-1",
    cwd: "/repo",
    hook_event_name: "MessageEnd",
    harness: "pi",
    model: "anthropic/claude-opus-5-5",
    usage: { input_tokens: 100, output_tokens: 5, cache_read_tokens: 7, cache_write_tokens: 9 },
  });
});

test("only assistant messages are recorded", async () => {
  for (const role of ["user", "toolResult", "custom"]) {
    const { onMessageEnd, calls, ctx } = observeHarness();
    await onMessageEnd({ message: { role, usage: { input: 1, output: 1, cacheRead: 0, cacheWrite: 0 } } }, ctx);
    assert.equal(calls.length, 0, role);
  }
});

test("an assistant message with neither model nor usage is not sent", async () => {
  const { onMessageEnd, calls, ctx } = observeHarness();
  await onMessageEnd({ message: { role: "assistant" } }, { ...ctx, model: undefined });
  assert.equal(calls.length, 0);
});

test("SR-2: a failing engine call is dropped silently — no throw, no notification", async () => {
  for (const result of [exited("", 2, "millennium-code-qc: boom"), exited("not json")]) {
    const { onToolEnd, onMessageEnd, ctx } = observeHarness(result);
    await onToolEnd(completed, ctx);
    await onMessageEnd(assistant, ctx);
    assert.deepEqual(ctx.notes, []);
  }
  const throwing = new Engine(fakeRun(() => { throw new Error("no shell"); }).run, launch);
  const ctx: FakeContext = fakeContext();
  await observeToolEnd(throwing)(completed, ctx);
  await observeMessageEnd(throwing)(assistant, ctx);
  assert.deepEqual(ctx.notes, []);
});

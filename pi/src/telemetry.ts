// The observe handlers: pi's tool completions and assistant messages become
// the engine's observe events (PostToolUse, MessageEnd) and are sent
// best-effort through Engine.hook. A failing engine call is dropped
// silently, so telemetry never interrupts or noises the session (SR-2), and
// the events carry only the named counters — no tool arguments, no message
// content (SR-5).
import { isRecord, usageOf, type Engine } from "./engine.ts";
import type { HookEvent } from "./hook-event.ts";
import type { Context, MessageEndEvent, ToolExecutionEndEvent, Usage } from "./pi-api.ts";

// The harness every event pi sends names: the engine labels an event that
// names none as claude-code, which would mislabel pi's data.
const harness = "pi";

/** observeToolEnd returns the tool_execution_end handler: a successful completion becomes a PostToolUse event, the engine's record of one tool call. */
export function observeToolEnd(engine: Engine) {
  return async (event: ToolExecutionEndEvent, ctx: Context): Promise<void> => {
    if (event.isError) return; // the engine records successful completions only, as it does for Claude Code
    const response = toolResponse(event);
    await send(engine, {
      ...observeBase("PostToolUse", ctx),
      tool_name: event.toolName,
      tool_use_id: event.toolCallId,
      ...(event.durationMs === undefined ? {} : { duration_ms: event.durationMs }),
      ...(response === undefined ? {} : { tool_response: response }),
    });
  };
}

/** observeMessageEnd returns the message_end handler: an assistant message becomes a MessageEnd event with the session's model and the message's token usage. */
export function observeMessageEnd(engine: Engine) {
  return async (event: MessageEndEvent, ctx: Context): Promise<void> => {
    if (event.message.role !== "assistant") return; // only assistant messages spent tokens
    if (ctx.model === undefined && event.message.usage === undefined) return; // nothing to record
    await send(engine, {
      ...observeBase("MessageEnd", ctx),
      ...(ctx.model === undefined ? {} : { model: `${ctx.model.provider}/${ctx.model.id}` }),
      ...(event.message.usage === undefined ? {} : { usage: messageUsage(event.message.usage) }),
    });
  };
}

// observeBase is the part every observe event shares: whose session, in
// which folder, of which harness.
function observeBase(name: "PostToolUse" | "MessageEnd", ctx: Context): Pick<HookEvent, "session_id" | "cwd" | "hook_event_name" | "harness"> {
  return { session_id: ctx.sessionManager.getSessionId(), cwd: ctx.cwd, hook_event_name: name, harness };
}

// toolResponse is the tool_response of a tool whose result carries usage —
// pi sums the nested model calls into it, so the millennium agent tool's
// subagent usage arrives here: the engine reads these counters as subagent
// telemetry and records an agent_run. It sums the breakdown into a total
// when no total is given, so the breakdown and the duration are all it needs.
function toolResponse(event: ToolExecutionEndEvent): Record<string, unknown> | undefined {
  const usage = usageOf(isRecord(event.result) ? event.result["usage"] : undefined);
  if (usage === undefined || event.durationMs === undefined) return undefined;
  return {
    totalDurationMs: event.durationMs,
    usage: {
      input_tokens: usage.input,
      output_tokens: usage.output,
      cache_read_input_tokens: usage.cacheRead,
      cache_creation_input_tokens: usage.cacheWrite,
    },
  };
}

// messageUsage maps pi's usage to the MessageEnd names the engine reads.
function messageUsage(usage: Usage): Record<string, number> {
  return { input_tokens: usage.input, output_tokens: usage.output, cache_read_tokens: usage.cacheRead, cache_write_tokens: usage.cacheWrite };
}

// send drops the event on any engine failure (SR-2): telemetry is
// best-effort, so a failing engine call never interrupts or noises the
// session, and nothing is retried.
async function send(engine: Engine, event: HookEvent): Promise<void> {
  try {
    await engine.hook(event);
  } catch {
    // dropped silently, as SR-2 asks
  }
}
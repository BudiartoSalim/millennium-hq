// The part of pi's extension API this extension uses, written out here so the
// extension needs no package of pi's: pi passes these objects at runtime, and
// TypeScript checks them structurally. Field names follow pi's
// @earendil-works/pi-coding-agent types (dist/core/extensions/types.d.ts).

/** A built-in or extension tool call before it runs; `input` is mutable. */
export interface ToolCallEvent {
  toolName: string;
  toolCallId: string;
  input: Record<string, unknown>;
}

/** What a tool_call handler returns to block the call. */
export interface ToolCallResult {
  block?: boolean;
  reason?: string;
}

/** A tool call's token usage, as pi reports it: nested model calls are summed into the calling tool's result. */
export interface Usage {
  input: number;
  output: number;
  cacheRead: number;
  cacheWrite: number;
}

/** A finalized tool call: `result` is what the tool returned, `durationMs` absent when the tool did not run. */
export interface ToolExecutionEndEvent {
  toolCallId: string;
  toolName: string;
  result: unknown;
  isError: boolean;
  durationMs?: number;
}

/** A finalized message; only assistant messages carry token usage. */
export interface MessageEndEvent {
  message: { role: string; usage?: Usage };
}

/** A message an extension adds to the session at a boundary. */
export interface CustomMessageDraft {
  type: "custom_message";
  customType: string;
  content: string;
  display: boolean;
}

/** The last point where an extension can keep the agent working. */
export interface SettleEvent {
  entries: unknown[];
  outcome: "completed" | "aborted" | "error";
}

/** `continue: true` asks pi for one more model request. */
export interface SettleResult {
  entries?: unknown[];
  continue?: boolean;
}

/** Before a run: `sections` are XML-tagged system prompt sections, mutable in place. */
export interface BeforeAgentStartEvent {
  systemPromptOptions: { sections: Record<string, string> };
}

export interface Model {
  provider: string;
  id: string;
}

/** The context pi passes to every handler and tool. */
export interface Context {
  cwd: string;
  hasUI: boolean;
  ui: { notify(message: string, type?: "info" | "warning" | "error"): void };
  sessionManager: { getSessionId(): string };
  model?: Model | undefined;
}

export interface TextContent {
  type: "text";
  text: string;
}

export interface ToolResult {
  content: TextContent[];
  details: unknown;
  /** The usage of the tool's nested model calls, when it made any; pi sums it into the session's totals. */
  usage?: Usage;
}

/** A tool the extension adds; `parameters` is a JSON Schema. */
export interface ToolDefinition<P> {
  name: string;
  label: string;
  description: string;
  promptSnippet?: string;
  parameters: object;
  execute(
    toolCallId: string,
    params: P,
    signal: AbortSignal | undefined,
    onUpdate: unknown,
    ctx: Context,
  ): Promise<ToolResult>;
}

export interface PiAPI {
  on(event: "session_start", handler: (event: unknown, ctx: Context) => Promise<void>): void;
  on(event: "before_agent_start", handler: (event: BeforeAgentStartEvent, ctx: Context) => Promise<undefined>): void;
  on(event: "tool_call", handler: (event: ToolCallEvent, ctx: Context) => Promise<ToolCallResult | undefined>): void;
  on(event: "agent_before_settle", handler: (event: SettleEvent, ctx: Context) => Promise<SettleResult | undefined>): void;
  on(event: "tool_execution_end", handler: (event: ToolExecutionEndEvent, ctx: Context) => Promise<void>): void;
  on(event: "message_end", handler: (event: MessageEndEvent, ctx: Context) => Promise<void>): void;
  registerTool<P>(tool: ToolDefinition<P>): void;
}

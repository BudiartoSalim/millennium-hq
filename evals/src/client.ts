// One chat completion request to an OpenAI-compatible endpoint, bounded in
// time and size. The timeout covers the connection, the headers and the
// whole body; the size cap counts the bytes as they arrive after fetch has
// decoded them, so neither Content-Length nor Content-Encoding can make the
// harness hold more than the cap. Redirects are refused: following one
// would send the request, and the key, to another server.
import { prop } from "./review.ts";

/** maxResponseBytes caps a response body, decoded. */
export const maxResponseBytes = 1 << 20;

/** Fetch is the fetch the client uses; tests pass a recording one. */
export type Fetch = (url: string, init: FetchInit) => Promise<FetchResponse>;

/** Request is one request to send. */
export interface Request {
  url: string;
  key: string | undefined;
  body: string;
  timeoutMs: number;
}

/** Reply is what a 200 response said; checks read only its content. */
export interface Reply {
  content: string;
  reasoning: string;
  finishReason: string | undefined;
  promptTokens: number | undefined;
  completionTokens: number | undefined;
}

/**
 * Outcome is how a request ended. "failed" is a run that got no usable
 * reply (timeout, size cap, non-200 status, malformed body); "unreachable"
 * means no response came at all, and the harness stops.
 */
export type Outcome =
  | { kind: "reply"; durationMs: number; reply: Reply }
  | { kind: "failed"; durationMs: number; reason: string; body: string }
  | { kind: "unreachable"; durationMs: number; reason: string };

/** send makes one request and never throws. */
export async function send(fetcher: Fetch, request: Request): Promise<Outcome> {
  const started = Date.now();
  const controller = new AbortController();
  const state: { stopped: string | undefined } = { stopped: undefined };
  const timer = setTimeout(() => stop(state, controller, `timed out after ${String(request.timeoutMs / 1000)} s`), request.timeoutMs);
  try {
    return await exchange(fetcher, request, controller, state, started);
  } finally {
    clearTimeout(timer);
  }
}

function stop(state: { stopped: string | undefined }, controller: AbortController, why: string): void {
  state.stopped ??= why;
  controller.abort();
}

async function exchange(
  fetcher: Fetch,
  request: Request,
  controller: AbortController,
  state: { stopped: string | undefined },
  started: number,
): Promise<Outcome> {
  let response: FetchResponse;
  try {
    response = await fetcher(request.url, init(request, controller.signal));
  } catch (error) {
    const durationMs = Date.now() - started;
    if (state.stopped !== undefined) return { kind: "failed", durationMs, reason: state.stopped, body: "" };
    return { kind: "unreachable", durationMs, reason: `could not reach the endpoint: ${describe(error)}` };
  }
  const body = await readBody(response, controller, state);
  const durationMs = Date.now() - started;
  if (state.stopped !== undefined || body.error !== undefined) {
    return { kind: "failed", durationMs, reason: state.stopped ?? body.error ?? "", body: body.text };
  }
  if (response.status !== 200) {
    return { kind: "failed", durationMs, reason: `status ${String(response.status)} ${response.statusText}`.trim(), body: body.text };
  }
  const reply = parseReply(body.text);
  if (typeof reply === "string") return { kind: "failed", durationMs, reason: reply, body: body.text };
  return { kind: "reply", durationMs, reply };
}

function init(request: Request, signal: AbortSignal): FetchInit {
  const headers: Record<string, string> = { "content-type": "application/json", accept: "application/json" };
  if (request.key !== undefined) headers["authorization"] = `Bearer ${request.key}`;
  return { method: "POST", headers, body: request.body, redirect: "error", signal };
}

// readBody reads the body up to the cap. A body cut short by the timeout or
// the cap comes back with what had arrived, for the report.
async function readBody(
  response: FetchResponse,
  controller: AbortController,
  state: { stopped: string | undefined },
): Promise<{ text: string; error?: string }> {
  const decoder = new TextDecoder();
  let text = "";
  let size = 0;
  try {
    const reader = response.body?.getReader();
    for (let chunk = await reader?.read(); chunk !== undefined && !chunk.done; chunk = await reader?.read()) {
      size += chunk.value?.byteLength ?? 0;
      if (size > maxResponseBytes) {
        stop(state, controller, `the response exceeded ${String(maxResponseBytes)} bytes`);
        break;
      }
      text += decoder.decode(chunk.value, { stream: true });
    }
  } catch (error) {
    return { text, error: `the response broke off: ${describe(error)}` };
  }
  return { text: text + decoder.decode() };
}

// describe names an error and its cause: fetch reports "fetch failed" and
// puts the reason (refused, unexpected redirect, DNS) in the cause.
function describe(error: unknown): string {
  const message = error instanceof Error ? error.message : String(error);
  const cause = error instanceof Error ? error.cause : undefined;
  return cause instanceof Error ? `${message}: ${cause.message}` : message;
}

/** parseReply reads a chat completion response field by field; a string is why it is malformed. */
export function parseReply(text: string): Reply | string {
  let data: unknown;
  try {
    data = JSON.parse(text);
  } catch {
    return "the response is not JSON";
  }
  const choices = prop(data, "choices");
  const choice: unknown = Array.isArray(choices) ? choices[0] : undefined;
  const message = prop(choice, "message");
  const content = prop(message, "content");
  if (typeof content !== "string" && content !== null) return "the response has no choices[0].message.content";
  const reasoning = prop(message, "reasoning_content") ?? prop(message, "reasoning");
  const usage = prop(data, "usage");
  return {
    content: content ?? "",
    reasoning: typeof reasoning === "string" ? reasoning : "",
    finishReason: optionalString(prop(choice, "finish_reason")),
    promptTokens: optionalNumber(prop(usage, "prompt_tokens")),
    completionTokens: optionalNumber(prop(usage, "completion_tokens")),
  };
}

function optionalString(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}

function optionalNumber(value: unknown): number | undefined {
  return typeof value === "number" ? value : undefined;
}

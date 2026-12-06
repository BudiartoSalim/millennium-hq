// One chat completion request to an OpenAI-compatible endpoint, bounded in
// time and size. The timeout is the only time limit: one timer covers the
// connection, the headers and the whole body, so a slow model that sends
// nothing until its reply is done gets all of it. The size cap counts the
// bytes as they arrive, so Content-Length cannot make the harness hold more
// than the cap; the request asks for an unencoded body, and the transport
// refuses any other. No redirect is followed: following one would send the
// request, and the key, to another server.
import { prop } from "./review.ts";

/** maxResponseBytes caps a response body. */
export const maxResponseBytes = 1 << 20;

/** Outgoing is the POST a transport sends. */
export interface Outgoing {
  url: string;
  headers: Record<string, string>;
  body: string;
  /** Aborts the exchange at whatever stage it is in. */
  signal: AbortSignal;
}

/** Incoming is a response whose headers are in: its status line, and its body as it arrives, unencoded. */
export interface Incoming {
  status: number;
  statusText: string;
  body: AsyncIterable<Uint8Array>;
}

/**
 * Transport sends one request and resolves once the response's headers are
 * in. It follows no redirect and has no time limit of its own. It rejects
 * with Unreachable when no connection could be made, and with any other
 * error when the exchange broke off after that. Tests pass a recording one.
 */
export type Transport = (request: Outgoing) => Promise<Incoming>;

/** Unreachable is a connection that could not be made: refused, no route, no such host, a failed TLS handshake. */
export class Unreachable extends Error {}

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
 * reply (timeout, size cap, non-200 status, malformed body, a connection
 * that broke off); "unreachable" means no connection could be made, and
 * the harness stops.
 */
export type Outcome =
  | { kind: "reply"; durationMs: number; reply: Reply }
  | { kind: "failed"; durationMs: number; reason: string; body: string }
  | { kind: "unreachable"; durationMs: number; reason: string };

interface State {
  stopped: string | undefined;
}

/** send makes one request and never throws. */
export async function send(transport: Transport, request: Request): Promise<Outcome> {
  const started = Date.now();
  const controller = new AbortController();
  const state: State = { stopped: undefined };
  const timer = setTimeout(() => stop(state, controller, `timed out after ${String(request.timeoutMs / 1000)} s`), request.timeoutMs);
  try {
    return await exchange(transport, request, controller, state, started);
  } finally {
    clearTimeout(timer);
  }
}

function stop(state: State, controller: AbortController, why: string): void {
  state.stopped ??= why;
  controller.abort();
}

async function exchange(transport: Transport, request: Request, controller: AbortController, state: State, started: number): Promise<Outcome> {
  let response: Incoming;
  try {
    response = await transport(outgoing(request, controller.signal));
  } catch (error) {
    return unanswered(error, state, Date.now() - started);
  }
  const body = await readBody(response.body, controller, state);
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

// unanswered classifies a request that got no response. The timeout comes
// first: a connection still being made when it fires fails the run like any
// other timeout, and only a connection that could not be made stops the
// harness.
function unanswered(error: unknown, state: State, durationMs: number): Outcome {
  if (state.stopped !== undefined) return { kind: "failed", durationMs, reason: state.stopped, body: "" };
  if (error instanceof Unreachable) return { kind: "unreachable", durationMs, reason: `could not reach the endpoint: ${error.message}` };
  return { kind: "failed", durationMs, reason: `the request failed: ${describe(error)}`, body: "" };
}

function outgoing(request: Request, signal: AbortSignal): Outgoing {
  const headers: Record<string, string> = { "content-type": "application/json", accept: "application/json", "accept-encoding": "identity" };
  if (request.key !== undefined) headers["authorization"] = `Bearer ${request.key}`;
  return { url: request.url, headers, body: request.body, signal };
}

// readBody reads the body up to the cap. A body cut short by the timeout or
// the cap comes back with what had arrived, for the report.
async function readBody(chunks: AsyncIterable<Uint8Array>, controller: AbortController, state: State): Promise<{ text: string; error?: string }> {
  const decoder = new TextDecoder();
  let text = "";
  let size = 0;
  try {
    for await (const chunk of chunks) {
      size += chunk.byteLength;
      if (size > maxResponseBytes) {
        stop(state, controller, `the response exceeded ${String(maxResponseBytes)} bytes`);
        break;
      }
      text += decoder.decode(chunk, { stream: true });
    }
  } catch (error) {
    return { text, error: `the response broke off: ${describe(error)}` };
  }
  return { text: text + decoder.decode() };
}

function describe(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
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

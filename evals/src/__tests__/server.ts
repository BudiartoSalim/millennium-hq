// A fake OpenAI-compatible endpoint for the tests: node:http on 127.0.0.1,
// port 0. The tests never contact anything else: recordingTransport refuses any
// URL that is not this loopback address, and the key the process might have
// inherited is replaced by a test value before any test runs.
import assert from "node:assert/strict";
import { createServer, type ServerResponse } from "node:http";
import type { Transport } from "../client.ts";
import { nodeTransport } from "../transport.ts";

/** testKey is the key the tests use: never a real one. */
export const testKey = "example-eval-key-for-tests";
process.env["MILLENNIUM_EVAL_API_KEY"] = testKey;

/** Received is one request the fake endpoint got. */
export interface Received {
  method: string;
  url: string;
  headers: Record<string, string | string[] | undefined>;
  body: string;
}

export type Handler = (request: Received, response: ServerResponse) => void;

/** FakeServer is a running fake endpoint. */
export interface FakeServer {
  url: string;
  received: Received[];
  close(): Promise<void>;
}

/** startServer starts a fake endpoint on 127.0.0.1 with an ephemeral port. */
export async function startServer(handler: Handler): Promise<FakeServer> {
  const received: Received[] = [];
  const server = createServer((request, response) => {
    let body = "";
    const decoder = new TextDecoder();
    request.on("data", (chunk) => (body += decoder.decode(chunk, { stream: true })));
    request.on("end", () => {
      const entry = { method: request.method ?? "", url: request.url ?? "", headers: request.headers, body: body + decoder.decode() };
      received.push(entry);
      handler(entry, response);
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  assert.ok(typeof address === "object" && address !== null, "the fake endpoint has an address");
  assert.equal(address.address, "127.0.0.1");
  assert.notEqual(address.port, 0);
  return {
    url: `http://127.0.0.1:${String(address.port)}`,
    received,
    close: () =>
      new Promise<void>((resolve) => {
        server.closeAllConnections();
        server.close(() => resolve());
      }),
  };
}

/** completion is a chat completion response body. */
export function completion(content: string | null, more: Record<string, unknown> = {}): string {
  return JSON.stringify({
    id: "x",
    choices: [{ index: 0, finish_reason: "stop", message: { role: "assistant", content, ...more } }],
    usage: { prompt_tokens: 100, completion_tokens: 20 },
  });
}

/** answer is a handler that replies 200 with the content. */
export function answer(content: string | null, more: Record<string, unknown> = {}): Handler {
  return (_request, response) => {
    response.writeHead(200, { "content-type": "application/json" });
    response.end(completion(content, more));
  };
}

/** held is a handler that holds the headers for ms, then answers as the given one. */
export function held(ms: number, handler: Handler): Handler {
  return (request, response) => {
    const timer = setTimeout(() => handler(request, response), ms);
    response.on("close", () => clearTimeout(timer));
  };
}

/** recordingTransport is the real transport, limited to the loopback test server, recording each URL. */
export function recordingTransport(): { transport: Transport; urls: string[] } {
  const urls: string[] = [];
  const recording: Transport = (outgoing) => {
    urls.push(outgoing.url);
    assert.match(outgoing.url, /^https?:\/\/127\.0\.0\.1:[0-9]+\//, "tests contact only the loopback fake endpoint");
    return nodeTransport(outgoing);
  };
  return { transport: recording, urls };
}

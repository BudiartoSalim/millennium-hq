import assert from "node:assert/strict";
import { Socket } from "node:net";
import { test } from "node:test";
import { answer, completion, held, recordingTransport, startServer, type Handler } from "./__tests__/server.ts";
import { send, type Outcome } from "./client.ts";

async function against(handler: Handler, options: { scheme?: string; timeoutMs?: number } = {}): Promise<{ outcome: Outcome; received: number }> {
  const server = await startServer(handler);
  try {
    const url = `${server.url.replace(/^http:/, options.scheme ?? "http:")}/v1/chat/completions`;
    const outcome = await send(recordingTransport().transport, { url, key: undefined, body: "{}", timeoutMs: options.timeoutMs ?? 5000 });
    return { outcome, received: server.received.length };
  } finally {
    await server.close();
  }
}

function reason(outcome: Outcome): string {
  return outcome.kind === "reply" ? "" : outcome.reason;
}

// The transport has no time limit of its own below --timeout. Node's fetch
// had one at 300 s (E2E-1), too long for a unit test to wait out; holding
// the headers, then the body, well past a short limit shows there is none
// in between, and main.test.ts checks the real environment uses this
// transport.
test("headers held 2 s under a 5 s timeout, then a body held 1 s, get the reply", async () => {
  const slowBody: Handler = (_request, response) => {
    response.writeHead(200, { "content-type": "application/json" });
    response.flushHeaders();
    held(1000, (_q, r) => r.end(completion("worth the wait")))(_request, response);
  };
  const { outcome } = await against(held(2000, slowBody), { timeoutMs: 5000 });
  assert.equal(outcome.kind, "reply", reason(outcome));
  assert.ok(outcome.kind === "reply" && outcome.reply.content === "worth the wait");
  assert.ok(outcome.durationMs >= 3000, String(outcome.durationMs));
});

test("a TLS handshake that fails is unreachable: no connection was made", async () => {
  const { outcome } = await against(answer("plain http"), { scheme: "https:" });
  assert.equal(outcome.kind, "unreachable");
  assert.match(reason(outcome), /^could not reach the endpoint: .*(SSL|TLS|EPROTO|wrong version)/i);
});

test("an encoded body fails the run unread, whatever the coding; identity is read", async () => {
  const codings: Array<[string, string]> = [
    ["gzip", '"gzip"'],
    ["deflate", '"deflate"'],
    ["br", '"br"'],
    ["zstd", '"zstd"'],
    ["GZIP, br", '"gzip, br"'],
    ["x".repeat(100), JSON.stringify("x".repeat(40))],
  ];
  for (const [coding, shown] of codings) {
    const { outcome } = await against((_request, response) => {
      response.writeHead(200, { "content-type": "application/json", "content-encoding": coding });
      response.end(completion("unencoded after all"));
    });
    assert.equal(outcome.kind, "failed", coding);
    assert.equal(reason(outcome), `the request failed: the response is encoded (Content-Encoding ${shown}); the harness asked for an unencoded body and does not decode one`, coding);
  }
  for (const coding of ["identity", " Identity ", ""]) {
    const { outcome } = await against((_request, response) => {
      response.writeHead(200, { "content-type": "application/json", "content-encoding": coding });
      response.end(completion("plain"));
    });
    assert.equal(outcome.kind, "reply", `${JSON.stringify(coding)}: ${reason(outcome)}`);
  }
});

// F10-3: a server that dies without closing the connection was noticed only
// when --timeout fired, hours later for a slow model. The transport turns
// keepalive on for every request's socket, plain and TLS, with a first probe
// within 60 s. Node's own sockets never call setKeepAlive for a request
// without an agent, so a call seen here is the transport's.
test("every request's socket gets TCP keepalive with a first probe within 60 s", async () => {
  const calls: Array<[boolean | undefined, number | undefined]> = [];
  const original = Socket.prototype.setKeepAlive;
  Socket.prototype.setKeepAlive = function (enable?: boolean, initialDelayMs?: number) {
    calls.push([enable, initialDelayMs]);
    return original.call(this, enable, initialDelayMs);
  };
  try {
    await against(answer("plain"));
    await against(answer("plain"));
    await against(answer("plain http"), { scheme: "https:" });
  } finally {
    Socket.prototype.setKeepAlive = original;
  }
  assert.equal(calls.length, 3, JSON.stringify(calls));
  for (const [enable, delay] of calls) {
    assert.equal(enable, true);
    assert.ok(delay !== undefined && delay > 0 && delay <= 60_000, String(delay));
  }
});

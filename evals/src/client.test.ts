import assert from "node:assert/strict";
import { test } from "node:test";
import { gzipSync } from "node:zlib";
import { answer, completion, recordingTransport, startServer, testKey, type Handler } from "./__tests__/server.ts";
import { maxResponseBytes, parseReply, send, Unreachable, type Outcome, type Transport } from "./client.ts";

async function against(handler: Handler, options: { key?: string; timeoutMs?: number } = {}): Promise<{ outcome: Outcome; server: Awaited<ReturnType<typeof startServer>> }> {
  const server = await startServer(handler);
  try {
    const { transport } = recordingTransport();
    const outcome = await send(transport, { url: `${server.url}/v1/chat/completions`, key: options.key, body: '{"model":"m"}', timeoutMs: options.timeoutMs ?? 5000 });
    return { outcome, server };
  } finally {
    await server.close();
  }
}

function reason(outcome: Outcome): string {
  return outcome.kind === "reply" ? "" : outcome.reason;
}

const request = { url: "http://127.0.0.1:1/", key: undefined, body: "{}", timeoutMs: 1000 };

test("send posts the body as JSON, asks for it unencoded, and reads the reply, reasoning kept apart", async () => {
  const { outcome, server } = await against(answer("the answer", { reasoning_content: "thinking..." }));
  assert.equal(outcome.kind, "reply");
  assert.ok(outcome.kind === "reply");
  assert.deepEqual(outcome.reply, { content: "the answer", reasoning: "thinking...", finishReason: "stop", promptTokens: 100, completionTokens: 20 });
  const [received] = server.received;
  assert.equal(received?.method, "POST");
  assert.equal(received?.url, "/v1/chat/completions");
  assert.equal(received?.body, '{"model":"m"}');
  assert.equal(received?.headers["content-type"], "application/json");
  assert.equal(received?.headers["accept"], "application/json");
  assert.equal(received?.headers["accept-encoding"], "identity");
  assert.equal(received?.headers["content-length"], "13");
  assert.equal(received?.headers["connection"], "close");
  assert.equal(received?.headers["authorization"], undefined);
});

test("send puts the key in the Authorization header only", async () => {
  const { server } = await against(answer("ok"), { key: testKey });
  const [received] = server.received;
  assert.equal(received?.headers["authorization"], `Bearer ${testKey}`);
  assert.ok(!(received?.body ?? "").includes(testKey));
  assert.ok(!(received?.url ?? "").includes(testKey));
});

test("a non-200 status fails the run, with the body for the report", async () => {
  const { outcome } = await against((_request, response) => {
    response.writeHead(503, "Busy", { "content-type": "text/plain" });
    response.end("loading model");
  });
  assert.deepEqual(outcome.kind === "failed" && [outcome.reason, outcome.body], ["status 503 Busy", "loading model"]);
});

test("a malformed body fails the run", async () => {
  const bodies: Array<[string, string]> = [
    ["<html>oops</html>", "the response is not JSON"],
    ["{}", "the response has no choices[0].message.content"],
    ['{"choices": []}', "the response has no choices[0].message.content"],
    ['{"choices": [{"message": {"content": 7}}]}', "the response has no choices[0].message.content"],
  ];
  for (const [body, want] of bodies) {
    const { outcome } = await against((_request, response) => {
      response.writeHead(200, { "content-type": "application/json" });
      response.end(body);
    });
    assert.equal(outcome.kind, "failed", body);
    assert.equal(reason(outcome), want, body);
  }
});

test("a chunked body past the cap fails the run", async () => {
  const { outcome } = await against((_request, response) => {
    response.writeHead(200, { "content-type": "application/json" });
    const chunk = "x".repeat(64 * 1024);
    for (let sent = 0; sent <= maxResponseBytes; sent += chunk.length) response.write(chunk);
    response.end("x");
  });
  assert.equal(outcome.kind, "failed");
  assert.equal(reason(outcome), `the response exceeded ${String(maxResponseBytes)} bytes`);
  assert.ok(outcome.kind === "failed" && outcome.body.length <= maxResponseBytes);
});

test("a body past the cap fails the run whatever its Content-Length says", async () => {
  const { outcome } = await against((_request, response) => {
    response.writeHead(200, { "content-type": "application/json", "content-length": String(maxResponseBytes + 1) });
    response.end("x".repeat(maxResponseBytes + 1));
  });
  assert.equal(reason(outcome), `the response exceeded ${String(maxResponseBytes)} bytes`);
});

test("a gzip body that would inflate past the cap fails the run unread, whatever its Content-Length says", async () => {
  const bomb = gzipSync(new Uint8Array(maxResponseBytes * 2).fill(0x20));
  assert.ok(bomb.length < 64 * 1024);
  const { outcome } = await against((_request, response) => {
    response.writeHead(200, { "content-type": "application/json", "content-encoding": "gzip", "content-length": String(bomb.length) });
    response.end(bomb);
  });
  assert.equal(outcome.kind, "failed");
  assert.equal(reason(outcome), 'the request failed: the response is encoded (Content-Encoding "gzip"); the harness asked for an unencoded body and does not decode one');
  assert.ok(outcome.kind === "failed" && outcome.body === "");
});

test("a body that drips after the headers times out", async () => {
  let timer: unknown;
  const { outcome } = await against(
    (_request, response) => {
      response.writeHead(200, { "content-type": "application/json" });
      response.flushHeaders();
      const drip = () => {
        response.write("x");
        timer = setTimeout(drip, 20);
      };
      drip();
      response.on("close", () => clearTimeout(timer));
    },
    { timeoutMs: 300 },
  );
  assert.equal(outcome.kind, "failed");
  assert.equal(reason(outcome), "timed out after 0.3 s");
  assert.ok(outcome.durationMs >= 300 && outcome.durationMs < 3000, String(outcome.durationMs));
});

test("an endpoint that never answers times out", async () => {
  const { outcome } = await against(() => undefined, { timeoutMs: 200 });
  assert.deepEqual([outcome.kind, reason(outcome)], ["failed", "timed out after 0.2 s"]);
});

test("a timeout while the connection is still being made fails the run; it is not unreachable", async () => {
  const connecting: Transport = (outgoing) => new Promise((_resolve, reject) => outgoing.signal.addEventListener("abort", () => reject(new Unreachable("connect ETIMEDOUT"))));
  const outcome = await send(connecting, { ...request, timeoutMs: 100 });
  assert.deepEqual([outcome.kind, reason(outcome)], ["failed", "timed out after 0.1 s"]);
});

test("a long --timeout is kept as it is, not cut short", async () => {
  const { outcome } = await against(answer("slow but fine"), { timeoutMs: 86_400_000 });
  assert.equal(outcome.kind, "reply");
});

test("a response that breaks off fails the run", async () => {
  const { outcome } = await against((_request, response) => {
    response.writeHead(200, { "content-type": "application/json", "content-length": "1000" });
    response.write('{"choices": [');
    setTimeout(() => response.destroy(), 20);
  });
  assert.equal(outcome.kind, "failed");
  assert.match(reason(outcome), /^the response broke off: /);
  assert.ok(outcome.kind === "failed" && outcome.body.startsWith('{"choices": ['));
});

test("a connection reset after the request was sent fails the run; it is not unreachable", async () => {
  const { outcome, server } = await against((_request, response) => response.destroy());
  assert.equal(server.received.length, 1);
  assert.deepEqual([outcome.kind, reason(outcome)], ["failed", "the request failed: socket hang up"]);
});

test("an endpoint that is down is unreachable", async () => {
  const server = await startServer(answer("x"));
  await server.close();
  const outcome = await send(recordingTransport().transport, { ...request, url: `${server.url}/v1/chat/completions`, timeoutMs: 5000 });
  assert.equal(outcome.kind, "unreachable");
  assert.match(reason(outcome), /^could not reach the endpoint: connect ECONNREFUSED 127\.0\.0\.1:[0-9]+$/);
});

test("a redirect is not followed: the run fails and the second server gets nothing", async () => {
  const second = await startServer(answer("followed"));
  try {
    const { outcome, server } = await against(
      (_request, response) => {
        response.writeHead(302, { location: `${second.url}/v1/chat/completions` });
        response.end();
      },
      { key: testKey },
    );
    assert.deepEqual([outcome.kind, reason(outcome)], ["failed", "status 302 Found"]);
    assert.equal(server.received.length, 1);
    assert.equal(second.received.length, 0);
  } finally {
    await second.close();
  }
});

test("send reports what a transport rejects with: Unreachable stops, anything else fails the run", async () => {
  const unreachable = await send(() => Promise.reject(new Unreachable("getaddrinfo ENOTFOUND model.invalid")), request);
  assert.deepEqual([unreachable.kind, reason(unreachable)], ["unreachable", "could not reach the endpoint: getaddrinfo ENOTFOUND model.invalid"]);
  const plain = await send(() => Promise.reject("plain failure"), request);
  assert.deepEqual([plain.kind, reason(plain)], ["failed", "the request failed: plain failure"]);
});

test("parseReply takes a null content as empty and other reasoning field names", () => {
  assert.deepEqual(parseReply(completion(null, { reasoning: "r" })), { content: "", reasoning: "r", finishReason: "stop", promptTokens: 100, completionTokens: 20 });
  assert.deepEqual(parseReply('{"choices":[{"message":{"content":"c","reasoning_content":5},"finish_reason":1}],"usage":"none"}'), {
    content: "c",
    reasoning: "",
    finishReason: undefined,
    promptTokens: undefined,
    completionTokens: undefined,
  });
});

import assert from "node:assert/strict";
import { test } from "node:test";
import { gzipSync } from "node:zlib";
import { answer, completion, recordingFetch, startServer, testKey, type Handler } from "./__tests__/server.ts";
import { maxResponseBytes, parseReply, send, type Outcome } from "./client.ts";

async function against(handler: Handler, options: { key?: string; timeoutMs?: number } = {}): Promise<{ outcome: Outcome; server: Awaited<ReturnType<typeof startServer>> }> {
  const server = await startServer(handler);
  try {
    const { fetch } = recordingFetch();
    const outcome = await send(fetch, { url: `${server.url}/v1/chat/completions`, key: options.key, body: '{"model":"m"}', timeoutMs: options.timeoutMs ?? 5000 });
    return { outcome, server };
  } finally {
    await server.close();
  }
}

function reason(outcome: Outcome): string {
  return outcome.kind === "reply" ? "" : outcome.reason;
}

test("send posts the body as JSON and reads the reply, reasoning kept apart", async () => {
  const { outcome, server } = await against(answer("the answer", { reasoning_content: "thinking..." }));
  assert.equal(outcome.kind, "reply");
  assert.ok(outcome.kind === "reply");
  assert.deepEqual(outcome.reply, { content: "the answer", reasoning: "thinking...", finishReason: "stop", promptTokens: 100, completionTokens: 20 });
  const [request] = server.received;
  assert.equal(request?.method, "POST");
  assert.equal(request?.url, "/v1/chat/completions");
  assert.equal(request?.body, '{"model":"m"}');
  assert.equal(request?.headers["content-type"], "application/json");
  assert.equal(request?.headers["authorization"], undefined);
});

test("send puts the key in the Authorization header only", async () => {
  const { server } = await against(answer("ok"), { key: testKey });
  const [request] = server.received;
  assert.equal(request?.headers["authorization"], `Bearer ${testKey}`);
  assert.ok(!(request?.body ?? "").includes(testKey));
  assert.ok(!(request?.url ?? "").includes(testKey));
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

test("a gzip body that inflates past the cap fails the run, whatever its Content-Length says", async () => {
  const bomb = gzipSync(new Uint8Array(maxResponseBytes * 2).fill(0x20));
  assert.ok(bomb.length < 64 * 1024);
  const { outcome } = await against((_request, response) => {
    response.writeHead(200, { "content-type": "application/json", "content-encoding": "gzip", "content-length": String(bomb.length) });
    response.end(bomb);
  });
  assert.equal(reason(outcome), `the response exceeded ${String(maxResponseBytes)} bytes`);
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

test("an endpoint that is down is unreachable", async () => {
  const server = await startServer(answer("x"));
  await server.close();
  const outcome = await send(recordingFetch().fetch, { url: `${server.url}/v1/chat/completions`, key: undefined, body: "{}", timeoutMs: 5000 });
  assert.equal(outcome.kind, "unreachable");
  assert.match(reason(outcome), /^could not reach the endpoint: fetch failed/);
});

test("a redirect is refused: the second server gets nothing", async () => {
  const second = await startServer(answer("followed"));
  try {
    const { outcome } = await against(
      (_request, response) => {
        response.writeHead(302, { location: `${second.url}/v1/chat/completions` });
        response.end();
      },
      { key: testKey },
    );
    assert.equal(outcome.kind, "unreachable");
    assert.match(reason(outcome), /redirect/);
    assert.equal(second.received.length, 0);
  } finally {
    await second.close();
  }
});

test("send reports a thrown non-Error as it is", async () => {
  const outcome = await send(() => Promise.reject("plain failure"), { url: "http://127.0.0.1:1/", key: undefined, body: "{}", timeoutMs: 1000 });
  assert.deepEqual([outcome.kind, reason(outcome)], ["unreachable", "could not reach the endpoint: plain failure"]);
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

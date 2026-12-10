import assert from "node:assert/strict";
import { test } from "node:test";
import { completion } from "./__tests__/server.ts";
import type { Case } from "./cases.ts";
import { Unreachable, type Transport } from "./client.ts";
import { chars, completed, requestBody, runCases, userMessage, type Settings } from "./runner.ts";

// fakeTransport answers from a script, no network: a status and body, or a rejection.
function fakeTransport(script: Array<[number, string] | Error>): { transport: Transport; bodies: string[] } {
  const bodies: string[] = [];
  const transport: Transport = (outgoing) => {
    bodies.push(outgoing.body);
    const next = script.shift();
    if (next === undefined || next instanceof Error) return Promise.reject(next ?? new Error("script ran out"));
    const [status, text] = next;
    const body = (async function* () {
      yield new TextEncoder().encode(text);
    })();
    return Promise.resolve({ status, statusText: "", body });
  };
  return { transport, bodies };
}

const kase: Case = {
  name: "review",
  role: { kind: "agent", name: "reviewer" },
  task: "  Review the change.\n",
  files: [
    { path: "spec.md", text: "AC-1\n" },
    { path: "change.diff", text: "+x" },
  ],
  checks: [
    { kind: "matches", name: "says-ok", pattern: /\bOK\b/ },
    { kind: "not-matches", name: "no-lgtm", pattern: /LGTM/ },
  ],
};

const settings: Settings = { url: "http://127.0.0.1:1/v1/chat/completions", key: undefined, model: "m", runs: 3, timeoutMs: 1000, bodyExtra: undefined };

test("userMessage is the task and each file, delimited", () => {
  assert.equal(userMessage(kase), 'Review the change.\n\n<file path="spec.md">\nAC-1\n</file>\n\n<file path="change.diff">\n+x\n</file>');
  assert.equal(userMessage({ ...kase, files: [] }), "Review the change.");
});

test("requestBody puts the extra fields first and keeps the harness's own", () => {
  const body = JSON.parse(requestBody({ ...settings, bodyExtra: { chat_template_kwargs: { enable_thinking: false }, temperature: 0.2 } }, "sys", "usr"));
  assert.deepEqual(body, {
    chat_template_kwargs: { enable_thinking: false },
    temperature: 0.2,
    model: "m",
    messages: [
      { role: "system", content: "sys" },
      { role: "user", content: "usr" },
    ],
    stream: false,
  });
  assert.deepEqual(Object.keys(JSON.parse(requestBody(settings, "s", "u"))), ["model", "messages", "stream"]);
});

test("runCases runs each case N times in order and judges each reply's content only", async () => {
  const { transport, bodies } = fakeTransport([
    [200, completion("OK, no LGTM")],
    [200, completion("", { reasoning_content: "OK" })],
    [200, completion("OK")],
  ]);
  const progress: string[] = [];
  const results = await runCases([{ case: kase, system: "sys" }], settings, transport, (line) => progress.push(line));
  assert.equal(bodies.length, 3);
  assert.equal(results.stopped, undefined);
  const [result] = results.cases;
  assert.equal(result?.role, "agent reviewer");
  assert.deepEqual(result?.checkNames, ["says-ok", "no-lgtm"]);
  assert.equal(result?.systemChars, 3);
  assert.deepEqual(
    result?.runs.map((run) => [run.outcome, run.contentChars, run.reasoningChars, run.checks.map((check) => check.pass)]),
    [
      ["reply", 11, 0, [true, false]],
      ["reply", 0, 2, [false, false]],
      ["reply", 2, 0, [true, true]],
    ],
  );
  assert.equal(result?.runs[0]?.promptTokens, 100);
  assert.equal(completed(results), true);
  assert.equal(progress.length, 3);
  assert.match(progress[0] ?? "", /^review run 1\/3: [0-9.]+ s$/);
});

test("a run without a usable reply fails every check, not-matches included", async () => {
  const big = "x".repeat((1 << 20) + 1);
  const { transport } = fakeTransport([
    [500, "boom"],
    [200, big],
    [200, "not json"],
  ]);
  const progress: string[] = [];
  const results = await runCases([{ case: kase, system: "sys" }], settings, transport, (line) => progress.push(line));
  const runs = results.cases[0]?.runs ?? [];
  assert.deepEqual(
    runs.map((run) => [run.outcome, run.failure]),
    [
      ["failed", "status 500"],
      ["failed", "the response exceeded 1048576 bytes"],
      ["failed", "the response is not JSON"],
    ],
  );
  for (const run of runs) assert.deepEqual(run.checks.map((check) => [check.pass, check.reason]), [
    [false, `the run failed: ${run.failure ?? ""}`],
    [false, `the run failed: ${run.failure ?? ""}`],
  ]);
  assert.equal(runs[0]?.text, "boom");
  assert.equal(completed(results), false);
  assert.match(progress[0] ?? "", /^review run 1\/3: [0-9.]+ s, failed: status 500$/);
});

test("an unreachable endpoint stops the run at once", async () => {
  const { transport, bodies } = fakeTransport([[200, completion("OK")], new Unreachable("connect ECONNREFUSED 127.0.0.1:1")]);
  const results = await runCases([{ case: kase, system: "s" }, { case: { ...kase, name: "second" }, system: "s" }], settings, transport, () => undefined);
  assert.equal(bodies.length, 2);
  assert.equal(results.stopped, "could not reach the endpoint: connect ECONNREFUSED 127.0.0.1:1");
  assert.deepEqual(results.cases.map((c) => c.runs.map((run) => run.outcome)), [["reply", "unreachable"]]);
  assert.equal(results.cases[0]?.runs[1]?.text, "");
  assert.equal(completed(results), false);
});

test("a connection that breaks off fails its run and the harness goes on", async () => {
  const { transport, bodies } = fakeTransport([new Error("socket hang up"), [200, completion("OK")], [200, completion("OK")], [200, completion("OK")]]);
  const second = { case: { ...kase, name: "second", checks: [] }, system: "s" };
  const results = await runCases([{ case: kase, system: "s" }, second], { ...settings, runs: 2 }, transport, () => undefined);
  assert.equal(bodies.length, 4);
  assert.equal(results.stopped, undefined);
  assert.deepEqual(results.cases.map((c) => c.runs.map((run) => [run.outcome, run.failure])), [
    [["failed", "the request failed: socket hang up"], ["reply", undefined]],
    [["reply", undefined], ["reply", undefined]],
  ]);
  assert.equal(completed(results), false);
});

// A run judges the reply as its report saves it, so that re-scoring the
// report reaches the same verdicts: the key redacted, controls escaped.
test("runCases judges the reply as the report saves it: the key redacted, control characters escaped", async () => {
  const strict: Case = {
    ...kase,
    checks: [
      { kind: "not-matches", name: "no-key", pattern: /secret-key-1/ },
      { kind: "matches", name: "ends-a-line", pattern: /OK\.$/m },
      { kind: "matches", name: "escaped", pattern: /OK\.\\u000d\n\[redacted\]/ },
    ],
  };
  const { transport } = fakeTransport([[200, completion("OK.\r\nsecret-key-1")]]);
  const results = await runCases([{ case: strict, system: "s" }], { ...settings, runs: 1, key: "secret-key-1" }, transport, () => undefined);
  const run = results.cases[0]?.runs[0];
  assert.deepEqual(run?.checks.map((check) => [check.name, check.pass]), [["no-key", true], ["ends-a-line", false], ["escaped", true]]);
  assert.equal(run?.text, "OK.\r\nsecret-key-1");
  assert.equal(run?.contentChars, 17);
});

test("chars counts characters, not UTF-16 units", () => {
  assert.equal(chars("a😀é"), 3);
  assert.equal(chars(""), 0);
});

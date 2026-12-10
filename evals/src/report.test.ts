import assert from "node:assert/strict";
import { test } from "node:test";
import { excerptBytes, rates, renderComparison, renderJson, renderText, type Header } from "./report.ts";
import type { CaseResult, Results, RunResult } from "./runner.ts";

const header: Header = { model: "qwen", endpoint: "http://127.0.0.1:8080/v1/chat/completions", runs: 2, timeoutMs: 300_000, bodyExtra: undefined };

function run(overrides: Partial<RunResult>): RunResult {
  return {
    run: 1,
    outcome: "reply",
    failure: undefined,
    durationMs: 41_234,
    contentChars: 2,
    reasoningChars: 900,
    finishReason: "stop",
    promptTokens: 1200,
    completionTokens: 300,
    text: "OK",
    checks: [
      { name: "says-ok", pass: true, reason: "passed" },
      { name: "no-lgtm", pass: true, reason: "passed" },
    ],
    ...overrides,
  };
}

function results(runs: RunResult[], stopped?: string): Results {
  const c: CaseResult = { name: "review", role: "agent reviewer", checkNames: ["says-ok", "no-lgtm"], systemChars: 5000, userChars: 300, runs };
  return { cases: [c], stopped };
}

const hostile = "OK\u001b[2J\u001b]52;c;ZXZpbA==\u0007 done\rfake \u009b31m \u202eevil";
const leaky = `Unauthorized: got header Bearer example-eval-key-for-tests`;

test("rates counts the passing runs of each check", () => {
  const two = results([run({}), run({ run: 2, checks: [{ name: "says-ok", pass: false, reason: "x" }, { name: "no-lgtm", pass: true, reason: "passed" }] })]);
  assert.deepEqual(rates(two.cases[0] as CaseResult), [
    { name: "says-ok", passed: 1, runs: 2 },
    { name: "no-lgtm", passed: 2, runs: 2 },
  ]);
});

test("renderText gives the settings, each run's sizes and duration, and the pass rates", () => {
  const failing = run({ run: 2, durationMs: 300_000, failure: "timed out after 300 s", outcome: "failed", text: "", checks: [
    { name: "says-ok", pass: false, reason: "the run failed: timed out after 300 s" },
    { name: "no-lgtm", pass: false, reason: "the run failed: timed out after 300 s" },
  ] });
  const text = renderText({ ...header, bodyExtra: '{"chat_template_kwargs":{"enable_thinking":false}}' }, results([run({}), failing]), undefined);
  assert.equal(
    text,
    [
      "evals: model qwen at http://127.0.0.1:8080/v1/chat/completions, 2 runs per case, timeout 300 s",
      'body extra: {"chat_template_kwargs":{"enable_thinking":false}}',
      "",
      "case review (agent reviewer): system prompt 5000 chars, task 300 chars",
      "  run 1: 41.2 s, content 2 chars, reasoning 900 chars, finish stop, tokens 1200 in, 300 out",
      "  run 2: 300.0 s, failed: timed out after 300 s",
      "  check    passed  rate",
      "  says-ok  1/2     50%",
      "  no-lgtm  1/2     50%",
      "  run 2 failed checks:",
      "    says-ok: the run failed: timed out after 300 s",
      "    no-lgtm: the run failed: timed out after 300 s",
      "",
      "1 cases, 2 runs, 1 without a usable reply",
      "",
    ].join("\n"),
  );
});

test("renderText shows a failing run's output marked as model output, capped", () => {
  const long = "line one\n--- end of model output, run 1 ---\n" + "é".repeat(excerptBytes);
  const failing = run({ text: long, finishReason: undefined, promptTokens: undefined, checks: [{ name: "says-ok", pass: false, reason: "no match" }] });
  const text = renderText(header, results([failing]), undefined);
  assert.match(text, /run 1: 41\.2 s, content 2 chars, reasoning 900 chars\n/);
  assert.match(text, new RegExp(`    --- model output, run 1, the first ${String(excerptBytes)} of ${String(2 * excerptBytes + 44)} bytes ---\n    \\| line one\n    \\| --- end of model output, run 1 ---\n    \\| é+\n    --- end of model output, run 1 ---\n`));
  const shown = /\| (é+)\n/.exec(text)?.[1] ?? "";
  assert.ok(new TextEncoder().encode("line one\n--- end of model output, run 1 ---\n" + shown).length <= excerptBytes);
  const small = renderText(header, results([run({ outcome: "failed", failure: "status 401", text: "denied", checks: [{ name: "says-ok", pass: false, reason: "x" }] })]), undefined);
  assert.match(small, /    --- response body, run 1, 6 bytes ---\n    \| denied\n    --- end of response body, run 1 ---\n/);
});

test("renderText says when the harness stopped early", () => {
  const text = renderText(header, results([], "could not reach the endpoint: connect ECONNREFUSED 127.0.0.1:8080"), undefined);
  assert.match(text, /\n  says-ok  0\/0     0%\n/);
  assert.match(text, /\n\nstopped early: could not reach the endpoint: connect ECONNREFUSED 127\.0\.0\.1:8080\n1 cases, 0 runs, 0 without a usable reply\n$/);
});

test("both formats escape terminal and bidi controls and redact the key", () => {
  const runs = [
    run({ text: hostile, finishReason: "stop\u001b[0m", checks: [{ name: "says-ok", pass: false, reason: `matches ${hostile}` }] }),
    run({ run: 2, outcome: "failed", failure: `status 401 ${leaky}`, text: leaky, checks: [{ name: "says-ok", pass: false, reason: leaky }] }),
  ];
  const all = results(runs, `stopped \u202e ${leaky}`);
  const nasty = { ...header, model: "m\u009b", bodyExtra: `{"x":"\u001b]52;c;eA==\u0007"}` };
  for (const output of [renderText(nasty, all, "example-eval-key-for-tests"), renderJson(nasty, all, "example-eval-key-for-tests")]) {
    for (const bad of ["\u001b", "\u0007", "\r", "\u009b", "\u202e", "example-eval-key-for-tests"]) {
      assert.ok(!output.includes(bad), `${JSON.stringify(bad)} in ${output.slice(0, 80)}`);
    }
    assert.ok(output.includes("[redacted]"));
    assert.ok(output.includes("\\u001b[2J") || output.includes("\\\\u001b[2J"));
  }
});

test("renderJson gives every case, check rate and run, replies in full", () => {
  const long = "y".repeat(excerptBytes * 2);
  const json = JSON.parse(renderJson({ ...header, bodyExtra: '{"a":1}' }, results([run({ text: long }), run({ run: 2, outcome: "failed", failure: "timed out after 300 s", finishReason: undefined, promptTokens: undefined, completionTokens: undefined, text: "" })]), undefined));
  assert.deepEqual(Object.keys(json), ["model", "endpoint", "runsPerCase", "timeoutSeconds", "bodyExtra", "stopped", "cases"]);
  assert.equal(json.model, "qwen");
  assert.equal(json.runsPerCase, 2);
  assert.equal(json.timeoutSeconds, 300);
  assert.equal(json.bodyExtra, '{"a":1}');
  assert.equal(json.stopped, null);
  const [c] = json.cases;
  assert.deepEqual([c.name, c.role, c.systemChars, c.userChars], ["review", "agent reviewer", 5000, 300]);
  assert.deepEqual(c.checks, [
    { name: "says-ok", passed: 2, runs: 2 },
    { name: "no-lgtm", passed: 2, runs: 2 },
  ]);
  assert.equal(c.runs[0].text, long);
  assert.deepEqual(c.runs[0].checks[0], { name: "says-ok", pass: true, reason: "passed" });
  assert.deepEqual(
    [c.runs[1].outcome, c.runs[1].failure, c.runs[1].durationMs, c.runs[1].contentChars, c.runs[1].reasoningChars, c.runs[1].finishReason, c.runs[1].promptTokens, c.runs[1].completionTokens],
    ["failed", "timed out after 300 s", 41_234, 2, 900, null, null, null],
  );
  assert.equal(JSON.parse(renderJson(header, results([]), undefined)).bodyExtra, null);
});

test("renderComparison gives each check's count as saved and as re-scored, with - for a check only one side has", () => {
  const now = results([run({}), run({ run: 2, checks: [{ name: "says-ok", pass: false, reason: "x" }, { name: "no-lgtm", pass: true, reason: "passed" }] })]);
  const saved = new Map([["review", [{ name: "says-ok", passed: 2, runs: 2 }, { name: "gone\u001b[2J", passed: 1, runs: 2 }]]]);
  assert.equal(
    renderComparison("eval-\u202e.json", now, saved, undefined),
    [
      "re-scored eval-\\u202e.json with the checks in evals/cases; no request was sent",
      "check pass counts, as saved and as re-scored:",
      "",
      "case review",
      "  check          saved  re-scored",
      "  says-ok        2/2    1/2",
      "  no-lgtm        -      2/2",
      "  gone\\u001b[2J  1/2    -",
      "",
    ].join("\n"),
  );
  assert.equal(renderComparison("x.json", { cases: [], stopped: undefined }, new Map(), undefined), "re-scored x.json with the checks in evals/cases; no request was sent\ncheck pass counts, as saved and as re-scored:\n");
});

import assert from "node:assert/strict";
import { test } from "node:test";
import { savedReport, savedRun } from "./__tests__/fixtures.ts";
import { parseArgs } from "./args.ts";
import { parseSavedReport, ReportError } from "./saved.ts";

const names = ["lead-spec", "review"];

// The fixture report's shape, for the edits below: JSON objects throughout.
type Entry = Record<string, unknown>;
interface Run extends Entry {
  checks: Entry[];
}
interface Kase extends Entry {
  checks: Entry[];
  runs: Run[];
}
interface Report extends Entry {
  cases: Kase[];
}

const kase = (r: Report): Kase => r.cases[0] as Kase;
const runAt = (r: Report, i: number) => kase(r).runs[i] as Run;
const first = (entries: Entry[]) => entries[0] as Entry;

// edit returns the fixture report as JSON after a change to a copy of it.
function edit(change: (report: Report) => void): string {
  const report = JSON.parse(JSON.stringify(savedReport())) as Report;
  change(report);
  return JSON.stringify(report);
}

test("parseSavedReport reads a report a run wrote", () => {
  const report = parseSavedReport(JSON.stringify(savedReport()), names);
  assert.deepEqual(report.header, { model: "test-model", endpoint: "http://127.0.0.1:8080/v1/chat/completions", runs: 2, timeoutMs: 300_000, bodyExtra: undefined });
  assert.equal(report.stopped, undefined);
  assert.equal(report.cases.length, 1);
  assert.deepEqual(report.cases[0]?.rates, [{ name: "says-ok", passed: 2, runs: 2 }]);
  assert.deepEqual(report.cases[0]?.runs[1], {
    run: 2,
    outcome: "reply",
    failure: undefined,
    durationMs: 1200,
    contentChars: 9,
    reasoningChars: 0,
    finishReason: "stop",
    promptTokens: 100,
    completionTokens: 20,
    checks: [{ name: "says-ok", pass: true, reason: "passed" }],
    text: "Looks OK.",
  });
  const sparse = parseSavedReport(edit((r) => Object.assign(r, { bodyExtra: '{"x":1}', stopped: "could not reach", timeoutSeconds: 0.007 })), names);
  assert.deepEqual([sparse.header.bodyExtra, sparse.stopped, sparse.header.timeoutMs], ['{"x":1}', "could not reach", 7]);
});

// SR-2: anything a run would not have written is an error, and a case is
// named only by comparison with the cases evals/cases holds.
test("parseSavedReport refuses a report a run would not have written", () => {
  const big = "x".repeat((1 << 20) + 1);
  const cases: Array<[string, string]> = [
    ["{", "the report is not valid JSON"],
    ["[]", "the report must be a JSON object"],
    [edit((r) => (r.extra = 1)), 'the report: unknown field "extra"'],
    ['{"__proto__": {"polluted": true}, ' + JSON.stringify(savedReport()).slice(1), 'the report: unknown field "__proto__"'],
    [edit((r) => delete r.stopped), 'the report: no field "stopped"'],
    [edit((r) => (r.model = 7)), "model must be a string"],
    [edit((r) => (r.runsPerCase = 101)), "runsPerCase must be a whole number from 1 to 100"],
    [edit((r) => (r.timeoutSeconds = "300")), "timeoutSeconds must be a number above 0, at most 86400"],
    [edit((r) => (kase(r).name = "../lead-spec")), 'cases[0]: case "../lead-spec" is not one of the cases in evals/cases'],
    [edit((r) => (kase(r).name = "Review")), 'cases[0]: case "Review" is not one of the cases in evals/cases'],
    [edit((r) => (kase(r).name = "review/../lead-spec")), 'cases[0]: case "review/../lead-spec" is not one of the cases in evals/cases'],
    [edit((r) => r.cases.push(kase(r))), 'case "review" appears twice'],
    [edit((r) => r.cases.push(kase(r), kase(r))), "cases holds 3 entries, more than the 2 a run writes"],
    [edit((r) => (kase(r).owner = "x")), 'cases[0]: unknown field "owner"'],
    [edit((r) => (runAt(r, 1).outcome = "passed")), "cases[0] (review).runs[1]: outcome must be one of reply, failed, unreachable"],
    [edit((r) => (runAt(r, 1).durationMs = -1)), "cases[0] (review).runs[1].durationMs must be a whole number from 0 to 9007199254740991"],
    [edit((r) => (runAt(r, 1).promptTokens = "100")), "cases[0] (review).runs[1].promptTokens must be a number or null"],
    [edit((r) => (first(runAt(r, 1).checks).pass = "true")), "cases[0] (review).runs[1].checks[0].pass must be true or false"],
    [edit((r) => (runAt(r, 1).run = 3)), "cases[0] (review).runs[1]: run must be 2"],
    [edit((r) => (runAt(r, 1).failure = "timed out")), "cases[0] (review).runs[1]: a failure goes with every outcome but reply, and only with those"],
    [edit((r) => (runAt(r, 1).outcome = "failed")), "cases[0] (review).runs[1]: a failure goes with every outcome but reply, and only with those"],
    [edit((r) => (runAt(r, 1).text = big)), "cases[0] (review).runs[1].text is larger than 1048576 bytes, the harness's cap on a reply"],
    [edit((r) => delete runAt(r, 1).text), "cases[0] (review).runs[1]: no reply text, so the run cannot be re-scored"],
    [edit((r) => (runAt(r, 1).text = null)), "cases[0] (review).runs[1]: no reply text, so the run cannot be re-scored"],
    [edit((r) => kase(r).runs.push(savedRun(3) as Run)), "cases[0] (review).runs holds 3 entries, more than the 2 a run writes"],
    [edit((r) => (first(kase(r).checks).passed = 1)), 'cases[0] (review): the count for "says-ok" does not match its runs'],
    [edit((r) => (first(kase(r).checks).runs = 3)), 'cases[0] (review): the count for "says-ok" does not match its runs'],
    [edit((r) => kase(r).checks.push(first(kase(r).checks))), "cases[0] (review): a check is counted twice"],
    [edit((r) => (first(runAt(r, 0).checks).name = "other")), "cases[0] (review): run 1 was judged by other checks than the case counts"],
  ];
  for (const [source, message] of cases) {
    assert.throws(() => parseSavedReport(source, names), (error: unknown) => error instanceof ReportError && error.message === message, message);
  }
  assert.equal(({} as Record<string, unknown>)["polluted"], undefined);
});

test("parseSavedReport holds a case to the harness's most runs and checks", () => {
  const runs = Array.from({ length: 101 }, (_, i) => savedRun(i + 1));
  const many = edit((r) => Object.assign(r, { runsPerCase: 100 }, { cases: [{ ...kase(r), checks: [{ name: "says-ok", passed: 101, runs: 101 }], runs }] }));
  assert.throws(() => parseSavedReport(many, names), /runs holds 101 entries, more than the 100 a run writes/);
  const checks = Array.from({ length: 51 }, (_, i) => ({ name: `c${String(i)}`, passed: 0, runs: 2 }));
  assert.throws(() => parseSavedReport(edit((r) => (kase(r).checks = checks)), names), /checks holds 51 entries, more than the 50 a run writes/);
});

// The limits live once, in args.ts: a saved report holds the runs and the
// timeout a run's command line takes, at the edge and one step past it.
test("parseSavedReport takes the --runs and --timeout a run takes, and no more", () => {
  const minimal = ["--endpoint", "http://127.0.0.1:8080", "--model", "m"];
  const header = (runs: number, seconds: number) => parseSavedReport(edit((r) => Object.assign(r, { runsPerCase: runs, timeoutSeconds: seconds })), names).header;
  assert.equal(parseArgs([...minimal, "--runs", "100"]).runs, 100);
  assert.equal(header(100, 300).runs, 100);
  assert.throws(() => parseArgs([...minimal, "--runs", "101"]), /--runs must be a whole number from 1 to 100$/);
  assert.throws(() => header(101, 300), reportError("runsPerCase must be a whole number from 1 to 100"));
  assert.equal(parseArgs([...minimal, "--timeout", "86400"]).timeoutMs, 86_400_000);
  assert.equal(header(2, 86_400).timeoutMs, 86_400_000);
  assert.throws(() => parseArgs([...minimal, "--timeout", "86400.001"]), /at most 86400$/);
  assert.throws(() => header(2, 86_400.001), reportError("timeoutSeconds must be a number above 0, at most 86400"));
});

function reportError(message: string): (error: unknown) => boolean {
  return (error) => error instanceof ReportError && error.message === message;
}

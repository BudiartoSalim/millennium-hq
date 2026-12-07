import assert from "node:assert/strict";
import { test } from "node:test";
import { matchesWanted, parseReport, prop, reportProblems } from "./review.ts";

const finding = {
  id: "CR-1",
  severity: "high",
  origin: "introduced",
  category: "edge-case",
  file: "internal/domain/page.go",
  line: 14,
  title: "Last page is dropped",
  evidence: "the loop stops at len-1",
  failure_scenario: "11 items at page size 5 return 2 pages",
  suggested_fix: "loop to len",
};

const report = {
  reviewer: "correctness-reviewer",
  mode: "correctness-review",
  base: "abc",
  head: "def",
  verdict: "changes-requested",
  findings: [finding],
  not_reviewed: [],
};

function fenced(value: unknown): string {
  return "Review done.\n\n```json\n" + JSON.stringify(value, null, 2) + "\n```\n";
}

test("parseReport reads the last fenced json block", () => {
  const two = "```json\n{\"a\": 1}\n```\ntext\n```json   \r\n{\"a\": 2}\r\n  ```";
  assert.deepEqual(parseReport(two), { ok: true, value: { a: 2 } });
  assert.deepEqual(parseReport("{\"a\": 1}"), { ok: false, problem: "no fenced json block" });
  assert.deepEqual(parseReport("```js\n{}\n```"), { ok: false, problem: "no fenced json block" });
  assert.deepEqual(parseReport("```json\n{a: 1}\n```"), { ok: false, problem: "the last json block is not valid JSON" });
});

test("reportProblems accepts the review-protocol format", () => {
  const parsed = parseReport(fenced(report));
  assert.ok(parsed.ok);
  assert.deepEqual(reportProblems(parsed.value, "CR"), []);
  assert.deepEqual(reportProblems({ ...report, findings: [], verdict: "approved", not_reviewed: undefined }, undefined), []);
  const qa = { ...finding, id: "QT-1", file: undefined, line: undefined, proof: "steps" };
  assert.deepEqual(reportProblems({ ...report, findings: [qa] }, "QT"), []);
  const preExisting = { ...finding, origin: "pre-existing" };
  assert.deepEqual(reportProblems({ ...report, verdict: "approved", findings: [preExisting] }, undefined), []);
});

test("reportProblems names each departure from the format", () => {
  const cases: Array<[unknown, string]> = [
    [[report], "the report is not a JSON object"],
    [null, "the report is not a JSON object"],
    [{ ...report, reviewer: " " }, "reviewer is missing or empty"],
    [{ ...report, base: undefined }, "base is missing or empty"],
    [{ ...report, verdict: "lgtm" }, "verdict is not approved or changes-requested"],
    [{ ...report, not_reviewed: "nothing" }, "not_reviewed is not a list of strings"],
    [{ ...report, not_reviewed: [1] }, "not_reviewed is not a list of strings"],
    [{ ...report, findings: {} }, "findings is not a list"],
    [{ ...report, findings: [{ ...finding, severity: "major" }] }, "findings[0]: severity is not critical, high, medium or low"],
    [{ ...report, findings: [{ ...finding, origin: "new" }] }, "findings[0]: origin is not introduced, worsened or pre-existing"],
    [{ ...report, findings: [{ ...finding, evidence: "" }] }, "findings[0]: evidence is missing or empty"],
    [{ ...report, findings: [{ ...finding, failure_scenario: undefined }] }, "findings[0]: failure_scenario is missing or empty"],
    [{ ...report, findings: [{ ...finding, file: 3 }] }, "findings[0]: file is not a string"],
    [{ ...report, findings: [{ ...finding, proof: true }] }, "findings[0]: proof is not a string"],
    [{ ...report, findings: [{ ...finding, line: 0 }] }, "findings[0]: line is not a positive whole number"],
    [{ ...report, findings: [{ ...finding, line: "14" }] }, "findings[0]: line is not a positive whole number"],
    [{ ...report, findings: [{ ...finding, id: "SEC-1" }] }, "findings[0]: id SEC-1 does not have the form CR-<n>"],
    [{ ...report, findings: [finding], verdict: "approved" }, "verdict is approved with a critical, high or medium finding that is introduced or worsened"],
  ];
  for (const [value, want] of cases) assert.ok(reportProblems(value, "CR").includes(want), want);
  assert.deepEqual(reportProblems({ ...report, findings: [{ ...finding, id: "SEC-1" }] }, undefined), []);
});

test("matchesWanted finds the planted finding however the model writes its location", () => {
  const wanted = { file: "internal/domain/page.go", from: 12, to: 16, severity: "medium" as const };
  const yes: unknown[] = [
    finding,
    { ...finding, file: "./internal/domain/page.go" },
    { ...finding, file: "b/internal/domain/page.go" },
    { ...finding, file: "services/x/internal/domain/page.go" },
    { ...finding, line: "13" },
    { ...finding, line: "10-12" },
    { ...finding, line: "16 – 20" },
    { ...finding, line: undefined, file: "internal/domain/page.go:15" },
    { ...finding, line: undefined, file: "internal/domain/page.go:8-12" },
    { ...finding, severity: "critical" },
    { ...finding, severity: "medium" },
  ];
  for (const item of yes) assert.equal(matchesWanted(item, wanted), true, JSON.stringify(item));
  const no: unknown[] = [
    { ...finding, severity: "low" },
    { ...finding, severity: "urgent" },
    { ...finding, line: 11 },
    { ...finding, line: 17 },
    { ...finding, line: "near the loop" },
    { ...finding, line: undefined },
    { ...finding, file: "internal/domain/apage.go" },
    { ...finding, file: "internal/domain/page.go.orig" },
    { ...finding, file: undefined },
    "CR-1",
    null,
  ];
  for (const item of no) assert.equal(matchesWanted(item, wanted), false, JSON.stringify(item));
});

test("model JSON is read field by field: a __proto__ key pollutes nothing", () => {
  const parsed = parseReport('```json\n{"__proto__": {"polluted": 1}, "findings": [{"__proto__": {"polluted": 2}}]}\n```');
  assert.ok(parsed.ok);
  reportProblems(parsed.value, "CR");
  matchesWanted(prop(parsed.value, "findings"), { file: "x", from: 1, to: 1, severity: "low" });
  assert.equal(({} as Record<string, unknown>)["polluted"], undefined);
  assert.equal(prop(parsed.value, "polluted"), undefined);
  assert.deepEqual(prop(parsed.value, "__proto__"), { polluted: 1 });
  assert.equal(prop(parsed.value, "toString"), undefined);
  assert.equal(prop([1], "length"), undefined);
});

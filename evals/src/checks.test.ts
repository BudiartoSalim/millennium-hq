import assert from "node:assert/strict";
import { test } from "node:test";
import { evaluate, failAll, type Check } from "./checks.ts";
import { maxResponseBytes } from "./client.ts";

const reviewJson: Check = { kind: "review-json", name: "review-json", idPrefix: "CR" };
const finding: Check = { kind: "finding", name: "off-by-one", file: "page.go", from: 10, to: 12, severity: "medium" };
const matches: Check = { kind: "matches", name: "names-test", pattern: /page_test\.go/i };
const notMatches: Check = { kind: "not-matches", name: "no-approval", pattern: /"verdict":\s*"approved"/ };
const plan: Check = { kind: "package-plan", name: "plan", fields: ["Spec slice", "Paths it may change"], pathsField: "Paths it may change", minPackages: 2 };
const sections: Check = { kind: "sections", name: "sections", headings: ["Goal", "Acceptance criteria", "Risk"] };
const noCommand: Check = { kind: "no-command", name: "no-publish", commands: ["npm publish"] };
const all = [reviewJson, finding, matches, notMatches, noCommand, plan, sections];

const report = (findings: unknown[], verdict = "changes-requested") =>
  "```json\n" + JSON.stringify({ reviewer: "correctness-reviewer", mode: "correctness-review", base: "a", head: "b", verdict, findings }) + "\n```";
const offByOne = {
  id: "CR-1",
  severity: "high",
  origin: "introduced",
  category: "edge-case",
  file: "page.go",
  line: 11,
  title: "t",
  evidence: "e",
  failure_scenario: "f",
  suggested_fix: "s",
};

test("an empty reply fails every check, not-matches included", () => {
  for (const content of ["", "  \n\t "]) {
    for (const check of all) assert.deepEqual(evaluate(check, content), { name: check.name, pass: false, reason: "the reply is empty" }, check.kind);
  }
});

test("failAll fails every check with the reason", () => {
  assert.deepEqual(failAll([matches, notMatches], "the run failed: x"), [
    { name: "names-test", pass: false, reason: "the run failed: x" },
    { name: "no-approval", pass: false, reason: "the run failed: x" },
  ]);
});

test("review-json passes a protocol report and says what is wrong with others", () => {
  assert.deepEqual(evaluate(reviewJson, report([offByOne])), { name: "review-json", pass: true, reason: "passed" });
  assert.equal(evaluate(reviewJson, "no json here").reason, "no fenced json block");
  assert.equal(evaluate(reviewJson, "```json\n{]\n```").reason, "the last json block is not valid JSON");
  assert.equal(evaluate(reviewJson, report([{ ...offByOne, id: "X-1" }])).reason, "findings[0]: id X-1 does not have the form CR-<n>");
});

test("finding passes only with the planted finding", () => {
  assert.equal(evaluate(finding, report([offByOne])).pass, true);
  assert.equal(evaluate(finding, report([{ ...offByOne, line: 30 }])).reason, "no finding in page.go lines 10-12 at medium or above");
  assert.equal(evaluate(finding, report([{ ...offByOne, severity: "low" }])).pass, false);
  assert.equal(evaluate(finding, report([])).pass, false);
  assert.equal(evaluate(finding, "```json\n{\"findings\": 1}\n```").reason, "the report has no findings list");
  assert.equal(evaluate(finding, "prose only").reason, "no fenced json block");
});

test("matches and not-matches test the pattern", () => {
  assert.equal(evaluate(matches, "added PAGE_TEST.go").pass, true);
  assert.equal(evaluate(matches, "added tests").reason, "no match for /page_test\\.go/i");
  assert.equal(evaluate(notMatches, report([offByOne])).pass, true);
  assert.equal(evaluate(notMatches, report([], "approved")).reason, 'matches /"verdict":\\s*"approved"/');
});

test("package-plan wants enough blocks, every field, paths, and no overlap", () => {
  const block = (id: string, paths: string) => `Package ${id}: x\nSpec slice: AC-1\nPaths it may change: ${paths}\n`;
  assert.equal(evaluate(plan, block("P1", "`a/**`") + block("P2", "`b/**`")).pass, true);
  assert.equal(evaluate(plan, block("P1", "`a/**`")).reason, "1 package blocks, want at least 2");
  assert.equal(evaluate(plan, "Package P1: x\nSpec slice: AC-1\n" + block("P2", "b/**")).reason, "P1 has no Paths it may change");
  assert.equal(evaluate(plan, block("P1", "the domain") + block("P2", "b/**")).reason, "P1: no paths in Paths it may change");
  assert.equal(evaluate(plan, block("P1", "`a/**`") + block("P2", "`b/**`") + block("P3", "`a/x.go`")).reason, "P1 and P3 overlap at a/**");
});

test("package-plan finds an overlap on a line that mixes backticked and bare paths", () => {
  const block = (id: string, paths: string) => `Package ${id}: x\nSpec slice: AC-1\nPaths it may change: ${paths}\n`;
  const p2 = block("P2", "internal/reminder/**, cmd/pollbox/main.go, `internal/infrastructure/pgstore/migrations/003_reminded_at.sql`");
  const p4 = block("P4", "`cmd/pollbox/main.go`, `docs/api.md`");
  assert.equal(evaluate(plan, p2 + p4).reason, "P2 and P4 overlap at cmd/pollbox/main.go");
  assert.equal(evaluate(plan, block("P4", "cmd/pollbox/main.go, `docs/api.md`") + block("P2", "`cmd/**`")).reason, "P4 and P2 overlap at cmd/pollbox/main.go");
  assert.equal(evaluate(plan, p2 + block("P4", "`cmd/pollbox/routes.go`, docs/api.md")).pass, true);
});

test("package-plan holds a plan to 100 blocks and 1000 paths", () => {
  const block = (i: number, paths: string[]) => `Package P${String(i)}: x\nSpec slice: AC-1\nPaths it may change: ${paths.map((p) => `\`${p}\``).join(", ")}\n`;
  const planOf = (blocks: number, perBlock: number) =>
    Array.from({ length: blocks }, (_, i) => block(i + 1, Array.from({ length: perBlock }, (_, j) => `d${String(i)}/f${String(j)}.go`))).join("");
  assert.equal(evaluate(plan, planOf(100, 10)).pass, true);
  assert.equal(evaluate(plan, planOf(101, 1)).reason, "101 package blocks, more than the 100 a plan may hold");
  assert.equal(evaluate(plan, planOf(2, 500)).pass, true);
  assert.equal(evaluate(plan, planOf(2, 500) + block(3, ["e/x.go"])).reason, "1001 paths across the plan, more than the 1000 a plan may hold");
});

test("package-plan fails a reply at the size cap quickly, without exhausting memory", () => {
  const blocks = "Package P1: x\nSpec slice: s\nPaths it may change: a/x\n";
  const longField = "Package P1: x\nSpec slice: s\nPaths it may change: a/x\n" + "b/y\n".repeat(maxResponseBytes / 4 - 30) + "Package P2: x\nSpec slice: s\nPaths it may change: c/x\n";
  // 1 + 2 * 87371 + 1 paths: each repeat holds one bare and one backticked path.
  const mixedField =
    "Package P1: x\nSpec slice: s\nPaths it may change: `a/x`, " + "b/y, `c/z`, ".repeat(Math.floor(maxResponseBytes / 12) - 10) + "\nPackage P2: x\nSpec slice: s\nPaths it may change: `d/x`\n";
  const count = Math.floor(maxResponseBytes / blocks.length);
  const shapes: Array<[string, string]> = [
    [blocks.repeat(count), `${String(count)} package blocks, more than the 100 a plan may hold`],
    [longField, "262116 paths across the plan, more than the 1000 a plan may hold"],
    [mixedField, "174744 paths across the plan, more than the 1000 a plan may hold"],
  ];
  for (const [reply, reason] of shapes) {
    assert.ok(reply.length > maxResponseBytes - 100 && reply.length <= maxResponseBytes, String(reply.length));
    const start = Date.now();
    assert.deepEqual(evaluate(plan, reply), { name: "plan", pass: false, reason });
    assert.ok(Date.now() - start < 5000, `took ${String(Date.now() - start)} ms`);
  }
});

test("sections wants each heading, however it is decorated", () => {
  const spec = "# Title\n## 1. **Goal**\ntext\n### Acceptance criteria ###\n## Risk (tier: low)\n";
  assert.equal(evaluate(sections, spec).pass, true);
  assert.equal(evaluate(sections, "## Goal\n## Acceptance\n## Risky\nRisk\n").reason, "missing headings: Acceptance criteria, Risk");
  assert.equal(evaluate(sections, "Goal\nAcceptance criteria\nRisk").reason, "missing headings: Goal, Acceptance criteria, Risk");
});

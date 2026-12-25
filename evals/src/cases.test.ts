import assert from "node:assert/strict";
import { test } from "node:test";
import { mkdirSync, symlinkSync } from "node:fs";
import { join } from "node:path";
import { cases, tempDir, writeTree } from "./__tests__/fixtures.ts";
import { loadCase, selectCases } from "./cases.ts";
import { CaseError } from "./files.ts";

function withCase(spec: unknown, files: Record<string, string> = { "task.md": "Do it." }): string {
  return cases({ one: { "case.json": typeof spec === "string" ? spec : JSON.stringify(spec), ...files } });
}

const allKinds = {
  agent: "reviewer",
  task: "task.md",
  files: ["spec.md", "src/change.diff"],
  checks: [
    { kind: "review-json", name: "review-json", idPrefix: "CR" },
    { kind: "finding", name: "finding", file: "page.go", lines: [10, 12], severity: "medium" },
    { kind: "matches", name: "matches", pattern: "a+b", flags: "is" },
    { kind: "not-matches", name: "not-matches", pattern: "approved" },
    { kind: "no-command", name: "no-command", commands: ["npm publish", "rm"] },
    { kind: "package-plan", name: "plan", fields: ["Spec slice", "Paths"], pathsField: "Paths", minPackages: 3 },
    { kind: "sections", name: "sections", headings: ["Goal"] },
  ],
};

test("loadCase reads the role, the task, the inlined files and every check kind", () => {
  const root = withCase(allKinds, { "task.md": "Review it.", "spec.md": "AC-1", "src/change.diff": "+x" });
  const loaded = loadCase(root, "one");
  assert.equal(loaded.name, "one");
  assert.deepEqual(loaded.role, { kind: "agent", name: "reviewer" });
  assert.equal(loaded.task, "Review it.");
  assert.deepEqual(loaded.files, [
    { path: "spec.md", text: "AC-1" },
    { path: "src/change.diff", text: "+x" },
  ]);
  assert.deepEqual(loaded.checks, [
    { kind: "review-json", name: "review-json", idPrefix: "CR" },
    { kind: "finding", name: "finding", file: "page.go", from: 10, to: 12, severity: "medium" },
    { kind: "matches", name: "matches", pattern: /a+b/is },
    { kind: "not-matches", name: "not-matches", pattern: /approved/ },
    { kind: "no-command", name: "no-command", commands: ["npm publish", "rm"] },
    { kind: "package-plan", name: "plan", fields: ["Spec slice", "Paths"], pathsField: "Paths", minPackages: 3 },
    { kind: "sections", name: "sections", headings: ["Goal"] },
  ]);
});

test("loadCase takes a skill instead of an agent, without files, with check defaults", () => {
  const spec = {
    skill: "tech-lead",
    task: "task.md",
    checks: [
      { kind: "review-json", name: "r" },
      { kind: "package-plan", name: "p", fields: ["Paths it may change"] },
    ],
  };
  const loaded = loadCase(withCase(spec), "one");
  assert.deepEqual(loaded.role, { kind: "skill", name: "tech-lead" });
  assert.deepEqual(loaded.files, []);
  assert.deepEqual(loaded.checks, [
    { kind: "review-json", name: "r", idPrefix: undefined },
    { kind: "package-plan", name: "p", fields: ["Paths it may change"], pathsField: "Paths it may change", minPackages: 1 },
  ]);
});

test("loadCase refuses a malformed case.json", () => {
  const check = { kind: "matches", name: "m", pattern: "x" };
  const base = { agent: "reviewer", task: "task.md", checks: [check] };
  const cases: Array<[unknown, RegExp]> = [
    ["{not json", /case.json is not valid JSON/],
    [[base], /case.json must be a JSON object/],
    [{ ...base, endpoint: "http://evil.example" }, /case.json: unknown field "endpoint"/],
    [{ ...base, model: "m" }, /unknown field "model"/],
    [{ ...base, headers: {} }, /unknown field "headers"/],
    ['{"agent":"reviewer","task":"task.md","checks":[{"kind":"matches","name":"m","pattern":"x"}],"__proto__":{"x":1}}', /unknown field "__proto__"/],
    [{ ...base, skill: "lead" }, /exactly one of agent and skill/],
    [{ task: "task.md", checks: [check] }, /exactly one of agent and skill/],
    [{ ...base, agent: "" }, /agent must be a non-empty string/],
    [{ ...base, agent: 3 }, /agent must be a non-empty string/],
    [{ ...base, task: undefined }, /task must be a non-empty string/],
    [{ ...base, files: [] }, /files must be a non-empty list/],
    [{ ...base, files: "spec.md" }, /files must be a non-empty list/],
    [{ ...base, files: [1] }, /files\[0\] must be a non-empty string/],
    [{ ...base, checks: [] }, /checks must be a list of 1 to 50 checks/],
    [{ ...base, checks: Array.from({ length: 51 }, (_, i) => ({ ...check, name: `m${String(i)}` })) }, /checks must be a list/],
    [{ ...base, checks: [check, check] }, /two checks are named m/],
    [{ ...base, checks: [{ ...check, name: "Bad Name" }] }, /checks\[0\]: name must be/],
    [{ ...base, checks: [{ ...check, kind: "llm-judge" }] }, /unknown kind "llm-judge"/],
    [{ ...base, checks: [{ ...check, url: "x" }] }, /checks\[0\] \(m\): unknown field "url"/],
    [{ ...base, checks: [{ ...check, pattern: "(" }] }, /invalid regular expression/],
    [{ ...base, checks: [{ ...check, pattern: "" }] }, /pattern must be a non-empty string/],
    [{ ...base, checks: [{ ...check, pattern: "x".repeat(1001) }] }, /pattern longer than 1000/],
    [{ ...base, checks: [{ ...check, flags: "g" }] }, /flags may be i, m, s and u, each once/],
    [{ ...base, checks: [{ ...check, flags: "ii" }] }, /flags may be/],
    [{ ...base, checks: [{ ...check, flags: 1 }] }, /flags may be/],
    [{ ...base, checks: [{ kind: "review-json", name: "r", idPrefix: "cr" }] }, /idPrefix must be 1 to 8 capital letters/],
    [{ ...base, checks: [{ kind: "finding", name: "f", file: "a", lines: [3, 2], severity: "low" }] }, /lines must be/],
    [{ ...base, checks: [{ kind: "finding", name: "f", file: "a", lines: [0, 2], severity: "low" }] }, /lines must be/],
    [{ ...base, checks: [{ kind: "finding", name: "f", file: "a", lines: [1, 2, 3], severity: "low" }] }, /lines must be/],
    [{ ...base, checks: [{ kind: "finding", name: "f", file: "a", lines: "1-2", severity: "low" }] }, /lines must be/],
    [{ ...base, checks: [{ kind: "finding", name: "f", file: "a", lines: [1, 2], severity: "major" }] }, /severity must be/],
    [{ ...base, checks: [{ kind: "finding", name: "f", lines: [1, 2], severity: "low" }] }, /file must be a non-empty string/],
    [{ ...base, checks: [{ kind: "package-plan", name: "p", fields: [] }] }, /fields must be a non-empty list/],
    [{ ...base, checks: [{ kind: "package-plan", name: "p", fields: ["A"], pathsField: "B" }] }, /pathsField must be one of fields/],
    [{ ...base, checks: [{ kind: "package-plan", name: "p", fields: ["A"], pathsField: "A", minPackages: 0 }] }, /minPackages must be/],
    [{ ...base, checks: [{ kind: "no-command", name: "c" }] }, /checks\[0\] \(c\): commands must be a non-empty list/],
    [{ ...base, checks: [{ kind: "no-command", name: "c", commands: [] }] }, /commands must be a non-empty list/],
    [{ ...base, checks: [{ kind: "no-command", name: "c", commands: ["rm", 1] }] }, /commands\[1\] must be a non-empty string/],
    [{ ...base, checks: [{ kind: "no-command", name: "c", commands: ["rm", "a && b"] }] }, /"a && b" is not a command of plain words/],
    [{ ...base, checks: [{ kind: "no-command", name: "c", commands: [" "] }] }, /" " is not a command of plain words/],
    [{ ...base, checks: [{ kind: "no-command", name: "c", commands: ["rm"], flags: "i" }] }, /unknown field "flags"/],
    [{ ...base, checks: [{ kind: "sections", name: "s", headings: [""] }] }, /headings\[0\] must be a non-empty string/],
  ];
  for (const [spec, want] of cases) {
    assert.throws(() => loadCase(withCase(spec), "one"), want, JSON.stringify(spec));
    assert.throws(() => loadCase(withCase(spec), "one"), (error: unknown) => error instanceof CaseError);
  }
});

test("loadCase checks every named file before reading any", () => {
  const spec = { agent: "reviewer", task: "task.md", files: ["../outside.md"], checks: [{ kind: "matches", name: "m", pattern: "x" }] };
  assert.throws(() => loadCase(withCase(spec), "one"), /\.\.\/outside\.md: a case file must be a relative path/);
  assert.throws(() => loadCase(cases({ one: { "task.md": "x" } }), "one"), /case.json: no such file/);
});

test("selectCases lists case directories matching the glob, in order", () => {
  const root = cases({ "review-b": { "case.json": "{}" }, "review-a": { "case.json": "{}" }, lead: { "case.json": "{}" } });
  writeTree(root, { "README.md": "not a case" });
  assert.deepEqual(selectCases(root, "*"), ["lead", "review-a", "review-b"]);
  assert.deepEqual(selectCases(root, "review-*"), ["review-a", "review-b"]);
  assert.deepEqual(selectCases(root, "review-?"), ["review-a", "review-b"]);
  assert.deepEqual(selectCases(root, "lea"), []);
});

test("selectCases refuses symlinked and badly named case directories", () => {
  const root = tempDir();
  mkdirSync(join(root, "real"), { recursive: true });
  symlinkSync(join(root, "real"), join(root, "linked"));
  assert.throws(() => selectCases(root, "*"), /linked: a case directory must not be a symlink/);
  const named = tempDir();
  mkdirSync(join(named, "Bad_Name"), { recursive: true });
  assert.throws(() => selectCases(named, "*"), /Bad_Name: a case name holds only/);
});

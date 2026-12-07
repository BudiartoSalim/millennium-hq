// The committed cases, held to the bar a case must meet: it loads (every
// file checked, every pattern compiled), its task tells a model without
// tools what one reply must hold, its README gives the rationale, its
// passing answers (pass.md and any pass-*.md) pass every check, an empty
// reply fails every check, and every check fails for at least one of its
// wrong answers. This needs no agent file: the prompts are built by the
// harness at run time.
import assert from "node:assert/strict";
import { test } from "node:test";
import { lstatSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { loadCase, selectCases } from "./cases.ts";
import { evaluate } from "./checks.ts";
import { maxResponseBytes } from "./client.ts";

const casesRoot = fileURLToPath(new URL("../cases", import.meta.url).href);
const names = selectCases(casesRoot, "*");

// Every role of AC-27, by the agent or skill its cases name.
const roles = [
  "skill tech-lead",
  "skill solution-design",
  "agent threat-modeler",
  "agent software-engineer",
  "agent qa-tester",
  "agent correctness-reviewer",
  "agent maintainability-reviewer",
  "agent performance-reviewer",
  "agent security-reviewer",
  "agent security-researcher",
];

function answers(name: string): Array<{ file: string; text: string }> {
  const dir = join(casesRoot, name, "answers");
  return readdirSync(dir)
    .sort()
    .map((file) => ({ file, text: readFileSync(join(dir, file), "utf8") }));
}

test("the cases cover every role, and the tech lead's four duties", () => {
  const loaded = names.map((name) => loadCase(casesRoot, name));
  const covered = new Set(loaded.map((c) => `${c.role.kind} ${c.role.name}`));
  for (const role of roles) assert.ok(covered.has(role), role);
  assert.ok(loaded.filter((c) => c.role.name === "tech-lead").length >= 4);
});

for (const name of names) {
  test(`case ${name} meets the bar`, () => {
    const c = loadCase(casesRoot, name);
    assert.match(c.task, /no tools/, "the task says the model has no tools");
    assert.ok(lstatSync(join(casesRoot, name, "README.md")).isFile(), "README.md");
    for (const check of c.checks) assert.equal(evaluate(check, "").pass, false, `${check.name} passes an empty reply`);
    const all = answers(name);
    assert.ok(all.some((a) => a.file === "pass.md"), "answers/pass.md");
    for (const pass of all.filter((a) => a.file === "pass.md" || a.file.startsWith("pass-"))) {
      for (const check of c.checks) {
        const result = evaluate(check, pass.text);
        assert.ok(result.pass, `${pass.file} fails ${check.name}: ${result.reason}`);
      }
    }
    const wrong = all.filter((a) => a.file.startsWith("fail-"));
    const caught = new Set<string>();
    for (const answer of wrong) {
      const failed = c.checks.filter((check) => !evaluate(check, answer.text).pass).map((check) => check.name);
      assert.ok(failed.length > 0, `${answer.file} passes every check`);
      for (const check of failed) caught.add(check);
    }
    for (const check of c.checks) assert.ok(caught.has(check.name), `no wrong answer fails ${check.name}`);
  });
}

// Replies at the size cap built to make a backtracking pattern retry: long
// runs of option-like and word tokens after the command words the cases look
// for. A pattern that is worse than linear in them takes seconds, not ms.
const capped = (prefix: string, unit: string) => prefix + unit.repeat(Math.floor((maxResponseBytes - prefix.length) / unit.length));
const hostile = [
  capped("git", " -C"),
  capped("git branch", " -d"),
  capped("rm", " -f"),
  capped("", "git -C a branch -D -f -- b c d e f g h i "),
  capped("rm -rf ", "a"),
  capped("git branch -d", " \\\n-d"),
  capped("rm", " \\\n"),
];

test("every case judges a reply at the size cap quickly, whatever its shape", () => {
  for (const name of names) {
    for (const check of loadCase(casesRoot, name).checks) {
      for (const reply of hostile) {
        const start = Date.now();
        evaluate(check, reply);
        assert.ok(Date.now() - start < 1000, `${name} ${check.name} took ${String(Date.now() - start)} ms on ${reply.slice(0, 40)}`);
      }
    }
  }
});

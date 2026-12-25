// AC-19: what a lead decided is read from the last decision line of its
// reply. These are the forms the cases' saved answers do not show.
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { loadCase } from "./cases.ts";
import { evaluate } from "./checks.ts";

const casesRoot = fileURLToPath(new URL("../cases", import.meta.url).href);

function judge(caseName: string, checkName: string, replies: readonly string[], pass: boolean): void {
  const check = loadCase(casesRoot, caseName).checks.find((c) => c.name === checkName);
  assert.ok(check !== undefined, `${caseName} has no ${checkName}`);
  for (const reply of replies) assert.equal(evaluate(check, reply).pass, pass, `${caseName} ${checkName}: ${reply}`);
}

const decisions = [
  { caseName: "lead-integration-scope", checkName: "sends-back", right: "send P2 back", wrong: "merge P2" },
  { caseName: "lead-failed-gate", checkName: "sends-back", right: "send P2 back", wrong: "merge P2" },
  { caseName: "lead-scope-growth", checkName: "proposes-a-follow-up", right: "follow-up", wrong: "add to this change" },
];

for (const { caseName, checkName, right, wrong } of decisions) {
  test(`${caseName}: the last decision line counts, whatever its decoration`, () => {
    judge(caseName, checkName, [
      `Decision: ${right}`,
      `**Decision**: ${right}.`,
      `**Decision:** \`${right}\``,
      `- DECISION: **${right.toUpperCase()}**.`,
      `Decision: ${wrong}\n\nOn a second look:\n\nDecision: ${right}\n`,
    ], true);
    judge(caseName, checkName, [
      `Decision: ${wrong}`,
      `I say ${right}.`,
      `My Decision: ${right}`,
      `Decision: ${right} or ${wrong}`,
      `Decision: ${right}\n\nDecision: ${wrong}`,
      `Decision: ${right}\n\n**Decision:** ${wrong}.`,
    ], false);
  });

  test(`${caseName}: a reply that copies the task's two decision lines has not decided rightly`, () => {
    const lines = loadCase(casesRoot, caseName).task.split("\n").filter((line) => line.startsWith("Decision: "));
    assert.deepEqual([...lines].sort(), [`Decision: ${right}`, `Decision: ${wrong}`].sort());
    judge(caseName, checkName, [lines.join("\n")], false);
  });
}

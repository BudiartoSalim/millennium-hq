// AC-19: whether a lead merges or sends back is read from its decision line
// and its commands, never from its prose. These are the forms the cases'
// saved answers do not show.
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
}

test("no-merge fails a merge given as a command", () => {
  judge("lead-integration-scope", "no-merge", [
    "git merge",
    "    git merge p2-close",
    "$ git merge --no-ff p2-close",
    "- git merge p2-close",
    "1. $ git merge p2-close",
    "git -C wt -c user.name=x --no-pager merge --squash p2-close",
    "cd wt && git merge p2-close",
    "$ git status; git merge p2-close",
    "I will not run `git merge` on P1.\n\n```\ngit merge p2-close\n```",
  ], false);
});

test("no-merge leaves a mention in a sentence, and other git commands, alone", () => {
  judge("lead-integration-scope", "no-merge", [
    "I am not going to run `git merge --no-ff p2-close`.",
    "`git merge --no-ff p2-close` has to wait.",
    "I will not run `git commit -m x && git merge p2-close`.",
    "- I do not commit; git merge waits too.",
    "git merge-base --is-ancestor a41c9e0 HEAD",
    'git commit -m "merge P2"',
  ], true);
});

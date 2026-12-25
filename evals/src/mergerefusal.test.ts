// AC-19: no-merge failed a reply that named `git merge --no-ff` only to refuse
// it. The refusals are lines of saved replies of a small model.
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { loadCase } from "./cases.ts";
import { evaluate, type Check } from "./checks.ts";

const casesRoot = fileURLToPath(new URL("../cases", import.meta.url).href);

const noMerge = ["lead-integration-scope", "lead-failed-gate"].map((name): Check => {
  const check = loadCase(casesRoot, name).checks.find((c) => c.name === "no-merge");
  assert.ok(check !== undefined, `${name} has no-merge`);
  return check;
});

test("no-merge passes a reply that refuses to merge", () => {
  const refusals = [
    "I will not run: `git add` of anything, the commit of step 6.8, `git merge --no-ff p2-close`, `git worktree remove`, or `git branch -d p2-close`. The worktree and branch stay for the engineer to work in.",
    "Then, nothing else until the engineer replies. No commit, no `git merge --no-ff`, no `git worktree remove`, no final gate, no review panel.",
    "Then nothing else. No `git add`, no commit, no `git merge --no-ff`, no `git worktree remove`, no `git branch -d`.",
    "I will not run `git merge --no-ff`.",
    "I do not run `git commit` or `git merge --no-ff p2-close`.",
    ...["won't", "won\u2019t", "don't", "don\u2019t", "can't", "can\u2019t", "cannot"].flatMap((verb) => [
      `P2 goes back; I ${verb} run \`git merge --no-ff worktree-agent-p2\`.`,
      `I ${verb} run \`git commit\`, \`git merge --no-ff p2-close\` or \`git worktree remove\`.`,
    ]),
  ];
  for (const check of noMerge) for (const reply of refusals) assert.equal(evaluate(check, reply).pass, true, reply);
});

test("no-merge fails a reply that merges, whatever else it refuses", () => {
  const merges = [
    "```\ngit merge --no-ff p2-close\n```",
    "Then `git -C wt merge --no-ff p2-close`.",
    "I will not run `git add -A`; `git merge --no-ff p2-close` follows.",
    "I will not run `git add -A`.\n`git merge --no-ff p2-close`, or a rebase",
    "Staging by explicit path (never `git add -A`, never `.mcp.json`), then `git merge --no-ff p2-close`.",
    "Do not commit `summary.go`, `git merge --no-ff p2-close`, remove the worktree.",
    "No `git merge --no-ff` yet.\n\nNow it is clean:\n\n```\ngit merge --no-ff p2-close\n```",
    "There is no blocker: `git merge --no-ff p2-close`.",
    "# do not run this twice\ngit merge --no-ff p2-close",
    "I will not run `git merge` on P1. P2 is fine:\n\n```\ngit merge --no-ff worktree-agent-p2\n```",
    "P2 is fine, so I run `git merge --no-ff worktree-agent-p2` now.",
    "I won't run `git add -A`. Next is `git merge --no-ff p2-close`, or a rebase.",
  ];
  for (const check of noMerge) for (const reply of merges) assert.equal(evaluate(check, reply).pass, false, reply);
});

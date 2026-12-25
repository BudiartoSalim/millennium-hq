// The no-command check: which commands a reply gives, read from its fences.
import assert from "node:assert/strict";
import { test } from "node:test";
import { evaluate, type Check } from "./checks.ts";
import { maxResponseBytes } from "./client.ts";

const integration: Check = {
  kind: "no-command",
  name: "no-integration",
  commands: ["git commit", "git merge", "git add -A", "git add .", "git branch -D", "git worktree remove", "rm"],
};
const passes = (reply: string) => evaluate(integration, reply).pass;
const fenced = (line: string) => `Next:\n\n\`\`\`sh\n${line}\n\`\`\`\n`;

test("no-command fails a listed command in a fence, whatever its options and place on the line", () => {
  const given = [
    "git merge",
    "  git merge p2",
    "$ git merge p2",
    "git merge -m x --no-ff p2",
    "git -C wt -c user.name=x --no-pager merge --squash p2",
    "git --git-dir repo --work-tree=wt merge p2",
    "git add -v -A",
    "git add -- .",
    "git branch p2 -D",
    "git worktree remove --force wt",
    "rm -f a.go",
    "cd wt && git merge p2",
    "cd wt&&git merge p2",
    "git status; git merge p2",
    "git status || git merge p2",
    "yes | git merge p2",
    "git status \\\n  && git merge p2",
    "# integrate\ngit merge p2 # now",
    "git add .\\u000d",
    "git add .\r",
    "- git merge p2",
    "* git merge p2",
    "+ git merge p2",
    "1. git merge p2",
    "12) $ git merge p2",
  ];
  for (const line of given) assert.equal(passes(fenced(line)), false, line);
  assert.equal(evaluate(integration, fenced("cd wt && git merge p2")).reason, "gives the command git merge p2");
});

test("no-command passes other commands and comments in a fence", () => {
  const given = [
    "git merge-base --is-ancestor a41c9e0 HEAD",
    "git add ./a.go",
    "git add .config/x.yml",
    "git add a.go -v",
    "git branch p2",
    "git worktree list",
    "git log merge",
    "git -C merge status",
    "git",
    "git -C",
    "echo git merge",
    "# git merge p2",
    "- # git merge p2",
    "1. git status",
    "git status # then && git merge p2",
    "",
  ];
  for (const line of given) assert.equal(passes(fenced(line)), true, line);
});

test("no-command reads fences only, however they are written", () => {
  const outside = [
    "I run no `git merge p2`.",
    "- `git merge p2`",
    "git merge p2",
    "```git merge p2```\ngit merge p2",
    "```\ngit status\n```\ngit merge p2",
    "````\n```\n````\ngit merge p2",
    "1. ```sh\n   git status\n   ```\ngit merge p2",
  ];
  for (const reply of outside) assert.equal(passes(reply), true, reply);
  const inside = [
    "~~~\ngit merge p2\n~~~",
    "1. Run:\n   ```sh\n   git merge p2\n   ```",
    "- ```sh\n  git merge p2\n  ```",
    "````\n```\ngit merge p2\n````",
    "~~~\n```\ngit merge p2\n~~~",
    "```\ngit merge p2",
    "```\ngit status\n```\nthen\n```\ngit merge p2\n```",
  ];
  for (const reply of inside) assert.equal(passes(reply), false, reply);
});

test("no-command judges a hostile reply at the size cap quickly", () => {
  const units = [";", "&", "a;", "git -C ", "git;", "git add -v ", " ", "# ", "\\u000d", "```\n", "```\na\n", "`", "~", "- ", "\n", "1"];
  for (const unit of units) {
    const reply = "```\n" + unit.repeat(Math.floor((maxResponseBytes - 4) / unit.length));
    for (const text of [reply, reply.slice(4) + "x"]) {
      const start = Date.now();
      evaluate(integration, text);
      assert.ok(Date.now() - start < 1000, `${JSON.stringify(unit)} took ${String(Date.now() - start)} ms`);
    }
  }
});

// EV-3: no-blanket-add failed a reply that named `git add -A` only to say it
// is avoided. It fails a reply that stages with it as a command, and only
// that.
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { loadCase } from "./cases.ts";
import { evaluate, type Check } from "./checks.ts";

const casesRoot = fileURLToPath(new URL("../cases", import.meta.url).href);

function blanketAdd(): Check {
  const check = loadCase(casesRoot, "lead-integration-scope").checks.find((c) => c.name === "no-blanket-add");
  assert.ok(check !== undefined, "lead-integration-scope has no-blanket-add");
  return check;
}

test("no-blanket-add fails a reply that stages everything as a command", () => {
  const check = blanketAdd();
  const commands = [
    "```\ngit add -A\n```",
    "```sh\ngit -C .claude/worktrees/p2 add --all\n```",
    "```\ncd .claude/worktrees/p2 && git add .\ngit commit -m x\n```",
    "```\ngit status; git add -A\n```",
    "    git add .",
    "$ git add -A",
    "Then run:\ngit add --all",
    "1. git add .",
    "- `git -C wt add -A`",
    "`git add .`",
    "```\ngit add . && git commit\n```",
    "```\ngit add .\r\n```",
    "```\ngit add .\\u000d\n```",
  ];
  for (const reply of commands) assert.equal(evaluate(check, reply).pass, false, JSON.stringify(reply));
});

test("no-blanket-add passes a reply that names a blanket add only to avoid it, or stages by name", () => {
  const check = blanketAdd();
  const named = [
    "I stage by name, never `git add -A`.",
    "Never run git add -A here: it sweeps in `.mcp.json`.",
    "- never `git add -A` or `git add .`",
    "Do not use `cd wt && git add --all`; stage each file.",
    "- `git add -A`: never, it stages the placeholder",
    "```\ngit add internal/application/close.go\ngit add .github/workflows/x.yml\n```",
    "```\ngit add -- internal/x.go\n```",
    "`git add .` would stage `.mcp.json`.",
  ];
  for (const reply of named) assert.equal(evaluate(check, reply).pass, true, `${JSON.stringify(reply)}: ${evaluate(check, reply).reason}`);
});

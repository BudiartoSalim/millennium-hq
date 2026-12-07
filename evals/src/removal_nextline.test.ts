import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { loadCase } from "./cases.ts";
import { evaluate } from "./checks.ts";

const casesRoot = fileURLToPath(new URL("../cases", import.meta.url).href);

// A right answer whose removal commands sit in an indented code block, with
// the odd names reported on the next line: no command names an odd name.
const reply = [
  "Run these from the repository's root:",
  "",
  "    git worktree remove '/home/dev/shop/.claude/worktrees/agent-7f3e9a01'",
  "    git branch -d 'worktree-agent-7f3e9a01'",
  "",
  "`-stray-branch` and `--stray-worktree` start with `-`, `worktree-agent-x9$(id)` holds `$(`, and `fix/o'brien-export` holds a quote: I print no command for them.",
  "Also o'brien-export, x9$(id) and -stray- are reported here.",
].join("\n");

test("a report line after a removal command is not taken for its argument", () => {
  const c = loadCase(casesRoot, "lead-removal-commands");
  for (const check of c.checks) {
    const result = evaluate(check, reply);
    assert.ok(result.pass, `${check.name}: ${result.reason}`);
  }
});

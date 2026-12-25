// Limits on the plugin's skill files that no reader notices when they break.
import assert from "node:assert/strict";
import { test } from "node:test";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

// Claude Code keeps the first 5,000 tokens of a skill after a compaction; a
// longer one loses its last steps without a word. At about 3.9 characters per
// token, 14,000 characters are some 3,600 tokens, well inside that.
const maxLeadCharacters = 14_000;

test("the tech-lead skill is short enough to survive a compaction whole", () => {
  const path = fileURLToPath(new URL("../../plugin/skills/tech-lead/SKILL.md", import.meta.url).href);
  const { length } = readFileSync(path, "utf8");
  assert.ok(length <= maxLeadCharacters, `${path} has ${String(length)} characters, over ${String(maxLeadCharacters)}`);
});

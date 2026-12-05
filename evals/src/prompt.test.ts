import assert from "node:assert/strict";
import { test } from "node:test";
import { cpSync, readdirSync, readFileSync, symlinkSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
// pi's own prompt builder, the one agentPrompt must match: read only, never
// changed from here.
import { parseAgent, systemPrompt } from "../../pi/src/agents.ts";
import { plugin, pluginFiles, tempDir, writeTree } from "./__tests__/fixtures.ts";
import { agentPrompt, PromptError, promptRoot, skillPrompt } from "./prompt.ts";

test("agentPrompt is the agent's body and its skills in pi's skill form, under a fixed root", () => {
  const want = [
    "You are the reviewer.",
    "",
    '<skill name="protocol" location="plugin/skills/protocol/SKILL.md">',
    "References are relative to plugin/skills/protocol.",
    "",
    "# Protocol",
    "",
    "Report in JSON.",
    "</skill>",
    "",
    '<skill name="checklist" location="plugin/skills/checklist/SKILL.md">',
    "References are relative to plugin/skills/checklist.",
    "",
    "# Checklist",
    "",
    "- one",
    "</skill>",
  ].join("\n");
  assert.equal(agentPrompt(plugin(), "reviewer"), want);
});

test("the prompt is the same from any checkout and names no path of the machine", () => {
  const first = plugin();
  const second = writeTree(join(tempDir(), "deeper", "checkout", "plugin"), pluginFiles);
  const a = agentPrompt(first, "reviewer");
  const b = agentPrompt(second, "reviewer");
  assert.equal(a, b);
  for (const path of [homedir(), process.cwd(), first, second]) assert.ok(!a.includes(path), path);
  assert.doesNotMatch(a, /location="\//);
});

test("skillPrompt is one skill, with the task pointed at the user message", () => {
  assert.equal(
    skillPrompt(plugin(), "lead"),
    '<skill name="lead" location="plugin/skills/lead/SKILL.md">\nReferences are relative to plugin/skills/lead.\n\n# Lead\n\nYou lead this change: the task in the user\'s message\n</skill>',
  );
});

test("agent and skill names are checked before any file is read", () => {
  const root = plugin();
  const names = ["../agents/reviewer", "reviewer/../reviewer", "/etc/passwd", "Reviewer", "-reviewer", "1reviewer", "review er", "", "reviewer.md"];
  for (const name of names) {
    assert.throws(() => agentPrompt(root, name), /a name holds only lower-case letters/, name);
    assert.throws(() => skillPrompt(root, name), /a name holds only lower-case letters/, name);
  }
});

test("a missing or unusable agent or skill is a PromptError", () => {
  const root = plugin({
    ...pluginFiles,
    "agents/lost.md": "---\nname: lost\nskills:\n  - millennium:nowhere\n---\nbody\n",
    "agents/traversal.md": "---\nname: traversal\nskills:\n  - millennium:../../etc\n---\nbody\n",
    "agents/flat.md": "---\nname: flat\nskills: protocol\n---\nbody\n",
    "agents/other.md": "---\nname: someone-else\n---\nbody\n",
    "agents/bare.md": "no frontmatter\n",
    "agents/odd.md": "---\nname: odd\n  - stray\n---\nbody\n",
    "agents/big.md": "---\nname: big\n---\n" + "x".repeat(128 * 1024),
  });
  symlinkSync(join(root, "agents", "reviewer.md"), join(root, "agents", "linked.md"));
  const cases: Array<[string, RegExp]> = [
    ["threat-modeler", /agent threat-modeler: no file plugin\/agents\/threat-modeler.md/],
    ["lost", /skill nowhere: no file plugin\/skills\/nowhere\/SKILL.md/],
    ["traversal", /skill "\.\.\/\.\.\/etc": a name holds only/],
    ["flat", /agent flat: skills must be a list/],
    ["other", /agent other: its frontmatter names "someone-else"/],
    ["bare", /agent bare: the definition has no frontmatter/],
    ["odd", /agent odd: unexpected frontmatter line "  - stray"/],
    ["big", /larger than 131072 bytes/],
    ["linked", /plugin\/agents\/linked.md is not a regular file/],
  ];
  for (const [name, want] of cases) {
    assert.throws(() => agentPrompt(root, name), want, name);
    assert.throws(() => agentPrompt(root, name), (error: unknown) => error instanceof PromptError, name);
  }
  assert.throws(() => skillPrompt(root, "missing"), /skill missing: no file plugin\/skills\/missing\/SKILL.md/);
});

test("the repository's own agents assemble without machine paths", () => {
  const real = fileURLToPath(new URL("../../plugin", import.meta.url).href);
  const copy = join(tempDir(), "plugin");
  cpSync(real, copy, { recursive: true });
  const prompt = agentPrompt(real, "correctness-reviewer");
  assert.equal(prompt, agentPrompt(copy, "correctness-reviewer"));
  assert.match(prompt, /\n\n<skill name="review-protocol" location="plugin\/skills\/review-protocol\/SKILL\.md">\nReferences are relative to plugin\/skills\/review-protocol\.\n\n/);
  assert.ok(!prompt.includes(real));
});

test("agentPrompt is pi's systemPrompt with the plugin root written as plugin/, for every agent", () => {
  const real = fileURLToPath(new URL("../../plugin", import.meta.url).href);
  for (const root of [real, plugin()]) {
    const agents = readdirSync(join(root, "agents")).filter((file) => file.endsWith(".md"));
    assert.ok(agents.length > 0, root);
    for (const file of agents) {
      const pi = systemPrompt(root, parseAgent(readFileSync(join(root, "agents", file), "utf8")));
      assert.ok(pi.includes(`location="${root}/skills/`), file);
      assert.equal(agentPrompt(root, file.slice(0, -".md".length)), pi.replaceAll(root, promptRoot), file);
    }
  }
});

test("a symlinked agents or skill directory that leads outside the plugin is refused", () => {
  const outside = writeTree(tempDir(), { "reviewer.md": pluginFiles["agents/reviewer.md"] ?? "", "SKILL.md": "# Outside\n" });
  const skillLinked = plugin({ ...pluginFiles, "agents/stray.md": "---\nname: stray\nskills:\n  - outside\n---\nbody\n" });
  symlinkSync(outside, join(skillLinked, "skills", "outside"));
  assert.throws(() => agentPrompt(skillLinked, "stray"), /skill outside: plugin\/skills\/outside\/SKILL\.md resolves outside the plugin/);
  assert.throws(() => skillPrompt(skillLinked, "outside"), (error: unknown) => error instanceof PromptError && /resolves outside the plugin/.test(error.message));

  const agentsLinked = plugin({ "skills/protocol/SKILL.md": "# P\n", "skills/checklist/SKILL.md": "# C\n" });
  symlinkSync(outside, join(agentsLinked, "agents"));
  assert.throws(() => agentPrompt(agentsLinked, "reviewer"), /agent reviewer: plugin\/agents\/reviewer\.md resolves outside the plugin/);
});

test("symlinks that stay inside the plugin, and a plugin root reached through one, still work", () => {
  const root = plugin();
  symlinkSync(join(root, "skills", "lead"), join(root, "skills", "alias"));
  assert.match(skillPrompt(root, "alias"), /^<skill name="alias" location="plugin\/skills\/alias\/SKILL\.md">\n[\s\S]*# Lead/);
  const link = join(tempDir(), "linked-plugin");
  symlinkSync(root, link);
  assert.equal(agentPrompt(link, "reviewer"), agentPrompt(root, "reviewer"));
});

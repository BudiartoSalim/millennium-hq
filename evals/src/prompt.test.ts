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
    ["traversal", /agent traversal: skill "millennium:\.\.\/\.\.\/etc": a name holds only/],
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
  assert.throws(() => agentPrompt(skillLinked, "stray"), /skill outside: plugin\/skills\/outside\/SKILL\.md resolves outside plugin\/skills$/);
  assert.throws(() => skillPrompt(skillLinked, "outside"), (error: unknown) => error instanceof PromptError && /resolves outside plugin\/skills$/.test(error.message));

  const agentsLinked = plugin({ "skills/protocol/SKILL.md": "# P\n", "skills/checklist/SKILL.md": "# C\n" });
  symlinkSync(outside, join(agentsLinked, "agents"));
  assert.throws(() => agentPrompt(agentsLinked, "reviewer"), /agent reviewer: plugin\/agents\/reviewer\.md resolves outside plugin\/agents$/);
});

test("symlinks that stay inside the plugin, and a plugin root reached through one, still work", () => {
  const root = plugin();
  symlinkSync(join(root, "skills", "lead"), join(root, "skills", "alias"));
  assert.match(skillPrompt(root, "alias"), /^<skill name="alias" location="plugin\/skills\/alias\/SKILL\.md">\n[\s\S]*# Lead/);
  const link = join(tempDir(), "linked-plugin");
  symlinkSync(root, link);
  assert.equal(agentPrompt(link, "reviewer"), agentPrompt(root, "reviewer"));
});

// lister writes a plugin whose agent lister preloads the skills listed, plus
// the files given, and returns its root and the agent's text for pi's parser.
// Each item gets a trailing space, which the frontmatter parser trims, as in
// pi's agents.test.ts: that is how an empty name reaches the list.
function lister(listed: string[], files: Record<string, string> = {}): { root: string; definition: string } {
  const definition = `---\nname: lister\nskills:\n${listed.map((skill) => `  - ${skill} \n`).join("")}---\nbody\n`;
  return { root: plugin({ ...files, "agents/lister.md": definition }), definition };
}

// SR-34: the names pi's agents.test.ts refuses, fed to pi's parser and to
// agentPrompt. Folders exist for the names a looser check would reach
// (another prefix, a doubled prefix, 65 characters), so the refusal comes
// from the name, not from a missing file.
test("a listed skill name pi refuses is refused, naming the agent and the escaped name", () => {
  const long = "a".repeat(65);
  const files = { "skills/x/SKILL.md": "# X\n", "skills/foo/SKILL.md": "# Foo\n", [`skills/${long}/SKILL.md`]: "# Long\n" };
  const names = ["../x", "..\\x", "/abs", "a/b", "A", 'x"><y', "millennium:../x", "other:foo", "", "millennium:", long, `millennium:${long}`, "millennium:millennium:x", "1x", "-x", "x_y", "x.y"];
  for (const listed of names) {
    const { root, definition } = lister([listed], files);
    assert.throws(() => parseAgent(definition), /a skill name holds only/, `pi: ${JSON.stringify(listed)}`);
    const want = `agent lister: skill ${JSON.stringify(listed)}: a name holds only lower-case letters, digits and '-', starts with a letter and has at most 64 characters, after an optional millennium: prefix`;
    assert.throws(() => agentPrompt(root, "lister"), (error: unknown) => error instanceof PromptError && error.message === want, JSON.stringify(listed));
  }
});

test("a plain skill name of up to 64 characters, with or without the millennium: prefix, is loaded as pi loads it", () => {
  const longest = `a${"-0".repeat(31)}b`;
  assert.equal(longest.length, 64);
  const { root, definition } = lister([longest, "millennium:x-2"], { [`skills/${longest}/SKILL.md`]: "# Longest\n", "skills/x-2/SKILL.md": "---\nname: x-2\n---\n# X2\n" });
  const prompt = agentPrompt(root, "lister");
  assert.ok(prompt.includes(`<skill name="${longest}" location="plugin/skills/${longest}/SKILL.md">\nReferences are relative to plugin/skills/${longest}.\n\n# Longest\n</skill>`), prompt);
  assert.ok(prompt.endsWith('<skill name="x-2" location="plugin/skills/x-2/SKILL.md">\nReferences are relative to plugin/skills/x-2.\n\n# X2\n</skill>'), prompt);
  assert.equal(prompt, systemPrompt(root, parseAgent(definition)).replaceAll(root, promptRoot));
  assert.throws(() => skillPrompt(root, `${longest}c`), /skill "a-0[-0]*bc": a name holds only .* at most 64 characters$/);
});

// A link that stays inside the plugin but leaves the skills (or agents)
// folder is refused too, as pi refuses it: being inside the plugin is not
// enough.
test("a skill directory linked to a folder of the plugin outside skills/ is refused, as pi refuses it", () => {
  const { root, definition } = lister(["stray"], { "elsewhere/SKILL.md": "# Elsewhere\n", "skills/real/SKILL.md": "# Real\n" });
  symlinkSync(join(root, "elsewhere"), join(root, "skills", "stray"));
  assert.throws(() => systemPrompt(root, parseAgent(definition)), /resolves outside/);
  const want = "skill stray: plugin/skills/stray/SKILL.md resolves outside plugin/skills";
  assert.throws(() => agentPrompt(root, "lister"), (error: unknown) => error instanceof PromptError && error.message === want);
  assert.throws(() => skillPrompt(root, "stray"), (error: unknown) => error instanceof PromptError && error.message === want);

  const agentsLinked = plugin({ "other-agents/reviewer.md": pluginFiles["agents/reviewer.md"] ?? "", "skills/protocol/SKILL.md": "# P\n", "skills/checklist/SKILL.md": "# C\n" });
  symlinkSync(join(agentsLinked, "other-agents"), join(agentsLinked, "agents"));
  assert.throws(() => agentPrompt(agentsLinked, "reviewer"), /agent reviewer: plugin\/agents\/reviewer\.md resolves outside plugin\/agents$/);
});

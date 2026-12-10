import assert from "node:assert/strict";
import { after, test } from "node:test";
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { exited, fakeContext, fakeRun } from "./__tests__/fakes.ts";
import { AgentTool } from "./agent-tool.ts";
import { agentNames, isAgentName, loadAgent, parseAgent, systemPrompt, type AgentName } from "./agents.ts";

const pluginRoot = fileURLToPath(new URL("../../plugin", import.meta.url).href);
const temp = mkdtempSync(join(tmpdir(), "millennium-skills-"));
after(() => rmSync(temp, { recursive: true, force: true }));

let plugins = 0;

// fixturePlugin writes a plugin whose software-engineer agent preloads the
// skills listed, plus the files given. Each item gets a trailing space, which
// the frontmatter parser trims: that is how an empty name reaches the list.
function fixturePlugin(listed: string[], files: Record<string, string> = {}): string {
  plugins += 1;
  const root = join(temp, `plugin-${String(plugins)}`);
  const agent = `---\nname: software-engineer\nskills:\n${listed.map((skill) => `  - ${skill} \n`).join("")}---\nbody\n`;
  for (const [path, text] of Object.entries({ "agents/software-engineer.md": agent, ...files })) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), text);
  }
  return root;
}

const escape = (text: string) => text.replace(/[.*+?^${}()|[\]\\/]/g, "\\$&");

// refused matches the whole error for a refused skill: the agent's file, the
// escaped skill name, then why, all literal text. assert.throws matches the
// error's String(), which starts with "Error: "; the agent tool's text does not.
function refused(root: string, skill: string, why: string): RegExp {
  return new RegExp(`^(?:Error: )?${escape(`${join(root, "agents", "software-engineer.md")}: skill ${JSON.stringify(skill)}: ${why}`)}$`);
}

const plainNameRule = "a skill name holds only lower-case letters, digits and '-', starts with a letter and has at most 64 characters";
const listedRule = `${plainNameRule}, after an optional millennium: prefix`;

// Each agent's pi tools, worktree flag and preloaded skills, pinned from
// plugin/agents. The security agents and the performance reviewer must never
// gain edit or write: they review, they do not change the code.
const readOnly = ["read", "grep", "find", "ls", "bash"];
const pinned: Record<AgentName, { tools: string[]; worktree: boolean; skills: string[] }> = {
  "software-engineer": { tools: ["read", "edit", "write", "bash", "grep", "find", "ls"], worktree: true, skills: ["engineering-standards"] },
  "correctness-reviewer": { tools: [...readOnly, "edit", "write"], worktree: true, skills: ["review-protocol", "correctness-review"] },
  "maintainability-reviewer": { tools: readOnly, worktree: false, skills: ["review-protocol", "maintainability-review"] },
  "performance-reviewer": { tools: readOnly, worktree: true, skills: ["review-protocol", "performance-review"] },
  "threat-modeler": { tools: readOnly, worktree: false, skills: ["threat-model"] },
  "security-reviewer": { tools: readOnly, worktree: false, skills: ["review-protocol", "security-review"] },
  "security-researcher": { tools: readOnly, worktree: false, skills: ["review-protocol", "security-research"] },
  "qa-tester": { tools: ["read", "bash", "edit", "write", "grep", "find", "ls"], worktree: true, skills: ["qa-testing"] },
};

test("every agent the tool offers loads from the plugin, with pi tools", () => {
  assert.deepEqual([...agentNames].sort(), Object.keys(pinned).sort());
  for (const name of agentNames) {
    const agent = loadAgent(pluginRoot, name);
    assert.equal(agent.name, name);
    assert.deepEqual({ tools: agent.tools, worktree: agent.worktree, skills: agent.skills }, pinned[name], name);
    assert.ok(agent.body.length > 0, name);
  }
});

test("the security agents and the performance reviewer have no edit or write tool", () => {
  for (const name of ["threat-modeler", "security-reviewer", "security-researcher", "performance-reviewer"] as const) {
    const tools = loadAgent(pluginRoot, name).tools;
    assert.ok(!tools.includes("edit") && !tools.includes("write"), `${name}: ${tools.join(",")}`);
  }
});

test("systemPrompt adds each preloaded skill in pi's skill form, and no other", () => {
  const cases: Array<[AgentName, string[], string[]]> = [
    ["threat-modeler", ["threat-model"], ["review-protocol", "security-review", "security-research"]],
    ["security-reviewer", ["review-protocol", "security-review"], ["threat-model", "security-research"]],
    ["security-researcher", ["review-protocol", "security-research"], ["threat-model", "security-review"]],
  ];
  for (const [name, preloaded, absent] of cases) {
    const prompt = systemPrompt(pluginRoot, loadAgent(pluginRoot, name));
    for (const skill of preloaded) {
      assert.match(prompt, new RegExp(`<skill name="${skill}" location="[^"]+/skills/${skill}/SKILL\\.md">\\nReferences are relative to `), name);
    }
    for (const skill of absent) assert.doesNotMatch(prompt, new RegExp(`<skill name="${skill}"`), name);
  }
  const reviewer = systemPrompt(pluginRoot, loadAgent(pluginRoot, "security-reviewer"));
  assert.doesNotMatch(reviewer, /\nname: security-review\n/); // frontmatter stripped
});

test("parseAgent reads lists, denied tools and CRLF files", () => {
  const agent = parseAgent("---\r\nname: x\r\ndescription: a: b\r\ndisallowedTools: Agent, Write\r\nskills:\r\n  - millennium:one\r\n  - two\r\n---\r\nbody\r\n");
  assert.deepEqual(agent, {
    name: "x",
    description: "a: b",
    tools: ["read", "bash", "edit", "grep", "find", "ls"],
    skills: ["one", "two"],
    worktree: false,
    body: "body",
  });
});

test("parseAgent refuses what it does not understand", () => {
  const cases: Array<[string, RegExp]> = [
    ["no frontmatter", /no frontmatter/],
    ["---\ndescription: d\n---\n", /no name/],
    ["---\nname: x\ntools: Read, Teleport\n---\n", /unknown tool Teleport/],
    ["---\nname: x\nskills: one\n---\n", /skills must be a list/],
    ["---\nname: x\n  - stray\n---\n", /unexpected frontmatter line/],
  ];
  for (const [text, want] of cases) assert.throws(() => parseAgent(text), want);
});

test("an agent's skill that is not a plain name is refused, naming the agent's file and the escaped name", () => {
  const long = "a".repeat(65);
  const cases = ["../x", "..\\x", "/abs", "a/b", "A", "x\"><y", "millennium:../x", "other:foo", "", "millennium:", long, `millennium:${long}`, "millennium:millennium:x", "1x", "-x", "x_y", "x.y"];
  for (const listed of cases) {
    const root = fixturePlugin([listed]);
    assert.throws(() => loadAgent(root, "software-engineer"), refused(root, listed, listedRule), JSON.stringify(listed));
  }
});

test("a plain skill name of up to 64 characters, with or without the millennium: prefix, is loaded", () => {
  const longest = `a${"-0".repeat(31)}b`;
  assert.equal(longest.length, 64);
  const root = fixturePlugin([longest, "millennium:x-2"], { [`skills/${longest}/SKILL.md`]: "# Longest\n", "skills/x-2/SKILL.md": "---\nname: x-2\n---\n# X2\n" });
  const agent = loadAgent(root, "software-engineer");
  assert.deepEqual(agent.skills, [longest, "x-2"]);
  const file = join(root, "skills", "x-2", "SKILL.md");
  assert.ok(systemPrompt(root, agent).endsWith(`<skill name="x-2" location="${file}">\nReferences are relative to ${dirname(file)}.\n\n# X2\n</skill>`));
});

test("systemPrompt refuses a SKILL.md that is not a regular file inside the plugin's skills, or is over the cap", () => {
  const outside = join(temp, "outside-skill");
  mkdirSync(outside, { recursive: true });
  writeFileSync(join(outside, "SKILL.md"), "# Outside\n");
  // Each case is the skill, how its folder is made, and why it is refused,
  // given the SKILL.md path and the plugin's skills folder.
  const cases: Array<[string, (root: string) => void, (file: string, skills: string) => string]> = [
    ["linked", (root) => symlinkSync(outside, join(root, "skills", "linked")), (file, skills) => `${file} resolves outside ${skills}`],
    ["missing", () => undefined, (file) => `no file ${file}`],
    ["file-link", (root) => {
      mkdirSync(join(root, "skills", "file-link"), { recursive: true });
      symlinkSync(join(root, "skills", "real", "SKILL.md"), join(root, "skills", "file-link", "SKILL.md"));
    }, (file) => `${file} is not a regular file`],
    ["folder", (root) => mkdirSync(join(root, "skills", "folder", "SKILL.md"), { recursive: true }), (file) => `${file} is not a regular file`],
    ["large", (root) => {
      mkdirSync(join(root, "skills", "large"), { recursive: true });
      writeFileSync(join(root, "skills", "large", "SKILL.md"), "x".repeat(128 * 1024 + 1));
    }, (file) => `${file} is larger than 131072 bytes`],
  ];
  for (const [skill, setUp, why] of cases) {
    const root = fixturePlugin([skill], { "skills/real/SKILL.md": "# Real\n" });
    setUp(root);
    const agent = loadAgent(root, "software-engineer");
    const reason = why(join(root, "skills", skill, "SKILL.md"), join(root, "skills"));
    assert.throws(() => systemPrompt(root, agent), refused(root, skill, reason), skill);
  }
});

test("systemPrompt refuses a skills directory linked from outside the plugin", () => {
  const outside = join(temp, "outside-skills");
  mkdirSync(join(outside, "x"), { recursive: true });
  writeFileSync(join(outside, "x", "SKILL.md"), "# X\n");
  const root = fixturePlugin(["x"]);
  symlinkSync(outside, join(root, "skills"));
  const reason = `${join(root, "skills", "x", "SKILL.md")} resolves outside ${join(root, "skills")}`;
  assert.throws(() => systemPrompt(root, loadAgent(root, "software-engineer")), refused(root, "x", reason));
});

test("systemPrompt takes a SKILL.md of exactly the cap", () => {
  const root = fixturePlugin(["edge"], { "skills/edge/SKILL.md": "x".repeat(128 * 1024) });
  assert.ok(systemPrompt(root, loadAgent(root, "software-engineer")).includes(`<skill name="edge" `));
});

test("systemPrompt checks the names of an agent it did not parse", () => {
  const root = fixturePlugin([], { "skills/real/SKILL.md": "# Real\n" });
  const agent = loadAgent(root, "software-engineer");
  for (const skill of ["../real", "", "millennium:real", "Real", "x\"><y"]) {
    assert.throws(() => systemPrompt(root, { ...agent, skills: [skill] }), refused(root, skill, plainNameRule), skill);
  }
});

test("loadAgent names the agent's file in its errors, and needs the frontmatter to name the agent", () => {
  const root = fixturePlugin([], { "agents/qa-tester.md": "---\nname: software-engineer\n---\nbody\n", "agents/threat-modeler.md": "no frontmatter\n" });
  const file = (name: string) => escape(join(root, "agents", `${name}.md`));
  assert.throws(() => loadAgent(root, "qa-tester"), new RegExp(`^Error: ${file("qa-tester")}: its frontmatter names the agent "software-engineer"$`));
  assert.throws(() => loadAgent(root, "threat-modeler"), new RegExp(`^Error: ${file("threat-modeler")}: the agent definition has no frontmatter$`));
  assert.throws(() => loadAgent(root, "security-reviewer"), new RegExp(`^Error: ${file("security-reviewer")}: .*ENOENT`));
});

test("the agent tool starts nothing for an agent whose skill is refused", async () => {
  // A name refused while the agent's file is read, and a skill refused while
  // its prompt is built.
  const cases: Array<[string, (root: string) => string]> = [
    ["../x", () => listedRule],
    ["absent", (root) => `no file ${join(root, "skills", "absent", "SKILL.md")}`],
  ];
  for (const [listed, why] of cases) {
    const root = fixturePlugin([listed]);
    const fake = fakeRun(() => exited(""));
    const tool = new AgentTool({ run: fake.run, pi: { command: "pi", args: [] }, extension: "/e.ts", pluginRoot: root, stateDir: join(root, "state"), env: {} });
    const result = await tool.execute({ tasks: [{ agent: "software-engineer", task: "t" }] }, undefined, fakeContext());
    const text = (result.content[0]?.text ?? "").replace(/^## Task 1\nfailed: /, "");
    assert.match(text, refused(root, listed, why(root)));
    assert.deepEqual(fake.calls, [], "no git worktree, no pi process");
  }
});

test("isAgentName accepts only the agents the tool starts", () => {
  assert.equal(isAgentName("qa-tester"), true);
  assert.equal(isAgentName("security-reviewer"), true);
  assert.equal(isAgentName("tech-lead"), false);
  assert.equal(isAgentName("security-engineer"), false); // replaced by the three security agents
});

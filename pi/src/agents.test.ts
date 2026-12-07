import assert from "node:assert/strict";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { agentNames, isAgentName, loadAgent, parseAgent, systemPrompt, type AgentName } from "./agents.ts";

const pluginRoot = fileURLToPath(new URL("../../plugin", import.meta.url).href);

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

test("isAgentName accepts only the agents the tool starts", () => {
  assert.equal(isAgentName("qa-tester"), true);
  assert.equal(isAgentName("security-reviewer"), true);
  assert.equal(isAgentName("tech-lead"), false);
  assert.equal(isAgentName("security-engineer"), false); // replaced by the three security agents
});

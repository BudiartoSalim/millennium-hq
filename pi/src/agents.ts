// Reads millennium's agent definitions (plugin/agents/*.md, written for
// Claude Code) and turns each into what a pi process needs: its tools and
// its system prompt, with the skills the agent preloads.
import { lstatSync, readFileSync, realpathSync } from "node:fs";
import { dirname, join, sep } from "node:path";

/** Agent is one agent definition, in pi's terms. */
export interface Agent {
  name: string;
  description: string;
  /** pi tool names. */
  tools: string[];
  /** Skill names without the plugin prefix. */
  skills: string[];
  /** Whether the agent works in its own git worktree. */
  worktree: boolean;
  body: string;
}

// The agents the millennium_agent tool starts. The tech lead runs in the
// main session in pi (/skill:tech-lead), because pi agents cannot start
// agents of their own.
export const agentNames = [
  "software-engineer",
  "correctness-reviewer",
  "maintainability-reviewer",
  "performance-reviewer",
  "threat-modeler",
  "security-reviewer",
  "security-researcher",
  "qa-tester",
] as const;

export type AgentName = (typeof agentNames)[number];

export function isAgentName(name: string): name is AgentName {
  return (agentNames as readonly string[]).includes(name);
}

// pi's built-in tools for each Claude Code tool. Skill needs none (pi agents
// read skill files), and pi has no web tools: agents fetch with curl.
const toolMap: Record<string, string[]> = {
  Read: ["read"],
  Grep: ["grep"],
  Glob: ["find", "ls"],
  Bash: ["bash"],
  Edit: ["edit"],
  Write: ["write"],
  Skill: [],
  WebFetch: [],
  WebSearch: [],
  Agent: [],
  NotebookEdit: [],
};
const allTools = ["read", "bash", "edit", "write", "grep", "find", "ls"];

/** parseAgent reads an agent definition; anything unexpected is an error. */
export function parseAgent(text: string): Agent {
  const match = /^---\n([\s\S]*?)\n---\n([\s\S]*)$/.exec(text.replaceAll("\r\n", "\n"));
  if (match === null) throw new Error("the agent definition has no frontmatter");
  const fields = parseFrontmatter(match[1] ?? "");
  const name = fields.get("name");
  if (typeof name !== "string" || name === "") throw new Error("the agent definition has no name");
  const tools = typeof fields.get("tools") === "string" ? mapTools(fields.get("tools")) : allTools;
  const denied = mapTools(fields.get("disallowedTools") ?? "");
  const skills = fields.get("skills") ?? [];
  if (!Array.isArray(skills)) throw new Error(`agent ${name}: skills must be a list`);
  return {
    name,
    description: str(fields.get("description")),
    tools: tools.filter((tool) => !denied.includes(tool)),
    skills: skills.map(bareSkillName),
    worktree: fields.get("isolation") === "worktree",
    body: (match[2] ?? "").trim(),
  };
}

// parseFrontmatter reads the YAML subset the agent files use: `key: value`
// lines and `key:` followed by `  - item` lines.
function parseFrontmatter(text: string): Map<string, string | string[]> {
  const fields = new Map<string, string | string[]>();
  let list: string[] | undefined;
  for (const line of text.split("\n")) {
    const item = /^\s+-\s+(.+)$/.exec(line);
    const pair = /^([A-Za-z]+):\s*(.*)$/.exec(line);
    if (item !== null && list !== undefined) {
      list.push((item[1] ?? "").trim());
    } else if (pair !== null) {
      const key = pair[1] ?? "";
      const value = (pair[2] ?? "").trim();
      list = value === "" ? [] : undefined;
      fields.set(key, list ?? value);
    } else if (line.trim() !== "") {
      throw new Error(`unexpected frontmatter line: ${line}`);
    }
  }
  return fields;
}

function mapTools(value: string | string[] | undefined): string[] {
  const tools: string[] = [];
  for (const name of str(value).split(",").map((t) => t.trim()).filter((t) => t !== "")) {
    const mapped = toolMap[name];
    if (mapped === undefined) throw new Error(`unknown tool ${name}`);
    for (const tool of mapped) if (!tools.includes(tool)) tools.push(tool);
  }
  return tools;
}

function str(value: string | string[] | undefined): string {
  return typeof value === "string" ? value : "";
}

// A skill name becomes a path and an attribute in the prompt, so only plain
// names pass: no separators, dots or quotes, and no upper case, which a
// case-insensitive file system would resolve to another skill's folder.
const skillPrefix = "millennium:";
const plainName = /^[a-z][a-z0-9-]{0,63}$/;
const plainNameRule = "a skill name holds only lower-case letters, digits and '-', starts with a letter and has at most 64 characters";

// The cap of evals/src/prompt.ts; the largest skill is far below it.
const maxSkillBytes = 128 * 1024;

// bareSkillName drops the plugin's own prefix; any other prefix is refused,
// since it names another plugin's skill, which this one cannot load.
function bareSkillName(listed: string): string {
  const bare = listed.startsWith(skillPrefix) ? listed.slice(skillPrefix.length) : listed;
  if (!plainName.test(bare)) throw new Error(`skill ${JSON.stringify(listed)}: ${plainNameRule}, after an optional ${skillPrefix} prefix`);
  return bare;
}

function agentFile(pluginRoot: string, name: string): string {
  return join(pluginRoot, "agents", `${name}.md`);
}

/**
 * loadAgent reads an agent of the plugin at pluginRoot. Its frontmatter must
 * name the agent, so that the name also names the file in systemPrompt's
 * errors.
 */
export function loadAgent(pluginRoot: string, name: AgentName): Agent {
  const file = agentFile(pluginRoot, name);
  let agent: Agent;
  try {
    agent = parseAgent(readFileSync(file, "utf8"));
  } catch (error) {
    throw new Error(`${file}: ${error instanceof Error ? error.message : String(error)}`, { cause: error });
  }
  if (agent.name !== name) throw new Error(`${file}: its frontmatter names the agent ${JSON.stringify(agent.name)}`);
  return agent;
}

/**
 * systemPrompt is the agent's instructions followed by its preloaded skills,
 * each in the form pi uses when a skill is invoked. A skill whose name or
 * file is not as expected is an error naming the agent's file, thrown before
 * the agent starts. Skill locations stay absolute: the agent opens a skill's
 * references by them.
 */
export function systemPrompt(pluginRoot: string, agent: Agent): string {
  const parts = [agent.body];
  for (const skill of agent.skills) {
    const file = skillFile(pluginRoot, skill, `${agentFile(pluginRoot, agent.name)}: skill ${JSON.stringify(skill)}`);
    const body = readFileSync(file, "utf8").replaceAll("\r\n", "\n").replace(/^---\n[\s\S]*?\n---\n/, "").trim();
    parts.push(`<skill name="${skill}" location="${file}">\nReferences are relative to ${dirname(file)}.\n\n${body}\n</skill>`);
  }
  return parts.join("\n\n");
}

// skillFile is the path of a skill's SKILL.md once it is known to be a plain
// name's regular file inside the plugin's skills directory, under the cap.
// lstat sees only the last step of the path, so a linked skill directory, or
// a linked skills directory, is caught by resolving the whole path.
function skillFile(pluginRoot: string, skill: string, what: string): string {
  if (!plainName.test(skill)) throw new Error(`${what}: ${plainNameRule}`);
  const skills = join(pluginRoot, "skills");
  const file = join(skills, skill, "SKILL.md");
  const stat = lstatSync(file, { throwIfNoEntry: false });
  if (stat === undefined) throw new Error(`${what}: no file ${file}`);
  if (!stat.isFile()) throw new Error(`${what}: ${file} is not a regular file`);
  if (!realpathSync(file).startsWith(join(realpathSync(pluginRoot), "skills") + sep)) throw new Error(`${what}: ${file} resolves outside ${skills}`);
  if (stat.size > maxSkillBytes) throw new Error(`${what}: ${file} is larger than ${String(maxSkillBytes)} bytes`);
  return file;
}

// The system prompt of a case: the agent's instructions and the skills it
// preloads, in the form pi's systemPrompt (pi/src/agents.ts) builds, or one
// skill on its own for the roles that run as skills (the tech lead,
// solution-design). Skill names and files are checked as pi checks them: a
// plain name after an optional millennium: prefix (any other prefix is
// refused), and a SKILL.md that is a regular file whose real path is inside
// the plugin's skills folder, at most the size cap. The one difference is
// that skill locations are written against a fixed root instead of the
// checkout's absolute path, so the prompt is the same on every machine and
// tells the endpoint nothing about this one. Agent names and files, which pi
// takes from its own list, are held to the same rules in the agents folder.
// prompt.test.ts compares the result with pi's systemPrompt for every agent.
import { lstatSync, readFileSync, realpathSync } from "node:fs";
import { join, sep } from "node:path";

/** PromptError is an agent or skill that cannot be used: the harness exits 2 before any request. */
export class PromptError extends Error {}

/** promptRoot stands in for the plugin directory in skill locations. */
export const promptRoot = "plugin";

// pi's plainName, skillPrefix and maxSkillBytes (pi/src/agents.ts). A name
// becomes a path and an attribute in the prompt, so only plain names pass.
const plainName = /^[a-z][a-z0-9-]{0,63}$/;
const plainNameRule = "a name holds only lower-case letters, digits and '-', starts with a letter and has at most 64 characters";
const skillPrefix = "millennium:";
const maxDefinitionBytes = 128 * 1024;

type Folder = "agents" | "skills";

/** agentPrompt builds the system prompt of the agent in plugin/agents/<agent>.md. */
export function agentPrompt(pluginRoot: string, agent: string): string {
  checkName(agent, "agent");
  const { fields, body } = parseDefinition(readDefinition(pluginRoot, "agents", `${agent}.md`, `agent ${agent}`), `agent ${agent}`);
  if (fields.get("name") !== agent) throw new PromptError(`agent ${agent}: its frontmatter names ${JSON.stringify(fields.get("name"))}`);
  const skills = fields.get("skills") ?? [];
  if (!Array.isArray(skills)) throw new PromptError(`agent ${agent}: skills must be a list`);
  const parts = [body];
  for (const listed of skills) parts.push(skillBlock(pluginRoot, bareSkillName(agent, listed)));
  return parts.join("\n\n");
}

/**
 * skillPrompt builds the system prompt of a role that runs as a skill. The
 * skill's $ARGUMENTS is where a user's command puts the task; the task comes
 * as the user message here, so the prompt says so.
 */
export function skillPrompt(pluginRoot: string, skill: string): string {
  return skillBlock(pluginRoot, skill).replaceAll("$ARGUMENTS", "the task in the user's message");
}

function skillBlock(pluginRoot: string, skill: string): string {
  checkName(skill, "skill");
  const text = readDefinition(pluginRoot, "skills", `${skill}/SKILL.md`, `skill ${skill}`);
  const body = text.replace(/^---\n[\s\S]*?\n---\n/, "").trim();
  const dir = `${promptRoot}/skills/${skill}`;
  return `<skill name="${skill}" location="${dir}/SKILL.md">\nReferences are relative to ${dir}.\n\n${body}\n</skill>`;
}

function checkName(value: string, kind: string): void {
  if (!plainName.test(value)) throw new PromptError(`${kind} ${JSON.stringify(value)}: ${plainNameRule}`);
}

// bareSkillName drops the plugin's own prefix from a skill the agent lists;
// any other prefix names another plugin's skill, and is refused as pi does.
function bareSkillName(agent: string, listed: string): string {
  const bare = listed.startsWith(skillPrefix) ? listed.slice(skillPrefix.length) : listed;
  if (!plainName.test(bare)) throw new PromptError(`agent ${agent}: skill ${JSON.stringify(listed)}: ${plainNameRule}, after an optional ${skillPrefix} prefix`);
  return bare;
}

// readDefinition reads a file of the plugin's agents or skills folder. lstat
// sees only the last step of the path, so a linked skill directory, or a
// linked agents or skills folder, is caught by resolving the whole path:
// what the prompt holds is sent to the endpoint.
function readDefinition(pluginRoot: string, folder: Folder, file: string, what: string): string {
  const shown = `plugin/${folder}/${file}`;
  const path = join(pluginRoot, folder, ...file.split("/"));
  const stat = lstatSync(path, { throwIfNoEntry: false });
  if (stat === undefined) throw new PromptError(`${what}: no file ${shown}`);
  if (stat.isSymbolicLink() || !stat.isFile()) throw new PromptError(`${what}: ${shown} is not a regular file`);
  if (!realpathSync(path).startsWith(join(realpathSync(pluginRoot), folder) + sep)) throw new PromptError(`${what}: ${shown} resolves outside plugin/${folder}`);
  if (stat.size > maxDefinitionBytes) throw new PromptError(`${what}: ${shown} is larger than ${String(maxDefinitionBytes)} bytes`);
  return readFileSync(path, "utf8").replaceAll("\r\n", "\n");
}

// parseDefinition reads the YAML subset the agent files use, as pi does:
// `key: value` lines and `key:` followed by `  - item` lines.
function parseDefinition(text: string, what: string): { fields: Map<string, string | string[]>; body: string } {
  const match = /^---\n([\s\S]*?)\n---\n([\s\S]*)$/.exec(text);
  if (match === null) throw new PromptError(`${what}: the definition has no frontmatter`);
  return { fields: parseFields(match[1] ?? "", what), body: (match[2] ?? "").trim() };
}

function parseFields(frontmatter: string, what: string): Map<string, string | string[]> {
  const fields = new Map<string, string | string[]>();
  let list: string[] | undefined;
  for (const line of frontmatter.split("\n")) {
    const item = /^\s+-\s+(.+)$/.exec(line);
    const pair = /^([A-Za-z]+):\s*(.*)$/.exec(line);
    if (item !== null && list !== undefined) {
      list.push((item[1] ?? "").trim());
    } else if (pair !== null) {
      const value = (pair[2] ?? "").trim();
      list = value === "" ? [] : undefined;
      fields.set(pair[1] ?? "", list ?? value);
    } else if (line.trim() !== "") {
      throw new PromptError(`${what}: unexpected frontmatter line ${JSON.stringify(line)}`);
    }
  }
  return fields;
}

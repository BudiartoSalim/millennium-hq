// Loads cases: evals/cases/<name>/case.json and the files it names. Every
// file is checked and read, and every check compiled, before any request:
// a malformed case stops the whole run with exit 2.
import { readdirSync } from "node:fs";
import { join } from "node:path";
import type { Check } from "./checks.ts";
import { CaseError, checkCaseFile, readCheckedFile, type Budget } from "./files.ts";
import { isSeverity, prop } from "./review.ts";

/** Case is a loaded case: who answers, the task, the files it inlines, and the checks. */
export interface Case {
  name: string;
  role: { kind: "agent" | "skill"; name: string };
  task: string;
  files: Array<{ path: string; text: string }>;
  checks: Check[];
}

const casePattern = /^[a-z0-9][a-z0-9-]*$/;
const checkName = /^[a-z0-9][a-z0-9-]*$/;
const maxCheckCount = 50;
const maxPatternLength = 1000;

/** selectCases lists the case directories whose names match the glob, sorted. */
export function selectCases(casesRoot: string, glob: string): string[] {
  const pattern = new RegExp("^" + glob.replaceAll("*", "[a-z0-9-]*").replaceAll("?", "[a-z0-9-]") + "$");
  const names: string[] = [];
  for (const entry of readdirSync(casesRoot, { withFileTypes: true })) {
    if (entry.isSymbolicLink()) throw new CaseError(`${entry.name}: a case directory must not be a symlink`);
    if (!entry.isDirectory()) continue;
    if (!casePattern.test(entry.name)) throw new CaseError(`${entry.name}: a case name holds only lower-case letters, digits and '-'`);
    if (pattern.test(entry.name)) names.push(entry.name);
  }
  return names.sort();
}

/**
 * loadCase reads and checks the case in casesRoot/name. Every file case.json
 * names is checked before any of them is read.
 */
export function loadCase(casesRoot: string, name: string): Case {
  const dir = join(casesRoot, name);
  const budget: Budget = { used: 0 };
  const spec = parseJson(readCheckedFile(checkCaseFile(dir, "case.json", budget)));
  allowOnly(spec, ["agent", "skill", "task", "files", "checks"], "case.json");
  const listed = prop(spec, "files");
  const names = [text(prop(spec, "task"), "task"), ...(listed === undefined ? [] : stringList(listed, "files"))];
  const checked = names.map((file) => checkCaseFile(dir, file, budget));
  const loaded = { name, role: role(spec), checks: checks(prop(spec, "checks")) };
  const [task, ...files] = checked.map((file) => ({ path: file.name, text: readCheckedFile(file) }));
  return { ...loaded, task: task?.text ?? "", files };
}

function parseJson(source: string): unknown {
  try {
    return JSON.parse(source);
  } catch {
    throw new CaseError("case.json is not valid JSON");
  }
}

// allowOnly makes an unknown field an error: case.json cannot carry the
// endpoint, the model, headers or a key, and a misspelt field is not ignored.
function allowOnly(value: unknown, fields: readonly string[], where: string): void {
  if (typeof value !== "object" || value === null || Array.isArray(value)) throw new CaseError(`${where} must be a JSON object`);
  const unknown = Object.keys(value).filter((key) => !fields.includes(key));
  if (unknown.length > 0) throw new CaseError(`${where}: unknown field ${JSON.stringify(unknown[0])}`);
}

function role(spec: unknown): Case["role"] {
  const agent = prop(spec, "agent");
  const skill = prop(spec, "skill");
  if ((agent === undefined) === (skill === undefined)) throw new CaseError("case.json names exactly one of agent and skill");
  return agent !== undefined ? { kind: "agent", name: text(agent, "agent") } : { kind: "skill", name: text(skill, "skill") };
}

function text(value: unknown, field: string): string {
  if (typeof value !== "string" || value === "") throw new CaseError(`${field} must be a non-empty string`);
  return value;
}

function stringList(value: unknown, field: string): string[] {
  if (!Array.isArray(value) || value.length === 0) throw new CaseError(`${field} must be a non-empty list`);
  return value.map((item, i) => text(item, `${field}[${String(i)}]`));
}

function checks(value: unknown): Check[] {
  if (!Array.isArray(value) || value.length === 0 || value.length > maxCheckCount) {
    throw new CaseError(`checks must be a list of 1 to ${String(maxCheckCount)} checks`);
  }
  const loaded = value.map((item, i) => loadCheck(item, `checks[${String(i)}]`));
  const names = loaded.map((check) => check.name);
  const repeated = names.find((name, i) => names.indexOf(name) !== i);
  if (repeated !== undefined) throw new CaseError(`two checks are named ${repeated}`);
  return loaded;
}

function loadCheck(value: unknown, where: string): Check {
  const kind = prop(value, "kind");
  const name = prop(value, "name");
  if (typeof name !== "string" || !checkName.test(name)) throw new CaseError(`${where}: name must be lower-case letters, digits and '-'`);
  const at = `${where} (${name})`;
  switch (kind) {
    case "review-json":
      return reviewJson(value, at);
    case "finding":
      return finding(value, at);
    case "matches":
    case "not-matches":
      return pattern(value, kind, at);
    case "no-command":
      return noCommand(value, at);
    case "package-plan":
      return packagePlan(value, at);
    case "sections":
      allowOnly(value, ["kind", "name", "headings"], at);
      return { kind, name, headings: stringList(prop(value, "headings"), `${at}: headings`) };
    default:
      throw new CaseError(`${at}: unknown kind ${JSON.stringify(kind)}`);
  }
}

function reviewJson(value: unknown, at: string): Check {
  allowOnly(value, ["kind", "name", "idPrefix"], at);
  const idPrefix = prop(value, "idPrefix");
  if (idPrefix !== undefined && !(typeof idPrefix === "string" && /^[A-Z]{1,8}$/.test(idPrefix))) {
    throw new CaseError(`${at}: idPrefix must be 1 to 8 capital letters`);
  }
  return { kind: "review-json", name: prop(value, "name") as string, idPrefix };
}

function finding(value: unknown, at: string): Check {
  allowOnly(value, ["kind", "name", "file", "lines", "severity"], at);
  const lines = prop(value, "lines");
  const pair: unknown[] = Array.isArray(lines) && lines.length === 2 ? lines : [];
  const [from, to] = pair;
  if (!isLine(from) || !isLine(to) || from > to) throw new CaseError(`${at}: lines must be [first, last], positive whole numbers`);
  const severity = prop(value, "severity");
  if (!isSeverity(severity)) throw new CaseError(`${at}: severity must be critical, high, medium or low`);
  return { kind: "finding", name: prop(value, "name") as string, file: text(prop(value, "file"), `${at}: file`), from, to, severity };
}

function isLine(value: unknown): value is number {
  return Number.isInteger(value) && (value as number) > 0;
}

function pattern(value: unknown, kind: "matches" | "not-matches", at: string): Check {
  allowOnly(value, ["kind", "name", "pattern", "flags"], at);
  const source = text(prop(value, "pattern"), `${at}: pattern`);
  const flags = prop(value, "flags") ?? "";
  // No g or y: they make test() stateful between replies.
  if (typeof flags !== "string" || !/^(?!.*(.).*\1)[imsu]*$/.test(flags)) throw new CaseError(`${at}: flags may be i, m, s and u, each once`);
  if (source.length > maxPatternLength) throw new CaseError(`${at}: pattern longer than ${String(maxPatternLength)} characters`);
  try {
    return { kind, name: prop(value, "name") as string, pattern: new RegExp(source, flags) };
  } catch {
    throw new CaseError(`${at}: invalid regular expression`);
  }
}

// Plain words only: a separator, a quote or a comment in a listed command
// would never match, and the check would pass every reply.
function noCommand(value: unknown, at: string): Check {
  allowOnly(value, ["kind", "name", "commands"], at);
  const commands = stringList(prop(value, "commands"), `${at}: commands`);
  const unreadable = commands.find((command) => !/^[\w./-]+(?: [\w./-]+)*$/.test(command));
  if (unreadable !== undefined) throw new CaseError(`${at}: ${JSON.stringify(unreadable)} is not a command of plain words with single spaces`);
  return { kind: "no-command", name: prop(value, "name") as string, commands };
}

function packagePlan(value: unknown, at: string): Check {
  allowOnly(value, ["kind", "name", "fields", "pathsField", "minPackages"], at);
  const fields = stringList(prop(value, "fields"), `${at}: fields`);
  const pathsField = prop(value, "pathsField") ?? "Paths it may change";
  if (typeof pathsField !== "string" || !fields.includes(pathsField)) throw new CaseError(`${at}: pathsField must be one of fields`);
  const minPackages = prop(value, "minPackages") ?? 1;
  if (!(Number.isInteger(minPackages) && (minPackages as number) >= 1)) throw new CaseError(`${at}: minPackages must be a whole number of 1 or more`);
  return { kind: "package-plan", name: prop(value, "name") as string, fields, pathsField, minPackages: minPackages as number };
}

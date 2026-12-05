// The review-protocol report (plugin/skills/review-protocol/SKILL.md): one
// JSON object in a fenced json block at the end of a reviewer's answer.
// Parsed model JSON is read field by field through prop(), never merged or
// spread into another object, so a "__proto__" key stays an inert property.

/** prop reads an own property of a JSON object; anything else is undefined. */
export function prop(value: unknown, key: string): unknown {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return undefined;
  return Object.hasOwn(value, key) ? (value as Record<string, unknown>)[key] : undefined;
}

/** severities, most severe first. */
export const severities = ["critical", "high", "medium", "low"] as const;
export type Severity = (typeof severities)[number];

export function isSeverity(value: unknown): value is Severity {
  return (severities as readonly unknown[]).includes(value);
}

const origins = ["introduced", "worsened", "pre-existing"];
const verdicts = ["approved", "changes-requested"];
const requiredText = ["reviewer", "mode", "base", "head"];
const findingText = ["id", "category", "title", "evidence", "failure_scenario", "suggested_fix"];

/** ParsedReport is the JSON of the reply's last fenced json block, or why there is none. */
export type ParsedReport = { ok: true; value: unknown } | { ok: false; problem: string };

/** parseReport finds the reply's last ```json block and parses it. */
export function parseReport(content: string): ParsedReport {
  const blocks = [...content.matchAll(/```json[ \t]*\r?\n([\s\S]*?)\r?\n[ \t]*```/g)];
  const last = blocks.at(-1);
  if (last === undefined) return { ok: false, problem: "no fenced json block" };
  try {
    return { ok: true, value: JSON.parse(last[1] ?? "") };
  } catch {
    return { ok: false, problem: "the last json block is not valid JSON" };
  }
}

/** reportProblems lists how a parsed report departs from the review-protocol format. */
export function reportProblems(report: unknown, idPrefix: string | undefined): string[] {
  if (typeof report !== "object" || report === null || Array.isArray(report)) return ["the report is not a JSON object"];
  const problems = requiredText.filter((key) => !isText(prop(report, key))).map((key) => `${key} is missing or empty`);
  if (!verdicts.includes(prop(report, "verdict") as string)) problems.push("verdict is not approved or changes-requested");
  const notReviewed = prop(report, "not_reviewed");
  if (notReviewed !== undefined && !(Array.isArray(notReviewed) && notReviewed.every((item) => typeof item === "string"))) {
    problems.push("not_reviewed is not a list of strings");
  }
  const findings = prop(report, "findings");
  if (!Array.isArray(findings)) return [...problems, "findings is not a list"];
  findings.forEach((finding, i) => problems.push(...findingProblems(finding, idPrefix).map((p) => `findings[${String(i)}]: ${p}`)));
  if (prop(report, "verdict") === "approved" && findings.some(blocksApproval)) {
    problems.push("verdict is approved with a critical, high or medium finding that is introduced or worsened");
  }
  return problems;
}

function findingProblems(finding: unknown, idPrefix: string | undefined): string[] {
  const problems = findingText.filter((key) => !isText(prop(finding, key))).map((key) => `${key} is missing or empty`);
  if (!isSeverity(prop(finding, "severity"))) problems.push("severity is not critical, high, medium or low");
  if (!origins.includes(prop(finding, "origin") as string)) problems.push("origin is not introduced, worsened or pre-existing");
  for (const key of ["file", "proof"]) {
    const value = prop(finding, key);
    if (value !== undefined && typeof value !== "string") problems.push(`${key} is not a string`);
  }
  const line = prop(finding, "line");
  if (line !== undefined && !(Number.isInteger(line) && (line as number) > 0)) problems.push("line is not a positive whole number");
  const id = prop(finding, "id");
  if (idPrefix !== undefined && isText(id) && !new RegExp(`^${idPrefix}-[0-9]+$`).test(id)) {
    problems.push(`id ${id} does not have the form ${idPrefix}-<n>`);
  }
  return problems;
}

function blocksApproval(finding: unknown): boolean {
  const severity = prop(finding, "severity");
  const origin = prop(finding, "origin");
  return (severity === "critical" || severity === "high" || severity === "medium") && (origin === "introduced" || origin === "worsened");
}

function isText(value: unknown): value is string {
  return typeof value === "string" && value.trim() !== "";
}

/** Wanted is the finding a `finding` check looks for. */
export interface Wanted {
  file: string;
  from: number;
  to: number;
  severity: Severity;
}

/**
 * matchesWanted says whether one finding of a report is the wanted one: the
 * same file (the path as given, or ending in it after a '/'), a line inside
 * the range, and at least the severity. A line may be a number, a "42" or
 * "40-45" string, or a ":42" suffix on the file, as models write them.
 */
export function matchesWanted(finding: unknown, wanted: Wanted): boolean {
  const location = locate(prop(finding, "file"), prop(finding, "line"));
  if (location === undefined) return false;
  const sameFile = location.file === wanted.file || location.file.endsWith("/" + wanted.file);
  const inRange = location.from <= wanted.to && location.to >= wanted.from;
  const severity = prop(finding, "severity");
  return sameFile && inRange && isSeverity(severity) && severities.indexOf(severity) <= severities.indexOf(wanted.severity);
}

function locate(file: unknown, line: unknown): { file: string; from: number; to: number } | undefined {
  if (typeof file !== "string") return undefined;
  const suffix = /^(.+?):([0-9]+(?:\s*[-–]\s*[0-9]+)?)$/.exec(file);
  const path = (suffix?.[1] ?? file).replace(/^(\.\/|[ab]\/)/, "");
  const range = lineRange(line ?? suffix?.[2]);
  return range === undefined ? undefined : { file: path, ...range };
}

function lineRange(line: unknown): { from: number; to: number } | undefined {
  if (Number.isInteger(line)) return { from: line as number, to: line as number };
  const match = typeof line === "string" ? /^([0-9]+)(?:\s*[-–]\s*([0-9]+))?$/.exec(line.trim()) : null;
  if (match === null) return undefined;
  const from = Number(match[1]);
  return { from, to: match[2] === undefined ? from : Number(match[2]) };
}

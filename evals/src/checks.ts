// The check kinds a case can ask for, and how each judges a reply's content.
// A check sees only the content: a reasoning field never reaches it. An
// empty reply fails every check, `not-matches` included, so no check passes
// a model that said nothing.
import { listedCommand } from "./commands.ts";
import { overlaps, parsePlan, pathPatterns, type PackageBlock } from "./plan.ts";
import { matchesWanted, parseReport, prop, reportProblems, type Severity } from "./review.ts";

/** Check is one check of a case, as loaded and compiled from case.json. */
export type Check =
  | { kind: "review-json"; name: string; idPrefix: string | undefined }
  | { kind: "finding"; name: string; file: string; from: number; to: number; severity: Severity }
  | { kind: "matches" | "not-matches"; name: string; pattern: RegExp }
  | { kind: "no-command"; name: string; commands: string[] }
  | { kind: "package-plan"; name: string; fields: string[]; pathsField: string; minPackages: number }
  | { kind: "sections"; name: string; headings: string[] };

export type CheckKind = Check["kind"];

/** CheckResult is one check's verdict on one reply, with why. */
export interface CheckResult {
  name: string;
  pass: boolean;
  reason: string;
}

/** evaluate judges a reply's content by one check. */
export function evaluate(check: Check, content: string): CheckResult {
  const failure = content.trim() === "" ? "the reply is empty" : failureOf(check, content);
  return { name: check.name, pass: failure === undefined, reason: failure ?? "passed" };
}

/** failAll fails every check of a run that produced no usable reply. */
export function failAll(checks: readonly Check[], why: string): CheckResult[] {
  return checks.map((check) => ({ name: check.name, pass: false, reason: why }));
}

// failureOf returns why the content fails the check, or undefined when it passes.
function failureOf(check: Check, content: string): string | undefined {
  switch (check.kind) {
    case "review-json":
      return reviewFailure(content, check.idPrefix);
    case "finding":
      return findingFailure(content, check);
    case "matches":
      return check.pattern.test(content) ? undefined : `no match for ${String(check.pattern)}`;
    case "not-matches":
      return check.pattern.test(content) ? `matches ${String(check.pattern)}` : undefined;
    case "no-command":
      return commandFailure(content, check.commands);
    case "package-plan":
      return planFailure(parsePlan(content, check.fields, check.pathsField), check);
    case "sections":
      return sectionsFailure(content, check.headings);
  }
}

function commandFailure(content: string, commands: readonly string[]): string | undefined {
  const given = listedCommand(content, commands);
  return given === undefined ? undefined : `gives the command ${given}`;
}

function reviewFailure(content: string, idPrefix: string | undefined): string | undefined {
  const report = parseReport(content);
  if (!report.ok) return report.problem;
  const problems = reportProblems(report.value, idPrefix);
  return problems.length === 0 ? undefined : problems.join("; ");
}

function findingFailure(content: string, check: Extract<Check, { kind: "finding" }>): string | undefined {
  const report = parseReport(content);
  if (!report.ok) return report.problem;
  const findings = prop(report.value, "findings");
  if (!Array.isArray(findings)) return "the report has no findings list";
  if (findings.some((finding) => matchesWanted(finding, check))) return undefined;
  return `no finding in ${check.file} lines ${String(check.from)}-${String(check.to)} at ${check.severity} or above`;
}

// The overlap check compares every pair of paths in different blocks, so its
// cost grows with the square of their number. No real plan comes near these
// bounds; a reply past them fails instead of exhausting memory or time.
const maxPackageBlocks = 100;
const maxPlanPaths = 1000;

function planFailure(blocks: PackageBlock[], check: Extract<Check, { kind: "package-plan" }>): string | undefined {
  if (blocks.length < check.minPackages) return `${String(blocks.length)} package blocks, want at least ${String(check.minPackages)}`;
  if (blocks.length > maxPackageBlocks) return `${String(blocks.length)} package blocks, more than the ${String(maxPackageBlocks)} a plan may hold`;
  const missing = blocks.flatMap((block) => check.fields.filter((field) => !block.fields.get(field)).map((field) => `${block.id} has no ${field}`));
  if (missing.length > 0) return missing.join("; ");
  const paths = blocks.map((block) => ({ id: block.id, patterns: pathPatterns(block.fields.get(check.pathsField) ?? "") }));
  const empty = paths.find((entry) => entry.patterns.length === 0);
  if (empty !== undefined) return `${empty.id}: no paths in ${check.pathsField}`;
  const count = paths.reduce((sum, entry) => sum + entry.patterns.length, 0);
  if (count > maxPlanPaths) return `${String(count)} paths across the plan, more than the ${String(maxPlanPaths)} a plan may hold`;
  return overlapFailure(paths);
}

// overlapFailure stops at the first clash and never builds the list of pairs.
function overlapFailure(paths: Array<{ id: string; patterns: string[] }>): string | undefined {
  for (const [i, left] of paths.entries()) {
    for (const right of paths.slice(i + 1)) {
      const clash = firstClash(left.patterns, right.patterns);
      if (clash !== undefined) return `${left.id} and ${right.id} overlap at ${clash}`;
    }
  }
  return undefined;
}

function firstClash(left: string[], right: string[]): string | undefined {
  return left.find((a) => right.some((b) => overlaps(a, b)));
}

function sectionsFailure(content: string, headings: readonly string[]): string | undefined {
  const present = content
    .split(/\r?\n/)
    .map((line) => /^#{1,6}[ \t]+(.+)$/.exec(line)?.[1])
    .filter((text) => text !== undefined)
    .map(normalHeading);
  const missing = headings.filter((want) => !present.some((have) => startsWithWord(have, normalHeading(want))));
  return missing.length === 0 ? undefined : `missing headings: ${missing.join(", ")}`;
}

// normalHeading lower-cases a heading and drops decoration and numbering:
// "## 2. **Acceptance criteria** ##" reads as "acceptance criteria".
function normalHeading(text: string): string {
  return text
    .replace(/[*_`]/g, "")
    .replace(/#+\s*$/, "")
    .replace(/^[0-9]+[.)]\s*/, "")
    .replace(/\s+/g, " ")
    .trim()
    .toLowerCase();
}

// startsWithWord: the heading is the wanted one, or begins with it followed by
// a non-word character ("Constraints (sizes)" for "Constraints").
function startsWithWord(heading: string, want: string): boolean {
  return heading === want || (heading.startsWith(want) && /^[^a-z0-9]/.test(heading.slice(want.length)));
}

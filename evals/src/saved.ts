// The report a re-score reads back: the JSON report a run wrote with
// --format json. Its strings came from the network once, and the file may
// have been edited since, so the parse is strict: every field present with
// its type and nothing else, outcomes from their list, at most the runs and
// checks a run can produce, each reply within the harness's cap, and the
// counts in step with the runs' flags. A case is named only by comparison
// with the names of evals/cases, never used to build a path.
import { maxRuns, maxTimeoutSeconds } from "./args.ts";
import type { CheckResult } from "./checks.ts";
import { maxResponseBytes } from "./client.ts";
import type { CheckRate, Header } from "./report.ts";
import type { RunResult } from "./runner.ts";

/** ReportError is a saved report that cannot be re-scored: the harness exits 2 and writes no report. */
export class ReportError extends Error {}

/** SavedCase is one case of a saved report, with the pass counts it recorded. */
export interface SavedCase {
  name: string;
  role: string;
  systemChars: number;
  userChars: number;
  rates: CheckRate[];
  runs: RunResult[];
}

/** SavedReport is a parsed saved report. */
export interface SavedReport {
  header: Header;
  stopped: string | undefined;
  cases: SavedCase[];
}

/** maxChecks is the most checks a case may hold. */
export const maxChecks = 50;

const outcomes: ReadonlyArray<RunResult["outcome"]> = ["reply", "failed", "unreachable"];
const encoder = new TextEncoder();

type Fields = Record<string, unknown>;

/** parseSavedReport parses the report's text; caseNames are the cases evals/cases holds. */
export function parseSavedReport(source: string, caseNames: readonly string[]): SavedReport {
  let value: unknown;
  try {
    value = JSON.parse(source);
  } catch {
    throw new ReportError("the report is not valid JSON");
  }
  const top = fields(value, "the report", ["model", "endpoint", "runsPerCase", "timeoutSeconds", "bodyExtra", "stopped", "cases"]);
  const runs = whole(top["runsPerCase"], "runsPerCase", 1, maxRuns);
  const seconds = top["timeoutSeconds"];
  if (typeof seconds !== "number" || !(seconds > 0 && seconds <= maxTimeoutSeconds)) {
    throw new ReportError(`timeoutSeconds must be a number above 0, at most ${String(maxTimeoutSeconds)}`);
  }
  const header: Header = {
    model: text(top["model"], "model"),
    endpoint: text(top["endpoint"], "endpoint"),
    runs,
    timeoutMs: Math.round(seconds * 1000),
    bodyExtra: optionalText(top["bodyExtra"], "bodyExtra"),
  };
  const cases = list(top["cases"], "cases", caseNames.length).map((item, i) => savedCase(item, `cases[${String(i)}]`, caseNames, runs));
  const repeated = cases.find((c, i) => cases.findIndex((other) => other.name === c.name) !== i);
  if (repeated !== undefined) throw new ReportError(`case ${JSON.stringify(repeated.name)} appears twice`);
  return { header, stopped: optionalText(top["stopped"], "stopped"), cases };
}

function savedCase(value: unknown, at: string, caseNames: readonly string[], runsPerCase: number): SavedCase {
  const c = fields(value, at, ["name", "role", "systemChars", "userChars", "checks", "runs"]);
  const name = text(c["name"], `${at}.name`);
  if (!caseNames.includes(name)) throw new ReportError(`${at}: case ${JSON.stringify(name)} is not one of the cases in evals/cases`);
  const where = `${at} (${name})`;
  const rates = list(c["checks"], `${where}.checks`, maxChecks).map((item, i) => rate(item, `${where}.checks[${String(i)}]`));
  const runs = list(c["runs"], `${where}.runs`, runsPerCase).map((item, i) => savedRun(item, `${where}.runs[${String(i)}]`, i + 1));
  inStep(where, rates, runs);
  return { name, role: text(c["role"], `${where}.role`), systemChars: count(c["systemChars"], `${where}.systemChars`), userChars: count(c["userChars"], `${where}.userChars`), rates, runs };
}

function rate(value: unknown, at: string): CheckRate {
  const r = fields(value, at, ["name", "passed", "runs"]);
  return { name: text(r["name"], `${at}.name`), passed: count(r["passed"], `${at}.passed`), runs: count(r["runs"], `${at}.runs`) };
}

function savedRun(value: unknown, at: string, number: number): RunResult {
  if (!hasText(value)) throw new ReportError(`${at}: no reply text, so the run cannot be re-scored`);
  const r = fields(value, at, ["run", "outcome", "failure", "durationMs", "contentChars", "reasoningChars", "finishReason", "promptTokens", "completionTokens", "checks", "text"]);
  if (r["run"] !== number) throw new ReportError(`${at}: run must be ${String(number)}`);
  const outcome = outcomes.find((kind) => kind === r["outcome"]);
  if (outcome === undefined) throw new ReportError(`${at}: outcome must be one of ${outcomes.join(", ")}`);
  const failure = optionalText(r["failure"], `${at}.failure`);
  if ((outcome === "reply") !== (failure === undefined)) throw new ReportError(`${at}: a failure goes with every outcome but reply, and only with those`);
  return {
    run: number,
    outcome,
    failure,
    durationMs: count(r["durationMs"], `${at}.durationMs`),
    contentChars: count(r["contentChars"], `${at}.contentChars`),
    reasoningChars: count(r["reasoningChars"], `${at}.reasoningChars`),
    finishReason: optionalText(r["finishReason"], `${at}.finishReason`),
    promptTokens: optionalNumber(r["promptTokens"], `${at}.promptTokens`),
    completionTokens: optionalNumber(r["completionTokens"], `${at}.completionTokens`),
    checks: list(r["checks"], `${at}.checks`, maxChecks).map((item, i) => checkResult(item, `${at}.checks[${String(i)}]`)),
    text: replyText(r["text"], `${at}.text`),
  };
}

function hasText(value: unknown): boolean {
  return typeof value === "object" && value !== null && Object.hasOwn(value, "text") && (value as Fields)["text"] !== null;
}

function checkResult(value: unknown, at: string): CheckResult {
  const c = fields(value, at, ["name", "pass", "reason"]);
  if (typeof c["pass"] !== "boolean") throw new ReportError(`${at}.pass must be true or false`);
  return { name: text(c["name"], `${at}.name`), pass: c["pass"], reason: text(c["reason"], `${at}.reason`) };
}

// inStep holds the case's counts to its runs, as a run writes them: every
// run judged by the same checks in the same order, and each count the
// number of runs that passed it.
function inStep(at: string, rates: readonly CheckRate[], runs: readonly RunResult[]): void {
  const names = rates.map((r) => r.name);
  if (new Set(names).size !== names.length) throw new ReportError(`${at}: a check is counted twice`);
  for (const run of runs) {
    const judged = run.checks.map((c) => c.name);
    if (judged.length !== names.length || judged.some((name, i) => name !== names[i])) throw new ReportError(`${at}: run ${String(run.run)} was judged by other checks than the case counts`);
  }
  for (const r of rates) {
    const passed = runs.filter((run) => run.checks.some((c) => c.name === r.name && c.pass)).length;
    if (r.runs !== runs.length || r.passed !== passed) throw new ReportError(`${at}: the count for ${JSON.stringify(r.name)} does not match its runs`);
  }
}

// fields reads a JSON object that holds exactly the names: a missing field
// and one the format does not have (a "__proto__" key included) are errors.
function fields(value: unknown, at: string, names: readonly string[]): Fields {
  if (typeof value !== "object" || value === null || Array.isArray(value)) throw new ReportError(`${at} must be a JSON object`);
  const unknown = Object.keys(value).find((key) => !names.includes(key));
  if (unknown !== undefined) throw new ReportError(`${at}: unknown field ${JSON.stringify(unknown)}`);
  const missing = names.find((name) => !Object.hasOwn(value, name));
  if (missing !== undefined) throw new ReportError(`${at}: no field ${JSON.stringify(missing)}`);
  return value as Fields;
}

function list(value: unknown, at: string, max: number): unknown[] {
  if (!Array.isArray(value)) throw new ReportError(`${at} must be a list`);
  if (value.length > max) throw new ReportError(`${at} holds ${String(value.length)} entries, more than the ${String(max)} a run writes`);
  return value;
}

function text(value: unknown, at: string): string {
  if (typeof value !== "string") throw new ReportError(`${at} must be a string`);
  return value;
}

function optionalText(value: unknown, at: string): string | undefined {
  return value === null ? undefined : text(value, at);
}

function replyText(value: unknown, at: string): string {
  const reply = text(value, at);
  if (encoder.encode(reply).length > maxResponseBytes) throw new ReportError(`${at} is larger than ${String(maxResponseBytes)} bytes, the harness's cap on a reply`);
  return reply;
}

function count(value: unknown, at: string): number {
  return whole(value, at, 0, Number.MAX_SAFE_INTEGER);
}

function whole(value: unknown, at: string, min: number, max: number): number {
  if (!Number.isSafeInteger(value) || (value as number) < min || (value as number) > max) {
    throw new ReportError(`${at} must be a whole number from ${String(min)} to ${String(max)}`);
  }
  return value as number;
}

function optionalNumber(value: unknown, at: string): number | undefined {
  if (value === null) return undefined;
  if (typeof value !== "number" || !Number.isFinite(value)) throw new ReportError(`${at} must be a number or null`);
  return value;
}

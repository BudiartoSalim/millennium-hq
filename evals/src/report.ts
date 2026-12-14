// The report: each case's pass rate per check, and per run the content's
// length beside the reasoning's and the request's duration. Every string
// that came from outside (replies, error bodies, status texts, case names,
// the --body-extra file) is made printable first; the key is redacted.
import type { CaseResult, Results, RunResult } from "./runner.ts";
import { excerpt, printable } from "./sanitize.ts";

/** excerptBytes caps each reply excerpt in the text report. */
export const excerptBytes = 4096;

/** Header is what the run was: model, endpoint and settings. */
export interface Header {
  model: string;
  endpoint: string;
  runs: number;
  timeoutMs: number;
  bodyExtra: string | undefined;
}

/** CheckRate is one check's pass count over a case's runs. */
export interface CheckRate {
  name: string;
  passed: number;
  runs: number;
}

/** rates counts the runs each check passed. */
export function rates(c: CaseResult): CheckRate[] {
  return c.checkNames.map((name) => ({
    name,
    passed: c.runs.filter((run) => run.checks.some((check) => check.name === name && check.pass)).length,
    runs: c.runs.length,
  }));
}

/** renderText is the report for people: stderr, model output excerpted and marked. */
export function renderText(header: Header, results: Results, secret: string | undefined): string {
  const clean = (text: string) => printable(text, secret);
  const lines = [
    `evals: model ${clean(header.model)} at ${clean(header.endpoint)}, ${String(header.runs)} runs per case, timeout ${String(header.timeoutMs / 1000)} s`,
    `body extra: ${header.bodyExtra === undefined ? "none" : clean(header.bodyExtra)}`,
  ];
  for (const c of results.cases) lines.push("", ...caseLines(c, clean));
  lines.push("");
  if (results.stopped !== undefined) lines.push(`stopped early: ${clean(results.stopped)}`);
  const runs = results.cases.flatMap((c) => c.runs);
  const failed = runs.filter((run) => run.outcome !== "reply").length;
  lines.push(`${String(results.cases.length)} cases, ${String(runs.length)} runs, ${String(failed)} without a usable reply`);
  return clean(lines.join("\n") + "\n");
}

function caseLines(c: CaseResult, clean: (text: string) => string): string[] {
  const lines = [`case ${clean(c.name)} (${clean(c.role)}): system prompt ${String(c.systemChars)} chars, task ${String(c.userChars)} chars`];
  for (const run of c.runs) lines.push(`  run ${String(run.run)}: ${runLine(run, clean)}`);
  const width = Math.max(...c.checkNames.map((name) => name.length), 5);
  lines.push(`  ${"check".padEnd(width)}  passed  rate`);
  for (const rate of rates(c)) {
    const percent = rate.runs === 0 ? 0 : Math.round((100 * rate.passed) / rate.runs);
    lines.push(`  ${rate.name.padEnd(width)}  ${`${String(rate.passed)}/${String(rate.runs)}`.padEnd(6)}  ${String(percent)}%`);
  }
  for (const run of c.runs.filter((r) => r.checks.some((check) => !check.pass))) lines.push(...failureLines(run, clean));
  return lines;
}

function runLine(run: RunResult, clean: (text: string) => string): string {
  const seconds = `${(run.durationMs / 1000).toFixed(1)} s`;
  if (run.failure !== undefined) return `${seconds}, failed: ${clean(run.failure)}`;
  const parts = [seconds, `content ${String(run.contentChars)} chars`, `reasoning ${String(run.reasoningChars)} chars`];
  if (run.finishReason !== undefined) parts.push(`finish ${clean(run.finishReason)}`);
  if (run.promptTokens !== undefined && run.completionTokens !== undefined) {
    parts.push(`tokens ${String(run.promptTokens)} in, ${String(run.completionTokens)} out`);
  }
  return parts.join(", ");
}

// failureLines shows why a run's checks failed, and the start of what the
// model (or the endpoint) said, each line marked so that nothing in it can
// pass for the report's own text.
function failureLines(run: RunResult, clean: (text: string) => string): string[] {
  const lines = [`  run ${String(run.run)} failed checks:`];
  for (const check of run.checks.filter((c) => !c.pass)) lines.push(`    ${check.name}: ${clean(check.reason)}`);
  if (run.text === "") return lines;
  const cut = excerpt(clean(run.text), excerptBytes);
  const size = cut.cut ? `the first ${String(excerptBytes)} of ${String(cut.bytes)} bytes` : `${String(cut.bytes)} bytes`;
  const source = run.outcome === "reply" ? "model output" : "response body";
  lines.push(`    --- ${source}, run ${String(run.run)}, ${size} ---`);
  lines.push(...cut.text.split("\n").map((line) => `    | ${line}`));
  lines.push(`    --- end of ${source}, run ${String(run.run)} ---`);
  return lines;
}

/**
 * renderComparison is the text summary of a re-score: each case's check pass
 * counts as the saved report recorded them and as re-scored. A check the
 * case no longer has shows "-" as re-scored, a new one "-" as saved.
 */
export function renderComparison(file: string, results: Results, saved: ReadonlyMap<string, readonly CheckRate[]>, secret: string | undefined): string {
  const clean = (text: string) => printable(text, secret);
  const lines = [`re-scored ${clean(file)} with the checks in evals/cases; no request was sent`, "check pass counts, as saved and as re-scored:"];
  for (const c of results.cases) lines.push("", ...comparisonLines(c, saved.get(c.name) ?? [], clean));
  return clean(lines.join("\n") + "\n");
}

function comparisonLines(c: CaseResult, saved: readonly CheckRate[], clean: (text: string) => string): string[] {
  const now = rates(c);
  const fraction = (rate: CheckRate | undefined) => (rate === undefined ? "-" : `${String(rate.passed)}/${String(rate.runs)}`);
  const rows = [
    ...now.map((rate) => [rate.name, fraction(saved.find((old) => old.name === rate.name)), fraction(rate)]),
    ...saved.filter((old) => !now.some((rate) => rate.name === old.name)).map((old) => [clean(old.name), fraction(old), "-"]),
  ];
  const width = Math.max(...rows.map(([name]) => (name ?? "").length), 5);
  const line = (cells: string[]) => `  ${(cells[0] ?? "").padEnd(width)}  ${(cells[1] ?? "").padEnd(5)}  ${cells[2] ?? ""}`;
  return [`case ${clean(c.name)}`, line(["check", "saved", "re-scored"]), ...rows.map(line)];
}

/** renderJson is the report for programs: stdout, every string printable, replies in full. */
export function renderJson(header: Header, results: Results, secret: string | undefined): string {
  const clean = (text: string | undefined) => (text === undefined ? null : printable(text, secret));
  const report = {
    model: clean(header.model),
    endpoint: clean(header.endpoint),
    runsPerCase: header.runs,
    timeoutSeconds: header.timeoutMs / 1000,
    bodyExtra: clean(header.bodyExtra),
    stopped: clean(results.stopped),
    cases: results.cases.map((c) => ({
      name: clean(c.name),
      role: clean(c.role),
      systemChars: c.systemChars,
      userChars: c.userChars,
      checks: rates(c),
      runs: c.runs.map((run) => ({
        run: run.run,
        outcome: run.outcome,
        failure: clean(run.failure),
        durationMs: run.durationMs,
        contentChars: run.contentChars,
        reasoningChars: run.reasoningChars,
        finishReason: clean(run.finishReason),
        promptTokens: run.promptTokens ?? null,
        completionTokens: run.completionTokens ?? null,
        checks: run.checks.map((check) => ({ name: check.name, pass: check.pass, reason: clean(check.reason) })),
        text: clean(run.text),
      })),
    })),
  };
  return printable(JSON.stringify(report, null, 2), secret) + "\n";
}

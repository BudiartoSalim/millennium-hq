// Re-scoring: the replies a saved report holds, judged again by the current
// checks of their cases, without a request. A run that ended without a
// reply stays as it was and fails every check, as a live run records it,
// whatever the saved report says it passed.
import type { Case } from "./cases.ts";
import type { CheckRate, Header } from "./report.ts";
import { failedRun, judgeReply, type CaseResult, type Results, type RunResult } from "./runner.ts";
import type { SavedCase, SavedReport } from "./saved.ts";

/** Rescored is the re-scored report, and the pass counts each case had as saved, by case name. */
export interface Rescored {
  header: Header;
  results: Results;
  saved: Map<string, CheckRate[]>;
}

/** rescore judges every saved run again; load gives the current case of a name the report holds. */
export function rescore(report: SavedReport, load: (name: string) => Case, secret: string | undefined): Rescored {
  const cases = report.cases.map((saved) => rescoreCase(saved, load(saved.name), secret));
  const saved = new Map(report.cases.map((c) => [c.name, c.rates]));
  return { header: report.header, results: { cases, stopped: report.stopped }, saved };
}

function rescoreCase(saved: SavedCase, c: Case, secret: string | undefined): CaseResult {
  return {
    name: saved.name,
    role: saved.role,
    checkNames: c.checks.map((check) => check.name),
    systemChars: saved.systemChars,
    userChars: saved.userChars,
    runs: saved.runs.map((run) => rescoreRun(run, c, secret)),
  };
}

function rescoreRun(run: RunResult, c: Case, secret: string | undefined): RunResult {
  const checks = run.outcome === "reply" ? judgeReply(c.checks, run.text, secret) : failedRun(c.checks, run.failure ?? "");
  return { ...run, checks };
}

// Runs the cases, one request at a time: the endpoint this is for serves one
// request at a time, and a second one would only queue and skew durations.
import type { Case } from "./cases.ts";
import { evaluate, failAll, type Check, type CheckResult } from "./checks.ts";
import { send, type Outcome, type Transport } from "./client.ts";
import { printable } from "./sanitize.ts";

/** Planned is a loaded case with its system prompt. */
export interface Planned {
  case: Case;
  system: string;
}

/** Settings are what every request of a run shares. */
export interface Settings {
  url: string;
  key: string | undefined;
  model: string;
  runs: number;
  timeoutMs: number;
  bodyExtra: Record<string, unknown> | undefined;
}

/** RunResult is one request and the checks' verdicts on its reply. */
export interface RunResult {
  run: number;
  outcome: Outcome["kind"];
  /** Why the run got no usable reply. */
  failure: string | undefined;
  durationMs: number;
  contentChars: number;
  reasoningChars: number;
  finishReason: string | undefined;
  promptTokens: number | undefined;
  completionTokens: number | undefined;
  /** The reply's content, or the body of a failed response. */
  text: string;
  checks: CheckResult[];
}

/** CaseResult is a case's runs. */
export interface CaseResult {
  name: string;
  role: string;
  checkNames: string[];
  systemChars: number;
  userChars: number;
  runs: RunResult[];
}

/** Results are every case run, and why the harness stopped early, if it did. */
export interface Results {
  cases: CaseResult[];
  stopped: string | undefined;
}

/** runCases runs each case settings.runs times, in order. It stops at an unreachable endpoint; a failed run, a timeout included, does not stop it. */
export async function runCases(planned: readonly Planned[], settings: Settings, transport: Transport, progress: (line: string) => void): Promise<Results> {
  const cases: CaseResult[] = [];
  for (const { case: c, system } of planned) {
    const user = userMessage(c);
    const result: CaseResult = {
      name: c.name,
      role: `${c.role.kind} ${c.role.name}`,
      checkNames: c.checks.map((check) => check.name),
      systemChars: chars(system),
      userChars: chars(user),
      runs: [],
    };
    cases.push(result);
    const body = requestBody(settings, system, user);
    for (let run = 1; run <= settings.runs; run++) {
      const outcome = await send(transport, { url: settings.url, key: settings.key, body, timeoutMs: settings.timeoutMs });
      result.runs.push(judge(c, run, outcome, settings.key));
      progress(`${c.name} run ${String(run)}/${String(settings.runs)}: ${summary(outcome)}`);
      if (outcome.kind === "unreachable") return { cases, stopped: outcome.reason };
    }
  }
  return { cases, stopped: undefined };
}

/** completed says whether every run got a usable reply. */
export function completed(results: Results): boolean {
  return results.stopped === undefined && results.cases.every((c) => c.runs.every((run) => run.outcome === "reply"));
}

/** userMessage is the task followed by the files it inlines. */
export function userMessage(c: Case): string {
  const files = c.files.map((file) => `<file path="${file.path}">\n${file.text.replace(/\n$/, "")}\n</file>`);
  return [c.task.trim(), ...files].join("\n\n");
}

/**
 * requestBody is the chat completion request. The --body-extra fields come
 * first; model, messages and stream are the harness's own.
 */
export function requestBody(settings: Settings, system: string, user: string): string {
  const fixed: Array<[string, unknown]> = [
    ["model", settings.model],
    ["messages", [{ role: "system", content: system }, { role: "user", content: user }]],
    ["stream", false],
  ];
  return JSON.stringify(Object.fromEntries([...Object.entries(settings.bodyExtra ?? {}), ...fixed]));
}

/**
 * judgeReply judges a reply by the checks as the report saves it: control
 * characters escaped and the key redacted. A run and a re-score of its
 * report so judge the same text and reach the same verdicts.
 */
export function judgeReply(checks: readonly Check[], content: string, secret: string | undefined): CheckResult[] {
  const saved = printable(content, secret);
  return checks.map((check) => evaluate(check, saved));
}

/** failedRun is the verdict on a run without a usable reply: every check fails, so a timeout or a cut reply never passes a not-matches check. */
export function failedRun(checks: readonly Check[], failure: string): CheckResult[] {
  return failAll(checks, `the run failed: ${failure}`);
}

// judge scores a run.
function judge(c: Case, run: number, outcome: Outcome, secret: string | undefined): RunResult {
  const base = { run, outcome: outcome.kind, durationMs: outcome.durationMs, finishReason: undefined, promptTokens: undefined, completionTokens: undefined };
  if (outcome.kind !== "reply") {
    const text = outcome.kind === "failed" ? outcome.body : "";
    return { ...base, failure: outcome.reason, contentChars: 0, reasoningChars: 0, text, checks: failedRun(c.checks, outcome.reason) };
  }
  const { reply } = outcome;
  return {
    ...base,
    failure: undefined,
    contentChars: chars(reply.content),
    reasoningChars: chars(reply.reasoning),
    finishReason: reply.finishReason,
    promptTokens: reply.promptTokens,
    completionTokens: reply.completionTokens,
    text: reply.content,
    checks: judgeReply(c.checks, reply.content, secret),
  };
}

function summary(outcome: Outcome): string {
  const seconds = `${(outcome.durationMs / 1000).toFixed(1)} s`;
  return outcome.kind === "reply" ? seconds : `${seconds}, failed: ${outcome.reason}`;
}

/** chars counts characters (code points), not UTF-16 units. */
export function chars(text: string): number {
  return Array.from(text).length;
}

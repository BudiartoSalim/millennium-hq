// The eval harness: runs single-reply cases for millennium's roles against an
// OpenAI-compatible endpoint and reports each case's pass rate per check.
//
//   node evals/src/main.ts --endpoint URL --model NAME [--case GLOB] [--runs N]
//                          [--body-extra FILE] [--format text|json] [--timeout SECONDS]
//   node evals/src/main.ts --rescore REPORT [--format text|json]
//
// Exit 0: every run got a usable reply, whether or not checks passed.
// Exit 2: it could not run: a bad argument, a malformed case, an agent or
// skill that does not exist, or an endpoint no connection could be made to,
// which stops the harness at once; or a run that timed out, was cut at the
// size cap, got a non-200 status or a malformed reply, or broke off, which
// fails that run while the harness goes on with the next.
// --rescore judges the replies of a saved --format json report again with
// the current checks and sends no request: exit 0 once it is re-scored,
// exit 2 with no report when the file cannot be read or is not a report.
// Model output is data: it is never executed, imported or written to a file.
import { lstatSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { chatURL, parseCommand, usage, UsageError, type Options, type RescoreOptions } from "./args.ts";
import { loadCase, selectCases } from "./cases.ts";
import type { Transport } from "./client.ts";
import { CaseError } from "./files.ts";
import { agentPrompt, PromptError, skillPrompt } from "./prompt.ts";
import { renderComparison, renderJson, renderText, type Header } from "./report.ts";
import { rescore } from "./rescore.ts";
import { completed, runCases, type Planned } from "./runner.ts";
import { parseSavedReport, ReportError } from "./saved.ts";
import { readReportFile } from "./savedfile.ts";
import { printable } from "./sanitize.ts";
import { nodeTransport } from "./transport.ts";

/** Environment is everything main needs from the machine. */
export interface Environment {
  args: readonly string[];
  env: Record<string, string | undefined>;
  pluginRoot: string;
  casesRoot: string;
  transport: Transport;
  stdout(text: string): void;
  stderr(text: string): void;
}

const maxBodyExtraBytes = 64 * 1024;
const reservedFields = ["model", "messages", "stream"];

/** main runs the harness and returns the exit status. */
export async function main(environment: Environment): Promise<number> {
  const key = environment.env["MILLENNIUM_EVAL_API_KEY"] || undefined;
  try {
    return await run(environment, key);
  } catch (error) {
    const known = error instanceof UsageError || error instanceof CaseError || error instanceof PromptError || error instanceof ReportError;
    const message = error instanceof Error ? error.message : String(error);
    environment.stderr(printable(`evals: ${known ? "" : "unexpected error: "}${message}\n`, key));
    if (error instanceof UsageError) environment.stderr("run with --help for the usage\n");
    return 2;
  }
}

async function run(environment: Environment, key: string | undefined): Promise<number> {
  const command = parseCommand(environment.args);
  if (command.mode === "rescore") return rescoreReport(environment, command.options, key);
  const options = command.options;
  if (options.help) {
    environment.stderr(usage);
    return 0;
  }
  const url = chatURL(options.endpoint, key);
  const bodyExtra = options.bodyExtraFile === undefined ? undefined : readBodyExtra(options.bodyExtraFile);
  const planned = plan(environment, options.caseGlob);
  const progress = (line: string) => environment.stderr(printable(`evals: ${line}\n`, key));
  const settings = { url, key, model: options.model, runs: options.runs, timeoutMs: options.timeoutMs, bodyExtra };
  const results = await runCases(planned, settings, environment.transport, progress);
  const header: Header = { model: options.model, endpoint: url, runs: options.runs, timeoutMs: options.timeoutMs, bodyExtra: json(bodyExtra) };
  if (options.format === "json") environment.stdout(renderJson(header, results, key));
  else environment.stderr(renderText(header, results, key));
  return completed(results) ? 0 : 2;
}

// rescoreReport reads, checks and re-scores the whole report before it
// writes anything, so a report that fails any check produces no output.
// The transport is never touched.
function rescoreReport(environment: Environment, options: RescoreOptions, key: string | undefined): number {
  const names = selectCases(environment.casesRoot, "*");
  const report = inReport(options.file, () => parseSavedReport(readReportFile(options.file), names));
  const rescored = rescore(report, (name) => named(name, CaseError, () => loadCase(environment.casesRoot, name)), key);
  if (options.format === "json") environment.stdout(renderJson(rescored.header, rescored.results, key));
  else environment.stderr(renderText(rescored.header, rescored.results, key) + "\n" + renderComparison(options.file, rescored.results, rescored.saved, key));
  return 0;
}

function inReport<T>(file: string, step: () => T): T {
  try {
    return step();
  } catch (error) {
    if (error instanceof ReportError) throw new ReportError(`--rescore ${file}: ${error.message}`);
    throw error;
  }
}

// plan loads every selected case and builds its prompt, so that a malformed
// case or a missing agent stops the harness before the first request.
function plan(environment: Environment, glob: string): Planned[] {
  const names = selectCases(environment.casesRoot, glob);
  if (names.length === 0) throw new UsageError(`no case matches --case ${glob}`);
  return names.map((name) => {
    const c = named(name, CaseError, () => loadCase(environment.casesRoot, name));
    const build = c.role.kind === "agent" ? agentPrompt : skillPrompt;
    return { case: c, system: named(name, PromptError, () => build(environment.pluginRoot, c.role.name)) };
  });
}

// named runs one step of planning a case and puts the case's name in front of
// any error it throws, as the given type: a case file or definition that
// cannot be read is as unusable as a malformed one.
function named<T>(name: string, type: typeof CaseError | typeof PromptError, step: () => T): T {
  try {
    return step();
  } catch (error) {
    throw new type(`case ${name}: ${error instanceof Error ? error.message : String(error)}`);
  }
}

/** readBodyExtra reads the --body-extra file: a JSON object that names none of the harness's own fields. */
export function readBodyExtra(path: string): Record<string, unknown> {
  const stat = lstatSync(path, { throwIfNoEntry: false });
  if (stat === undefined || !stat.isFile()) throw new UsageError("--body-extra must name a regular file");
  if (stat.size > maxBodyExtraBytes) throw new UsageError(`--body-extra is larger than ${String(maxBodyExtraBytes)} bytes`);
  let value: unknown;
  try {
    value = JSON.parse(readFileSync(path, "utf8"));
  } catch {
    throw new UsageError("--body-extra is not valid JSON");
  }
  if (typeof value !== "object" || value === null || Array.isArray(value)) throw new UsageError("--body-extra must hold a JSON object");
  const reserved = Object.keys(value).find((field) => reservedFields.includes(field));
  if (reserved !== undefined) throw new UsageError(`--body-extra must not set ${reserved}: the harness sets it`);
  return value as Record<string, unknown>;
}

function json(value: Record<string, unknown> | undefined): string | undefined {
  return value === undefined ? undefined : JSON.stringify(value);
}

/** processEnvironment is the real machine: this checkout's plugin and cases, the node:http transport, and the process's streams. */
export function processEnvironment(): Environment {
  return {
    args: process.argv.slice(2),
    env: process.env,
    pluginRoot: fileURLToPath(new URL("../../plugin", import.meta.url).href),
    casesRoot: fileURLToPath(new URL("../cases", import.meta.url).href),
    transport: nodeTransport,
    stdout: (text) => process.stdout.write(text),
    stderr: (text) => process.stderr.write(text),
  };
}

// Node before 24.2 has no import.meta.main: running the harness there must
// not exit 0 having done nothing, so only an explicit false skips it.
if (import.meta.main !== false) process.exitCode = await main(processEnvironment());

// Runs `millennium-code-qc hook` through the plugin's launcher, which
// verifies the locked engine release before running it, and reads its answer.
import type { HookEvent, HookEventName } from "./hook-event.ts";
import type { Usage } from "./pi-api.ts";
import { tail, type RunProcess } from "./process.ts";

/**
 * How long each kind of event may take, as in plugin/hooks/hooks.json. The
 * engine keeps every budget below these by a margin, and checks it
 * (TestBudgetsAreBelowTheHarnessTimeouts): an event may not time out here
 * unless the engine has a budget for it, so the observe events' timeout is
 * here only where the engine has one — PostToolUse, 6 s of budget and a 4 s
 * margin. MessageEnd, which has no budget of its own, takes otherTimeoutMs.
 */
export const timeouts = { PreToolUse: 30_000, Stop: 600_000, SessionStart: 120_000, PostToolUse: 10_000 } as const;

// The timeout of an event the map does not name: above the engine's smallest
// budget (otherBudget, 20 s) with slack for the launcher's start, so the
// engine's watchdog answers before the launcher is cut.
const otherTimeoutMs = 25_000;

/** timeoutFor is how long an event may take: the timeouts map's value, or otherTimeoutMs for an event it does not name. */
export function timeoutFor(name: HookEventName): number {
  for (const [event, ms] of Object.entries(timeouts)) {
    if (event === name) return ms;
  }
  return otherTimeoutMs;
}

/** Launch says how to start the launcher: a POSIX shell, the script, its environment. */
export interface Launch {
  shell: string;
  launcher: string;
  env: Record<string, string | undefined>;
}

/** EngineReply is the engine's JSON answer (absent when it had nothing to say), or why there is none. */
export type EngineReply = { ok: true; output: Record<string, unknown> | undefined } | { ok: false; message: string };

/** Engine sends hook events to the engine. */
export class Engine {
  private readonly run: RunProcess;
  private readonly launch: Launch;

  constructor(run: RunProcess, launch: Launch) {
    this.run = run;
    this.launch = launch;
  }

  /** command is the engine command for agents' shells, quoted for POSIX shells. */
  command(): string {
    return shellQuote(this.launch.launcher);
  }

  async hook(event: HookEvent, signal?: AbortSignal): Promise<EngineReply> {
    const result = await this.run(this.launch.shell, [this.launch.launcher, "hook"], {
      cwd: event.cwd,
      env: this.launch.env,
      input: JSON.stringify(event),
      timeoutMs: timeoutFor(event.hook_event_name),
      signal,
    });
    if (result.failure !== undefined) return { ok: false, message: `the engine ${result.failure}` };
    if (result.code !== 0) {
      return { ok: false, message: tail(result.stderr) || `the engine exited with status ${String(result.code)}` };
    }
    return parseReply(result.stdout);
  }
}

function parseReply(stdout: string): EngineReply {
  const text = stdout.trim();
  if (text === "") return { ok: true, output: undefined };
  try {
    const output: unknown = JSON.parse(text);
    if (isRecord(output)) return { ok: true, output };
  } catch {
    // reported below, with the output
  }
  return { ok: false, message: `the engine answered with unexpected output: ${tail(text, 300)}` };
}

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** field reads a string field of a JSON object, "" when it is missing. */
export function field(object: unknown, ...keys: string[]): string {
  let value: unknown = object;
  for (const key of keys) value = isRecord(value) ? value[key] : undefined;
  return typeof value === "string" ? value : "";
}

/** usageOf reads pi's token usage ({input, output, cacheRead, cacheWrite}) out of unknown JSON: undefined when it is not an object, each counter a whole, non-negative number. */
export function usageOf(value: unknown): Usage | undefined {
  if (!isRecord(value)) return undefined;
  return { input: count(value["input"]), output: count(value["output"]), cacheRead: count(value["cacheRead"]), cacheWrite: count(value["cacheWrite"]) };
}

// count is a JSON field as a whole, non-negative number: 0 when it is
// missing or malformed, so a copied counter is never one the engine drops.
function count(value: unknown): number {
  return typeof value === "number" && Number.isInteger(value) && value >= 0 ? value : 0;
}

/** shellQuote quotes a word for POSIX shells. */
export function shellQuote(word: string): string {
  return "'" + word.replaceAll("'", `'\\''`) + "'";
}

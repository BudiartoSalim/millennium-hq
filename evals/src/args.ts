// The command line: flags, their values, and the endpoint URL. The key never
// comes from a flag (it would show in the process list and shell history),
// only from MILLENNIUM_EVAL_API_KEY.

/** UsageError is a bad argument: the harness exits 2 before any request. */
export class UsageError extends Error {}

export type Format = "text" | "json";

/** Options are the parsed command line. */
export interface Options {
  help: boolean;
  endpoint: string;
  model: string;
  caseGlob: string;
  runs: number;
  bodyExtraFile: string | undefined;
  format: Format;
  timeoutMs: number;
}

/** RescoreOptions are a re-score's command line: the saved report, and the format to write. */
export interface RescoreOptions {
  file: string;
  format: Format;
}

/** Command is what the command line asks for: a run against an endpoint, or a re-score of a saved report. */
export type Command = { mode: "run"; options: Options } | { mode: "rescore"; options: RescoreOptions };

/** maxRuns is the most runs per case (--runs); a saved report holds no more. */
export const maxRuns = 100;
/** maxTimeoutSeconds is the longest --timeout, 24 hours; a saved report's timeoutSeconds is held to it too. */
export const maxTimeoutSeconds = 86_400;

export const usage = `usage: node evals/src/main.ts --endpoint URL --model NAME [--case GLOB] [--runs N]
                    [--body-extra FILE] [--format text|json] [--timeout SECONDS]
       node evals/src/main.ts --rescore REPORT [--format text|json]

  --endpoint URL      the server's base URL; requests go to URL/v1/chat/completions
  --model NAME        the model name sent in each request
  --case GLOB         the cases to run, by directory name (* and ?); default: all
  --runs N            runs per case, 1 to ${String(maxRuns)}; default 3
  --body-extra FILE   a JSON object merged into every request body
  --format text|json  text on stderr (default), or JSON on stdout
  --timeout SECONDS   per request, connection to last byte; default 300, at most ${String(maxTimeoutSeconds)} (24 h)
  --rescore REPORT    judge the replies a --format json report saved with the current checks;
                      sends no request, so it takes none of the flags above but --format

The key, if the endpoint needs one, comes from MILLENNIUM_EVAL_API_KEY.
`;

const runFlags = ["--endpoint", "--model", "--case", "--runs", "--body-extra", "--format", "--timeout"] as const;
const flags = [...runFlags, "--rescore"] as const;
type Flag = (typeof flags)[number];

// A re-score reads the saved report and sends nothing: every flag that
// shapes a request, or picks the cases to send, is refused beside it.
const requestFlags: readonly Flag[] = ["--endpoint", "--model", "--case", "--runs", "--timeout", "--body-extra"];

const isHelp = (args: readonly string[]) => args.includes("--help") || args.includes("-h");

/** parseCommand reads the command line: a re-score when --rescore is given, otherwise a run (or --help). */
export function parseCommand(args: readonly string[]): Command {
  if (isHelp(args) || !args.includes("--rescore")) return { mode: "run", options: parseArgs(args) };
  const values = readFlags(args, flags);
  const conflict = requestFlags.find((flag) => values.has(flag));
  if (conflict !== undefined) throw new UsageError(`--rescore cannot be combined with ${conflict}: a re-score judges a saved report and sends no request`);
  return { mode: "rescore", options: { file: required(values, "--rescore"), format: format(values.get("--format") ?? "text") } };
}

/** parseArgs reads a run's command line; anything it does not understand is a UsageError. */
export function parseArgs(args: readonly string[]): Options {
  if (isHelp(args)) return { ...defaults(), help: true };
  const values = readFlags(args, runFlags);
  return {
    help: false,
    endpoint: required(values, "--endpoint"),
    model: model(required(values, "--model")),
    caseGlob: caseGlob(values.get("--case") ?? "*"),
    runs: runs(values.get("--runs") ?? "3"),
    bodyExtraFile: values.get("--body-extra"),
    format: format(values.get("--format") ?? "text"),
    timeoutMs: timeout(values.get("--timeout") ?? "300"),
  };
}

function readFlags(args: readonly string[], known: readonly Flag[]): Map<Flag, string> {
  const values = new Map<Flag, string>();
  for (let i = 0; i < args.length; i += 2) {
    const flag = known.find((name) => name === args[i]);
    const value = args[i + 1];
    if (flag === undefined) throw new UsageError(`unknown argument ${JSON.stringify(args[i] ?? "")}`);
    if (values.has(flag)) throw new UsageError(`${flag} is given twice`);
    if (value === undefined || value.startsWith("--")) throw new UsageError(`${flag} needs a value`);
    values.set(flag, value);
  }
  return values;
}

function defaults(): Options {
  return { help: false, endpoint: "", model: "", caseGlob: "*", runs: 3, bodyExtraFile: undefined, format: "text", timeoutMs: 300_000 };
}

function required(values: Map<Flag, string>, flag: Flag): string {
  const value = values.get(flag);
  if (value === undefined || value === "") throw new UsageError(`${flag} is required`);
  return value;
}

function model(value: string): string {
  if (!/^[\x21-\x7e]{1,200}$/.test(value)) throw new UsageError("--model must be 1 to 200 printable ASCII characters without spaces");
  return value;
}

function caseGlob(value: string): string {
  if (!/^[a-z0-9*?-]+$/.test(value)) throw new UsageError("--case may hold only lower-case letters, digits, '-', '*' and '?'");
  return value;
}

function runs(value: string): number {
  const n = /^[0-9]{1,3}$/.test(value) ? Number(value) : NaN;
  if (!(n >= 1 && n <= maxRuns)) throw new UsageError(`--runs must be a whole number from 1 to ${String(maxRuns)}`);
  return n;
}

function format(value: string): Format {
  if (value !== "text" && value !== "json") throw new UsageError("--format must be text or json");
  return value;
}

function timeout(value: string): number {
  const seconds = /^[0-9]{1,5}(\.[0-9]{1,3})?$/.test(value) ? Number(value) : NaN;
  if (!(seconds > 0 && seconds <= maxTimeoutSeconds)) throw new UsageError(`--timeout must be a number of seconds above 0, at most ${String(maxTimeoutSeconds)}`);
  return Math.round(seconds * 1000);
}

/**
 * chatURL checks the endpoint and returns the chat completions URL. Only
 * http and https, no user name or password in the URL, and with a key only
 * https or a loopback host, so the key never crosses a network in the clear.
 * Error messages never repeat the URL: it may hold a password.
 */
export function chatURL(endpoint: string, key: string | undefined): string {
  let url: URL;
  try {
    url = new URL(endpoint);
  } catch {
    throw new UsageError("--endpoint is not a valid URL");
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") throw new UsageError("--endpoint must be an http: or https: URL");
  if (url.username !== "" || url.password !== "") {
    throw new UsageError("--endpoint must not hold a user name or password; give a key in MILLENNIUM_EVAL_API_KEY");
  }
  if (url.search !== "" || url.hash !== "") throw new UsageError("--endpoint must not hold a query or a fragment");
  if (key !== undefined && url.protocol === "http:" && !isLoopback(url.hostname)) {
    throw new UsageError("MILLENNIUM_EVAL_API_KEY is set, so --endpoint must be https or a loopback address (127.0.0.0/8, ::1, localhost)");
  }
  return url.origin + url.pathname.replace(/\/+$/, "") + "/v1/chat/completions";
}

// The URL parser has already normalised the host: 127.1 and 0x7f.0.0.1 read
// as 127.0.0.1, and an IPv6 host keeps its brackets.
function isLoopback(hostname: string): boolean {
  return hostname === "localhost" || hostname === "[::1]" || /^127\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}$/.test(hostname);
}

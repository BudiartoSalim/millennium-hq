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

export const usage = `usage: node evals/src/main.ts --endpoint URL --model NAME [--case GLOB] [--runs N]
                    [--body-extra FILE] [--format text|json] [--timeout SECONDS]

  --endpoint URL      the server's base URL; requests go to URL/v1/chat/completions
  --model NAME        the model name sent in each request
  --case GLOB         the cases to run, by directory name (* and ?); default: all
  --runs N            runs per case, 1 to 100; default 3
  --body-extra FILE   a JSON object merged into every request body
  --format text|json  text on stderr (default), or JSON on stdout
  --timeout SECONDS   per request, connection to last byte; default 300, at most 86400 (24 h)

The key, if the endpoint needs one, comes from MILLENNIUM_EVAL_API_KEY.
`;

const flags = ["--endpoint", "--model", "--case", "--runs", "--body-extra", "--format", "--timeout"] as const;
type Flag = (typeof flags)[number];

function isFlag(value: string): value is Flag {
  return (flags as readonly string[]).includes(value);
}

/** parseArgs reads the command line; anything it does not understand is a UsageError. */
export function parseArgs(args: readonly string[]): Options {
  if (args.includes("--help") || args.includes("-h")) return { ...defaults(), help: true };
  const values = new Map<Flag, string>();
  for (let i = 0; i < args.length; i += 2) {
    const flag = args[i] ?? "";
    const value = args[i + 1];
    if (!isFlag(flag)) throw new UsageError(`unknown argument ${JSON.stringify(flag)}`);
    if (values.has(flag)) throw new UsageError(`${flag} is given twice`);
    if (value === undefined || value.startsWith("--")) throw new UsageError(`${flag} needs a value`);
    values.set(flag, value);
  }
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
  if (!(n >= 1 && n <= 100)) throw new UsageError("--runs must be a whole number from 1 to 100");
  return n;
}

function format(value: string): Format {
  if (value !== "text" && value !== "json") throw new UsageError("--format must be text or json");
  return value;
}

function timeout(value: string): number {
  const seconds = /^[0-9]{1,5}(\.[0-9]{1,3})?$/.test(value) ? Number(value) : NaN;
  if (!(seconds > 0 && seconds <= 86_400)) throw new UsageError("--timeout must be a number of seconds above 0, at most 86400");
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

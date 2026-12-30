// Runs a program without a shell, with explicit arguments, bounded output,
// a timeout and cancellation: the one place the extension starts processes.
import { spawn } from "node:child_process";

/** The output an accumulating run keeps, and one line of a streaming run: past it the run fails. */
export const maxOutput = 8 << 20;

/** A streaming run keeps the end of its stdout, at most this much, for failure diagnostics. */
export const tailKeep = 64 << 10;

export interface RunOptions {
  cwd: string;
  env: Record<string, string | undefined>;
  /** Written to stdin, which is then closed. */
  input?: string;
  timeoutMs: number;
  signal?: AbortSignal | undefined;
  /** Called with each complete stdout line, for programs that stream JSONL. */
  onLine?: (line: string) => void;
}

export interface ProcessResult {
  /** The exit status; null when the program did not exit normally. */
  code: number | null;
  stdout: string;
  stderr: string;
  /** Why the run failed before an exit status: start failure, timeout, cancel, too much output, a line too long. */
  failure?: string;
}

export type RunProcess = (command: string, args: readonly string[], options: RunOptions) => Promise<ProcessResult>;

/** runProcess is the real RunProcess. */
export const runProcess: RunProcess = (command, args, options) =>
  new Promise((resolve) => {
    const child = spawn(command, args, { cwd: options.cwd, env: options.env, stdio: ["pipe", "pipe", "pipe"], windowsHide: true });
    const out = new Collector(options.onLine);
    const err = new Collector(undefined);
    let failure: string | undefined;
    const stop = (why: string) => {
      failure ??= why;
      child.kill("SIGKILL");
    };
    const timer = setTimeout(() => stop(`timed out after ${options.timeoutMs / 1000}s`), options.timeoutMs);
    const onAbort = () => stop("cancelled");
    options.signal?.addEventListener("abort", onAbort, { once: true });
    if (options.signal?.aborted) onAbort();
    child.stdout?.on("data", (chunk) => {
      if (!out.add(chunk)) stop(out.overflow ?? "too much output");
    });
    child.stderr?.on("data", (chunk) => err.add(chunk) || stop("too much output"));
    child.stdin?.on("error", () => undefined); // a program that exits without reading its input
    child.stdin?.end(options.input ?? "");
    child.on("error", (error) => {
      failure ??= `could not start ${command}: ${error.message}`;
    });
    child.on("close", (code) => {
      clearTimeout(timer);
      options.signal?.removeEventListener("abort", onAbort);
      out.flush();
      failure ??= out.overflow; // a line completed by flush's leftover bytes fails the run only here
      const result: ProcessResult = { code: failure === undefined ? code : null, stdout: out.text, stderr: err.text };
      if (failure !== undefined) result.failure = failure;
      resolve(result);
    });
  });

/** Why a streaming line past the cap fails the run: static, so it carries none of the line's content. */
const lineTooLong = `a single stdout line longer than ${String(maxOutput)} characters`;

/** Collector keeps a stream's text and splits out lines. Without onLine it accumulates
 * everything up to maxOutput, past which add reports the output as too large; with onLine
 * it delivers each complete line and keeps only the last tailKeep of the text, so a
 * streaming run holds no more than the tail however long the stream. One line longer than
 * maxOutput fails the run closed instead of growing the line buffer without bound. */
class Collector {
  text = "";
  /** Why a streaming run failed on a line too long; set once, and never carries the line. */
  overflow: string | undefined;
  private pending = "";
  private readonly decoder = new TextDecoder();
  private readonly onLine: ((line: string) => void) | undefined;

  constructor(onLine: ((line: string) => void) | undefined) {
    this.onLine = onLine;
  }

  /** add returns false once the output is too large or a streaming line is too long. */
  add(chunk: Uint8Array): boolean {
    if (this.overflow !== undefined) return false;
    const text = this.decoder.decode(chunk, { stream: true });
    if (this.onLine === undefined) return this.accumulate(text);
    this.split(text);
    this.text = (this.text + text).slice(-tailKeep);
    return this.overflow === undefined;
  }

  flush(): void {
    if (this.overflow !== undefined) return;
    const rest = this.decoder.decode();
    if (this.onLine === undefined) {
      this.text += rest;
      return;
    }
    this.split(rest + "\n");
    this.text = (this.text + rest).slice(-tailKeep);
  }

  private accumulate(text: string): boolean {
    if (this.text.length + text.length > maxOutput) return false;
    this.text += text;
    return true;
  }

  private split(text: string): void {
    const lines = (this.pending + text).split("\n");
    this.pending = lines.pop() ?? "";
    for (const line of lines) {
      if (line.length > maxOutput) {
        this.overflow = lineTooLong;
        return; // stop delivering: the run fails closed on this line
      }
      if (line.trim() !== "") this.onLine?.(line);
    }
    if (this.pending.length > maxOutput) this.overflow = lineTooLong;
  }
}

/** tail is the end of a program's output, for messages. */
export function tail(text: string, max = 2000): string {
  const trimmed = text.trim();
  return trimmed.length <= max ? trimmed : "…" + trimmed.slice(-max);
}

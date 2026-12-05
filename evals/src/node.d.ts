// The Node.js APIs the harness and its tests use, declared here instead of
// depending on @types/node: the package has no dependencies beyond the
// TypeScript compiler. Signatures are narrowed to the calls the code makes;
// the tests run them against the real Node.js.

interface ImportMeta {
  url: string;
  /** Whether this module is the program's entry point; undefined before Node 24.2. */
  main: boolean | undefined;
}

interface AbortSignal {
  readonly aborted: boolean;
}

declare class AbortController {
  readonly signal: AbortSignal;
  abort(): void;
}

declare class URL {
  constructor(url: string, base?: string);
  readonly href: string;
  readonly protocol: string;
  readonly username: string;
  readonly password: string;
  readonly hostname: string;
  readonly origin: string;
  readonly pathname: string;
  readonly search: string;
  readonly hash: string;
}

declare class TextDecoder {
  constructor(label?: string, options?: { fatal?: boolean });
  decode(input?: Uint8Array, options?: { stream?: boolean }): string;
}

declare class TextEncoder {
  encode(input: string): Uint8Array;
}

declare function setTimeout(callback: () => void, ms: number): unknown;
declare function clearTimeout(timer: unknown): void;

interface ReadableStreamReadResult {
  done: boolean;
  value?: Uint8Array;
}

interface ReadableStreamDefaultReader {
  read(): Promise<ReadableStreamReadResult>;
  cancel(): Promise<void>;
}

interface FetchResponse {
  readonly status: number;
  readonly statusText: string;
  readonly body: { getReader(): ReadableStreamDefaultReader } | null;
}

interface FetchInit {
  method: "POST";
  headers: Record<string, string>;
  body: string;
  redirect: "error";
  signal: AbortSignal;
}

declare function fetch(url: string, init: FetchInit): Promise<FetchResponse>;

declare const process: {
  env: Record<string, string | undefined>;
  argv: string[];
  exitCode: number | undefined;
  cwd(): string;
  stdout: { write(text: string): boolean };
  stderr: { write(text: string): boolean };
};

declare module "node:fs" {
  interface Stats {
    readonly size: number;
    isFile(): boolean;
    isDirectory(): boolean;
    isSymbolicLink(): boolean;
  }
  interface Dirent {
    readonly name: string;
    isDirectory(): boolean;
    isSymbolicLink(): boolean;
  }
  export function readFileSync(path: string): Uint8Array;
  export function readFileSync(path: string, encoding: "utf8"): string;
  export function lstatSync(path: string, options: { throwIfNoEntry: false }): Stats | undefined;
  export function lstatSync(path: string): Stats;
  export function realpathSync(path: string): string;
  export function readdirSync(path: string, options: { withFileTypes: true }): Dirent[];
  export function readdirSync(path: string, options: { recursive: true }): string[];
  export function readdirSync(path: string): string[];
  export function mkdtempSync(prefix: string): string;
  export function mkdirSync(path: string, options: { recursive: true }): void;
  export function writeFileSync(path: string, data: string | Uint8Array): void;
  export function symlinkSync(target: string, path: string): void;
  export function cpSync(source: string, destination: string, options: { recursive: true }): void;
  export function rmSync(path: string, options: { recursive: true; force: true }): void;
}

declare module "node:path" {
  export const sep: string;
  export function join(...paths: string[]): string;
  export function resolve(...paths: string[]): string;
  export function relative(from: string, to: string): string;
  export function dirname(path: string): string;
}

declare module "node:url" {
  export function fileURLToPath(url: string): string;
}

declare module "node:os" {
  export function homedir(): string;
  export function tmpdir(): string;
}

declare module "node:http" {
  interface IncomingMessage {
    readonly method: string | undefined;
    readonly url: string | undefined;
    readonly headers: Record<string, string | string[] | undefined>;
    on(event: "data", listener: (chunk: Uint8Array) => void): this;
    on(event: "end", listener: () => void): this;
  }
  interface ServerResponse {
    writeHead(status: number, headers?: Record<string, string>): this;
    writeHead(status: number, statusText: string, headers?: Record<string, string>): this;
    flushHeaders(): void;
    write(chunk: string | Uint8Array): boolean;
    end(chunk?: string | Uint8Array): this;
    destroy(): void;
    on(event: "close", listener: () => void): this;
  }
  interface Server {
    listen(port: number, host: string, callback: () => void): this;
    address(): { address: string; port: number } | string | null;
    close(callback?: () => void): this;
    closeAllConnections(): void;
  }
  export function createServer(handler: (request: IncomingMessage, response: ServerResponse) => void): Server;
}

declare module "node:zlib" {
  export function gzipSync(data: string | Uint8Array): Uint8Array;
}

declare module "node:test" {
  export function test(name: string, fn: () => void | Promise<void>): void;
  export function after(fn: () => void | Promise<void>): void;
}

declare module "node:assert/strict" {
  interface Assert {
    equal(actual: unknown, expected: unknown, message?: string): void;
    notEqual(actual: unknown, expected: unknown, message?: string): void;
    deepEqual(actual: unknown, expected: unknown, message?: string): void;
    ok(value: unknown, message?: string): asserts value;
    match(value: string, pattern: RegExp, message?: string): void;
    doesNotMatch(value: string, pattern: RegExp, message?: string): void;
    throws(fn: () => unknown, pattern?: RegExp | ((error: unknown) => boolean), message?: string): void;
    rejects(promise: Promise<unknown>, pattern?: RegExp): Promise<void>;
  }
  const assert: Assert;
  export default assert;
}

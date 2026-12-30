import assert from "node:assert/strict";
import { test } from "node:test";
import { maxOutput, runProcess, tail, tailKeep } from "./process.ts";

const node = process.execPath;
const options = { cwd: ".", env: process.env, timeoutMs: 10_000 };

test("runProcess passes stdin and returns the exit status and output", async () => {
  const script = "let s='';process.stdin.on('data',d=>s+=d).on('end',()=>{process.stdout.write('got '+s);process.stderr.write('e');process.exit(3)})";
  const result = await runProcess(node, ["-e", script], { ...options, input: "hello" });
  assert.deepEqual(result, { code: 3, stdout: "got hello", stderr: "e" });
});

test("runProcess streams complete stdout lines", async () => {
  const lines: string[] = [];
  const script = "process.stdout.write('a\\n\\nb');setTimeout(()=>process.stdout.write('c\\nd'),20)";
  const result = await runProcess(node, ["-e", script], { ...options, onLine: (line) => lines.push(line) });
  assert.equal(result.code, 0);
  assert.deepEqual(lines, ["a", "bc", "d"]);
});

test("runProcess fails a program that cannot start", async () => {
  const result = await runProcess("/nonexistent/program", [], options);
  assert.equal(result.code, null);
  assert.match(result.failure ?? "", /could not start \/nonexistent\/program/);
});

test("an accumulating run keeps the whole output up to maxOutput and fails past it", async () => {
  const script = `process.stdout.write("HEAD");const b='x'.repeat(1<<20);for(let i=0;i<${String((maxOutput >> 20) + 2)};i++)process.stdout.write(b)`;
  const result = await runProcess(node, ["-e", script], options);
  assert.equal(result.failure, "too much output");
  assert.ok(result.stdout.startsWith("HEAD"));
  assert.ok(result.stdout.length <= maxOutput);
});

test("a streaming run delivers every line and keeps only the tail, past maxOutput", async () => {
  const lines: string[] = [];
  // Ten 1 MiB lines: an accumulating run would have been killed for this much output.
  const script = `for (let i = 0; i < 10; i++) process.stdout.write("line-" + i + "-" + "x".repeat((1 << 20) - 7) + "\\n"); process.stdout.write("END\\n");`;
  const result = await runProcess(node, ["-e", script], { ...options, onLine: (line) => lines.push(line) });
  assert.equal(result.code, 0);
  assert.equal(result.failure, undefined);
  assert.equal(lines.length, 11);
  assert.deepEqual(lines.slice(0, 10).map((line) => line.slice(0, 7)), Array.from({ length: 10 }, (_, i) => `line-${String(i)}-`));
  assert.equal(lines[10], "END");
  assert.ok(result.stdout.length <= tailKeep);
  assert.ok(result.stdout.endsWith("END\n"));
});

test("a streaming run fails closed on a single line longer than maxOutput", async () => {
  const script = `process.stdout.write("MARKER" + "x".repeat(${String(maxOutput + 4096)}))`;
  const result = await runProcess(node, ["-e", script], { ...options, onLine: () => {} });
  assert.equal(result.code, null);
  assert.equal(result.failure, `a single stdout line longer than ${String(maxOutput)} characters`);
  assert.ok(!(result.failure ?? "").includes("MARKER"));
});

test("a streaming run fails closed when an over-cap line ends on a newline", async () => {
  const lines: string[] = [];
  // The first write leaves pending exactly at the cap, so the residual check cannot fire;
  // the newline in the second write completes the over-cap line.
  const script = `process.stdout.write("x".repeat(${String(maxOutput)}));process.stdout.write("end\\n")`;
  const result = await runProcess(node, ["-e", script], { ...options, onLine: (line) => lines.push(line) });
  assert.equal(result.code, null);
  assert.equal(result.failure, `a single stdout line longer than ${String(maxOutput)} characters`);
  assert.ok(lines.every((line) => line.length <= maxOutput), "the over-cap line is not delivered");
});

test("a streaming run fails closed on a line at the cap completed by a partial byte at EOF", async () => {
  const lines: string[] = [];
  // 0xe2 leads a three-byte UTF-8 sequence; at EOF the decoder completes the line with a
  // replacement character, past the cap, and flush must fail the run on it.
  const script = `process.stdout.write("x".repeat(${String(maxOutput)}));process.stdout.write(Buffer.from([0xe2]))`;
  const result = await runProcess(node, ["-e", script], { ...options, onLine: (line) => lines.push(line) });
  assert.equal(result.code, null);
  assert.equal(result.failure, `a single stdout line longer than ${String(maxOutput)} characters`);
  assert.ok(lines.every((line) => line.length <= maxOutput), "the over-cap line is not delivered");
});

test("a streaming run delivers lines of exactly maxOutput, terminated and unterminated", async () => {
  const lines: string[] = [];
  const script = `process.stdout.write("x".repeat(${String(maxOutput)}) + "\\n");process.stdout.write("y".repeat(${String(maxOutput)}))`;
  const result = await runProcess(node, ["-e", script], { ...options, onLine: (line) => lines.push(line) });
  assert.equal(result.code, 0);
  assert.equal(result.failure, undefined);
  assert.deepEqual(lines.map((line) => line.length), [maxOutput, maxOutput]);
});

test("the stderr cap, the timeout and cancellation fail closed in both modes", async () => {
  const cases: { name: string; script: string; timeoutMs: number; abort?: "before" | "during"; failure: string }[] = [
    { name: "stderr past the cap", script: `process.stderr.write("x".repeat(${String(maxOutput + 1)}))`, timeoutMs: 10_000, failure: "too much output" },
    { name: "timeout", script: "setTimeout(() => {}, 60000)", timeoutMs: 200, failure: "timed out after 0.2s" },
    { name: "cancel during the run", script: "setTimeout(() => {}, 60000)", timeoutMs: 10_000, abort: "during", failure: "cancelled" },
    { name: "cancel before the run", script: "setTimeout(() => {}, 60000)", timeoutMs: 10_000, abort: "before", failure: "cancelled" },
  ];
  const modes = [{ mode: "accumulating" }, { mode: "streaming", onLine: () => {} }];
  for (const { mode, onLine, c } of modes.flatMap((m) => cases.map((item) => ({ ...m, c: item })))) {
    const controller = new AbortController();
    if (c.abort === "before") controller.abort();
    if (c.abort === "during") setTimeout(() => controller.abort(), 50);
    const run = { cwd: ".", env: process.env, timeoutMs: c.timeoutMs, signal: controller.signal };
    const result = await runProcess(node, ["-e", c.script], onLine === undefined ? run : { ...run, onLine });
    assert.equal(result.code, null, `${mode}: ${c.name}`);
    assert.equal(result.failure, c.failure, `${mode}: ${c.name}`);
  }
});

test("tail keeps the end of long output", () => {
  assert.equal(tail("  short \n"), "short");
  assert.equal(tail("abcdef", 3), "…def");
});

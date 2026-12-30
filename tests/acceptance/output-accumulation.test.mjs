// docs/specs/agent-output-accumulation.md, AC-1 to AC-4 and SR-1 to SR-4:
// what the pi extension does with a streamed agent's output. The tests drive
// the extension through the events docs/pi.md lists and the millennium_agent
// tool, with lib/output-host.mjs standing in for pi as the session and as the
// agent children the tool starts. Every expectation comes from the spec; the
// children's behaviour comes from the plan, never from the extension's code.
//
// The spec's numbers: the child's stdout is capped at maxOutput (8 MiB) and
// the retained tail for a streaming run at tailKeep (64 KiB).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';

const HOST = path.join(import.meta.dirname, 'lib', 'output-host.mjs');
const MIB = 1024 * 1024;
const MAX_OUTPUT = 8 * MIB;

// Runs one millennium_agent session whose agent child behaves as `agent`, and
// returns the tool's result text plus what the child logged.
function agentRun(agent) {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'a.sh': '#!/bin/sh\necho a\n' });
  const dir = c.mkTemp('acc-output-');
  const env = c.isolatedEnv({
    HOME: c.mkTemp('acc-home-'),
    CLAUDE_PROJECT_DIR: undefined,
    MILLENNIUM_CODE_QC: c.engine(),
    ACCEPTANCE_OUTPUT_PLAN: JSON.stringify({ dir, tasks: [{ agent: 'qa-tester', task: 'the-task' }], agent }),
  });
  const extension = path.join(c.repoRoot, JSON.parse(c.committed('package.json')).pi.extensions[0]);
  const r = c.run(process.execPath, [HOST, extension], { cwd: repo, env, timeout: 120_000 });
  assert.equal(r.status, 0, `the session failed:\n${r.stderr.slice(0, 2000)}`);
  const saved = JSON.parse(fs.readFileSync(path.join(dir, 'result.json'), 'utf8'));
  assert.equal(saved.result?.threw, undefined, `the tool threw:\n${String(saved.result?.threw).slice(0, 2000)}`);
  const text = (saved.result?.content ?? []).map((part) => part.text ?? '').join('\n');
  assert.ok(text.trim(), `the tool returned no text:\n${JSON.stringify(saved.result).slice(0, 500)}`);
  const logged = (name) => {
    try { return fs.readFileSync(path.join(dir, name), 'utf8'); } catch { return undefined; }
  };
  return { text, wrote: logged('child-wrote.txt'), error: logged('child-error.txt'), session: logged('child-session.txt') };
}

test('output AC-1: a streaming run whose child writes past maxOutput in normal lines completes and is not failed for output size', () => {
  // The child writes past the 8 MiB cap in 1 KiB lines and exits 0. The
  // writes go through a pipe the parent reads, so a child that finishes them
  // has had every line consumed; a run killed for output size leaves the
  // child dead before it can log how much it wrote.
  const flood = MAX_OUTPUT + MIB;
  const { text, wrote } = agentRun({ stdoutBytes: flood, lineLen: 1023 });
  assert.doesNotMatch(text, /too much output/i, `the run was failed for output size:\n${text.slice(0, 400)}`);
  assert.doesNotMatch(text, /FAILED/, `the run did not complete when the child exited:\n${text.slice(0, 400)}`);
  assert.equal(wrote, String(flood), `the child did not finish its stream, so the run cut it short: wrote=${wrote}`);
});

test('output AC-3: when an agent run fails, the message names the run\'s session file', () => {
  // Both failure kinds the spec names: a non-zero exit and a failure.
  const cases = [
    ['a non-zero exit', { exitCode: 3 }],
    ['a failure (the stderr cap)', { stderrBytes: MAX_OUTPUT + MIB }],
  ];
  for (const [label, agent] of cases) {
    const { text, session } = agentRun(agent);
    assert.match(text, /FAILED/, `${label}: the run did not fail`);
    assert.ok(session, `${label}: the child never reported a session file`);
    assert.ok(text.includes(session), `${label}: the message does not name the session file ${session}:\n${text.slice(0, 600)}`);
  }
});

test('output AC-4/SR-2: the stderr cap still fails a streaming run with "too much output"', () => {
  // Unchanged by the spec: the stderr cap fails the run. (The timeout — 3 h —
  // and cancellation are not reachable in a black-box run; see the README.)
  const { text } = agentRun({ stderrBytes: MAX_OUTPUT + MIB });
  assert.match(text, /too much output/i, `the stderr cap no longer fails the run:\n${text.slice(0, 400)}`);
});

test('output SR-1: a streaming child flooding stdout is never killed for accumulated size, however long the stream', () => {
  // Twice the old cap, in 4 KiB lines: no stream length is killed for its
  // accumulated size in streaming mode. (The retained-memory bound itself is
  // internal to the extension; the spec's unit tests cover it.)
  const flood = 2 * MAX_OUTPUT;
  const { text, wrote } = agentRun({ stdoutBytes: flood, lineLen: 4095 });
  assert.doesNotMatch(text, /too much output/i, `the run was failed for output size:\n${text.slice(0, 400)}`);
  assert.equal(wrote, String(flood), `the child did not finish its stream, so the run cut it short: wrote=${wrote}`);
});

test('output SR-3: a failure message carries only bounded data — the flood never reaches the message', () => {
  const flood = MAX_OUTPUT + MIB;
  const { text } = agentRun({ stderrBytes: flood });
  assert.ok(text.length < MIB, `the failure message is not bounded: ${text.length} bytes for a ${flood} byte flood`);
  assert.doesNotMatch(text, /e{100000,}/, 'the message carries the unbounded stderr stream');
});

test('output SR-4: a single stdout line longer than maxOutput fails the run closed, carrying none of the line', () => {
  // One 9 MiB line, no newline: the run must fail closed and the failure
  // must carry none of the line's content.
  const { text } = agentRun({ singleLineBytes: MAX_OUTPUT + MIB });
  assert.match(text, /FAILED/, `the over-long line did not fail the run closed:\n${text.slice(0, 400)}`);
  assert.doesNotMatch(text, /x{1024,}/, "the message carries the line's content");
});

test('output SR-4: a single unterminated line of exactly maxOutput bytes does not fail the run', () => {
  // SR-4 fails a line "longer than" maxOutput, so exactly maxOutput is
  // within the bound: the run completes. A >= regression at the boundary
  // fails here and nowhere else in this suite.
  const { text, wrote } = agentRun({ singleLineBytes: MAX_OUTPUT });
  assert.doesNotMatch(text, /too much output/i, `the exactly-maxOutput line failed the run:\n${text.slice(0, 400)}`);
  assert.doesNotMatch(text, /FAILED/, `the run did not complete when the child exited:\n${text.slice(0, 400)}`);
  assert.equal(wrote, String(MAX_OUTPUT), `the child did not finish its stream: wrote=${wrote}`);
});

test('output SR-4: a single unterminated line one byte over maxOutput fails closed with the over-long-line reason', () => {
  // The boundary one byte up: maxOutput+1 bytes, no newline. The run fails
  // closed with the over-long-line reason (asserted loosely: the message's
  // unit wording changes in a parallel round) and carries none of the line.
  const { text } = agentRun({ singleLineBytes: MAX_OUTPUT + 1 });
  assert.match(text, /FAILED/, `the one-byte-over line did not fail the run closed:\n${text.slice(0, 400)}`);
  assert.match(text, /single stdout line longer than/, `the failure does not name the over-long line:\n${text.slice(0, 400)}`);
  assert.doesNotMatch(text, /x{1024,}/, "the message carries the line's content");
});

test('output SR-4: an over-long unterminated prefix followed by a terminated line fails the run closed', () => {
  // SEC-1: the child writes maxOutput bytes with no newline, then a short
  // newline-terminated line. The completed line is longer than maxOutput,
  // so the run must fail closed; a collector that only inspects what is
  // still in the buffer when the child exits misses this case.
  const { text } = agentRun({ singleLineBytes: MAX_OUTPUT, lineLen: 3, stdoutBytes: MAX_OUTPUT + 4 });
  assert.match(text, /FAILED/, `the terminated over-long line did not fail the run closed:\n${text.slice(0, 400)}`);
  assert.doesNotMatch(text, /x{1024,}/, "the message carries the line's content");
});

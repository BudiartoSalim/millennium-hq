// docs/specs/hook-runs-only-trusted-code.md, AC-13 (F2-1): the engine's reads
// of a worktree record and of a working-tree file never wait on a named pipe
// swapped in after the file was inspected.
//
// The swap is a race, so these tests run one: a second process renames a
// regular file and a named pipe over the path in turn while the engine runs
// again and again. No run may hang. A hang is a bug for certain; a pass means
// only that no run hit the window (0.6.0's gate hung in about half the passes
// of 200 runs, its guard in none), so the deterministic test is the unit test
// beside the code.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';

const HANG_MS = 10_000;

// Renames a regular copy and a pipe over file in turn until stopped. Each
// round makes both anew beside it, in a folder the engine does not read.
async function swapper(file) {
  const side = path.join(path.dirname(path.dirname(file)), 'swap-side');
  fs.mkdirSync(side);
  const code = `
const fs = require('fs');
const { execFileSync } = require('child_process');
const [file, side] = process.argv.slice(1);
const content = fs.readFileSync(file);
const pipes = [];
for (let i = 0; i < 200; i++) pipes.push(side + '/pipe' + i);
execFileSync('mkfifo', pipes);
process.stdout.write('ready\\n');
let i = 0;
const wait = (ms) => Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
for (;;) {
  const pipe = pipes[i++ % pipes.length];
  fs.renameSync(pipe, file);
  wait(Math.random() * 2);
  fs.linkSync(file, pipe);
  fs.writeFileSync(side + '/regular', content);
  fs.renameSync(side + '/regular', file);
  wait(Math.random() * 2);
}
`;
  const child = spawn(process.execPath, ['-e', code, file, side], { env: tr.env(), stdio: ['ignore', 'pipe', 'pipe'] });
  let stderr = '';
  child.stderr.setEncoding('utf8').on('data', (d) => { stderr += d; });
  await new Promise((resolve, reject) => {
    child.stdout.once('data', resolve);
    child.once('exit', (code2) => reject(new Error(`the swapper stopped with ${code2}: ${stderr}`)));
  });
  return {
    alive: () => child.exitCode === null && child.signalCode === null,
    said: () => stderr,
    stop: () => new Promise((resolve) => {
      if (child.exitCode !== null || child.signalCode !== null) return resolve();
      child.removeAllListeners('exit');
      child.once('exit', resolve);
      child.kill('SIGKILL');
    }),
  };
}

// Runs the engine that many times during the swaps; returns the outcomes.
async function race(file, rounds, once) {
  const s = await swapper(file);
  const seen = {};
  try {
    for (let i = 0; i < rounds; i++) {
      const outcome = once();
      assert.notEqual(outcome, 'timeout', `run ${i + 1} hung on the swapped-in pipe`);
      seen[outcome] = (seen[outcome] ?? 0) + 1;
    }
    assert.ok(s.alive(), `the swapper died, so the race did not last: ${s.said()}`);
  } finally {
    await s.stop();
  }
  return seen;
}

test('trusted AC-13: the guard never hangs on a worktree record swapped with a named pipe', async () => {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': 'x\n' });
  const wt = path.join(path.dirname(repo), 'wt');
  c.git(repo, ['worktree', 'add', '-q', wt]);
  const record = path.join(repo, '.git', 'worktrees', 'wt', 'gitdir');
  const seen = await race(record, 200, () => tr.hook('PreToolUse', { cwd: repo, file: path.join(repo, 'notes.txt'), timeout: HANG_MS }).decision);
  for (const d of Object.keys(seen)) assert.match(d, /^(allow|deny|block)$/, JSON.stringify(seen));
});

// A new file: git lists it without opening it, so only the engine reads it.
test('trusted AC-13: the gate never hangs on a changed working-tree file swapped with a named pipe', async () => {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': 'x\n' });
  const file = path.join(repo, 'sub', 'a.txt');
  c.write(file, 'new\n');
  fs.writeFileSync(path.join(repo, '.git', 'info', 'exclude'), 'swap-side\n');
  const seen = await race(file, 600, () => {
    const r = tr.gateFast(repo, {}, { timeout: HANG_MS });
    return r.timedOut ? 'timeout' : `exit ${r.status}`;
  });
  for (const d of Object.keys(seen)) assert.match(d, /^exit [02]$/, JSON.stringify(seen));
});

test('trusted AC-13: a worktree record whose gitdir is a link is refused, naming the record', () => {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': 'x\n' });
  const wt = path.join(path.dirname(repo), 'wt');
  c.git(repo, ['worktree', 'add', '-q', wt]);
  const record = path.join(repo, '.git', 'worktrees', 'wt', 'gitdir');
  const moved = path.join(path.dirname(repo), 'moved-gitdir');
  fs.renameSync(record, moved);
  fs.symlinkSync(moved, record);
  const r = tr.hook('PreToolUse', { cwd: repo, file: path.join(repo, 'notes.txt') });
  assert.ok(tr.blocked(r), `expected a block, got ${r.decision}`);
  assert.match(r.reason, /gitdir/);
});

test('trusted AC-13: the changelog says that a worktree record whose gitdir is a link is refused', () => {
  const log = c.headFile('CHANGELOG.md') ?? '';
  const latest = log.split(/^## /m)[1] ?? '';
  assert.match(latest, /gitdir/, 'the changelog\'s newest section does not say that a linked gitdir is refused');
  assert.match(latest, /link/i);
});

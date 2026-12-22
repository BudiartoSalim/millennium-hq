// docs/specs/hook-runs-only-trusted-code.md, "Hooks never wait without end":
// the cases that answer within seconds. The guard's budget is 20 s (SR-22a),
// so its named-pipe case takes about that long; the Stop cases of SR-22 wait
// out the 540 s Stop budget and are in trusted-sr22-stop-budget.test.mjs.
//
// Each test kills, at its end, every process left in its own temporary
// folder, so a hang never outlives the test; a test that asserts no process
// is left looks before that.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as d from './lib/deadlines.mjs';

// A git that waits on .git/HEAD hangs the guard's first git call (H-2).
test('trusted SR-22 SR-22a SR-22c SR-22g: a named pipe as .git/HEAD: the guard denies within its 20 s budget, naming the file, and leaves no process', async (t) => {
  const repo = d.shellRepo();
  const dir = path.dirname(repo);
  t.after(() => d.killIn(dir));
  d.fifo(path.join(repo, '.git', 'HEAD'));
  const r = d.hook('PreToolUse', { cwd: repo, file: path.join(repo, 'notes.txt'), timeout: d.GUARD_BUDGET_MS + 20_000 });
  assert.notEqual(r.decision, 'timeout', `the guard was still waiting after ${r.ms} ms`);
  assert.equal(r.decision, 'deny', d.show(r));
  assert.ok(r.ms <= d.GUARD_BUDGET_MS + d.PAST_BUDGET_MS, `the guard answered after ${r.ms} ms, past its 20 s budget and the wait delay`);
  assert.match(r.reason, /\.git\/HEAD/, 'the denial does not name the named pipe .git/HEAD');
  assert.match(r.reason, d.NAMES_GIT, 'the denial does not name the program that hit the deadline');
  assert.match(r.reason, d.NAMES_DEADLINE, 'the denial does not say that a deadline was hit');
  const left = await d.leftAfter(dir, d.PAST_BUDGET_MS);
  assert.deepEqual(left, [], `processes left after the guard answered:\n${d.describeProcesses(left)}`);
});

test('trusted SR-22 SR-22a: a named pipe as .git/HEAD: a shell command is denied too, within the budget', async (t) => {
  const repo = d.shellRepo();
  t.after(() => d.killIn(path.dirname(repo)));
  d.fifo(path.join(repo, '.git', 'HEAD'));
  const r = d.hook('PreToolUse', { cwd: repo, fields: { tool_name: 'Bash', tool_input: { command: 'ls' } }, timeout: d.GUARD_BUDGET_MS + 20_000 });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.ok(r.ms <= d.GUARD_BUDGET_MS + d.PAST_BUDGET_MS, `the guard answered after ${r.ms} ms`);
});

// Claude Code ends a hook that outruns its timeout; the engine must take the
// programs it started down with it (SR-22c: on SIGTERM every live group is
// killed before exit).
test('trusted SR-22c: a Stop ended with SIGTERM while git waits on a named-pipe .gitignore leaves no process behind', async (t) => {
  const repo = d.shellRepo();
  const dir = path.dirname(repo);
  t.after(() => d.killIn(dir));
  fs.appendFileSync(path.join(repo, 'README.md'), 'changed\n');
  d.fifo(path.join(repo, '.gitignore'));
  const h = d.startHook('Stop', { cwd: repo, env: d.sessionEnv() });
  await d.sleep(3_000);
  assert.equal(h.exited(), false, 'the Stop ended before the test could signal it, so this test shows nothing; did git not wait on the pipe?');
  assert.ok(d.processesIn(dir).some((p) => p.pid !== h.child.pid), 'the engine started no program in the repository before the signal');
  h.child.kill('SIGTERM');
  const timer = setTimeout(() => h.child.kill('SIGKILL'), 10_000);
  const end = await h.done;
  clearTimeout(timer);
  assert.ok(end.ms < 3_000 + 10_000, `the engine took ${end.ms} ms to end after SIGTERM`);
  const left = await d.leftAfter(dir, d.PAST_BUDGET_MS);
  assert.deepEqual(left, [], `processes left after the engine ended on SIGTERM:\n${d.describeProcesses(left)}`);
});

// SR-22f, with Stops killed from outside, is in trusted-sr22f-stop-counter.test.mjs.

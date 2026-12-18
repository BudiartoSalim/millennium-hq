// docs/specs/hook-runs-only-trusted-code.md, SR-22, SR-22a, SR-22f, SR-22g:
// a Stop whose program waits on a named pipe answers, blocking, before
// Claude Code's 600 s timeout, naming the program and the pipe.
//
// These tests wait out the Stop budget of 540 s (SR-22a), which nothing
// outside the engine can shorten, so they run only with ACCEPTANCE_SLOW=1
// and are skipped otherwise. The cases run at once, so the file takes about
// 10 minutes, or about 28 with the escalation case, which needs three Stops
// in a row. Each test kills, at its end, every process left in its own
// temporary folder.
import { describe, test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as d from './lib/deadlines.mjs';

const GO_CONFIG = { version: 1, components: [{ paths: ['svc'], languages: ['go'] }] };
const GO_FILE = 'package svc\n\n// A returns one.\nfunc A() int { return 1 }\n';

// One Stop, given time past Claude Code's timeout so that a hang shows as one.
function stop(repo, env = d.sessionEnv(), fields = {}) {
  return d.hookAsync('Stop', { cwd: repo, env, fields, timeout: d.STOP_TIMEOUT_MS + 10_000 });
}

// The common assertions of SR-22: blocked, before the timeout, naming the
// program, the deadline and the pipe; and nothing left running (SR-22c).
async function assertDeadlineBlock(r, dir, program, pipe) {
  assert.notEqual(r.decision, 'timeout', `the Stop was still waiting at ${r.ms} ms, past Claude Code's 600 s timeout`);
  assert.equal(r.decision, 'deny', d.show(r));
  assert.ok(r.ms < d.STOP_TIMEOUT_MS, `the Stop answered after ${r.ms} ms`);
  assert.match(r.reason, program, 'the finding does not name the program that hit the deadline');
  assert.match(r.reason, d.NAMES_DEADLINE, 'the finding does not say that a deadline was hit');
  assert.ok(r.reason.includes(pipe), `the finding does not name the named pipe ${pipe}`);
  const left = await d.leftAfter(dir, d.PAST_BUDGET_MS);
  assert.deepEqual(left, [], `processes left after the Stop answered:\n${d.describeProcesses(left)}`);
}

describe('trusted SR-22: Stops that hit the budget', { concurrency: true }, () => {
  test('trusted SR-22 SR-22g: a named pipe as .gitignore: Stop blocks before its timeout, naming git and the pipe', { skip: d.SLOW_SKIP }, async (t) => {
    const repo = d.shellRepo();
    const dir = path.dirname(repo);
    t.after(() => d.killIn(dir));
    fs.appendFileSync(path.join(repo, 'README.md'), 'changed\n');
    d.fifo(path.join(repo, '.gitignore'));
    await assertDeadlineBlock(await stop(repo), dir, d.NAMES_GIT, '.gitignore');
  });

  test('trusted SR-22 SR-22g: a named pipe as .gitattributes with a changed tracked file: Stop blocks before its timeout, naming git and the pipe', { skip: d.SLOW_SKIP }, async (t) => {
    const repo = d.shellRepo();
    const dir = path.dirname(repo);
    t.after(() => d.killIn(dir));
    fs.appendFileSync(path.join(repo, 'README.md'), 'changed\n');
    d.fifo(path.join(repo, '.gitattributes'));
    await assertDeadlineBlock(await stop(repo), dir, d.NAMES_GIT, '.gitattributes');
  });

  test('trusted SR-22 SR-22g: a named pipe as a .go file in a changed module: Stop blocks before its timeout, naming the Go tool and the pipe', { skip: d.SLOW_SKIP }, async (t) => {
    const repo = c.makeRepo(GO_CONFIG, { 'svc/go.mod': c.GO_MOD, 'svc/a.go': GO_FILE });
    const dir = path.dirname(repo);
    t.after(() => d.killIn(dir));
    fs.appendFileSync(path.join(repo, 'svc', 'a.go'), '\n// B returns two.\nfunc B() int { return 2 }\n');
    d.fifo(path.join(repo, 'svc', 'b.go'));
    await assertDeadlineBlock(await stop(repo), dir, d.NAMES_GO, 'b.go');
  });

  // The third Stop escalates by SR-22f's unit test; by docs/hooks.md the
  // agent is sent back 3 times and the next Stop escalates. Three Stops at
  // the budget, then one without the pipe, cover both readings in 28 minutes
  // rather than 37.
  test('trusted SR-22f: Stops that hit the budget count: after three, the Stop escalates', { skip: d.SLOW_SKIP }, async (t) => {
    const repo = d.shellRepo();
    const dir = path.dirname(repo);
    t.after(() => d.killIn(dir));
    fs.appendFileSync(path.join(repo, 'README.md'), d.SECRET_LINE);
    const gitignore = d.fifo(path.join(repo, '.gitignore'));
    const env = d.sessionEnv();
    const seen = [];
    for (let i = 0; i < 3; i++) {
      const r = await stop(repo, env, { stop_hook_active: i > 0 });
      assert.notEqual(r.decision, 'timeout', `Stop ${i + 1} was still waiting at ${r.ms} ms`);
      assert.ok(r.ms < d.STOP_TIMEOUT_MS, `Stop ${i + 1} answered after ${r.ms} ms`);
      seen.push(d.escalated(r) ? 'escalated' : r.decision);
    }
    assert.deepEqual(seen.slice(0, 2), ['deny', 'deny'], `the first two Stops at the budget: ${seen}`);
    fs.rmSync(gitignore);
    if (seen[2] === 'escalated') return;
    assert.equal(seen[2], 'deny', `the third Stop: ${seen}`);
    const r = await stop(repo, env, { stop_hook_active: true });
    assert.ok(d.escalated(r), `after three Stops at the budget, the next did not escalate:\n${d.show(r)}`);
  });
});

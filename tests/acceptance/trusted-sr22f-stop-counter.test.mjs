// docs/specs/hook-runs-only-trusted-code.md, SR-22f (U-29): a Stop attempt is
// counted once the Stop has run 10 s, or when it blocks, and reset on a pass.
// So a Stop killed after 10 s still counts toward the escalation, a Stop
// killed sooner does not (the residual U-29 accepts), a Stop that passes
// within 10 s writes nothing to the state folder, and a Stop with no
// repository to check never touches the counter.
//
// The counter lives in $CLAUDE_PLUGIN_DATA/state (docs/configuration.md,
// "Where the engine keeps its state"); every hook of one test shares one
// CLAUDE_PLUGIN_DATA. Each test kills, at its end, every process left in its
// own temporary folder.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as d from './lib/deadlines.mjs';

// When SR-22f counts a Stop that has not ended.
const COUNTED_AFTER_MS = 10_000;

function stateDir(env) {
  return path.join(env.CLAUDE_PLUGIN_DATA, 'state');
}

// Everything a write would change in dir, recursively: each entry's type,
// mode, size, content and modification time, and each folder's own
// modification time, which a file made and removed again changes too.
function snapshot(dir) {
  if (!fs.existsSync(dir)) return 'missing';
  const out = {};
  const walk = (p, rel) => {
    const st = fs.lstatSync(p, { bigint: true });
    const entry = { mode: st.mode.toString(8), mtimeNs: st.mtimeNs.toString(), size: st.size.toString() };
    if (st.isFile()) entry.content = fs.readFileSync(p, 'base64');
    out[rel || '.'] = entry;
    if (st.isDirectory()) for (const e of fs.readdirSync(p).sort()) walk(path.join(p, e), path.join(rel, e));
  };
  walk(dir, '');
  return out;
}

// Starts a Stop, which hangs while git waits on the named pipe .gitignore,
// and kills it with SIGKILL after ms, as pi kills the launcher and Claude
// Code ends a Stop at its timeout.
async function killedStop(repo, dir, env, ms, active) {
  d.fifo(path.join(repo, '.gitignore'));
  const h = d.startHook('Stop', { cwd: repo, env, fields: { stop_hook_active: active } });
  await d.sleep(ms);
  assert.equal(h.exited(), false, `the Stop ended by itself within ${ms} ms, so it was not killed and this test shows nothing; did git not wait on the pipe?`);
  h.child.kill('SIGKILL');
  await h.done;
  d.killIn(dir);
}

function failingRepo(t) {
  const repo = d.shellRepo();
  t.after(() => d.killIn(path.dirname(repo)));
  fs.appendFileSync(path.join(repo, 'README.md'), d.SECRET_LINE);
  return repo;
}

test('trusted SR-22f control: three blocked Stops, then the fourth escalates', (t) => {
  const repo = failingRepo(t);
  const env = d.sessionEnv();
  for (let i = 0; i < 3; i++) {
    const r = d.hook('Stop', { cwd: repo, env, fields: { stop_hook_active: i > 0 } });
    assert.equal(r.decision, 'deny', `Stop ${i + 1}:\n${d.show(r)}`);
  }
  const r = d.hook('Stop', { cwd: repo, env, fields: { stop_hook_active: true } });
  assert.ok(d.escalated(r), `the fourth Stop did not escalate after three blocked Stops:\n${d.show(r)}`);
});

test('trusted SR-22f control: without earlier Stops, the same failing change blocks the Stop', () => {
  const repo = d.shellRepo();
  fs.appendFileSync(path.join(repo, 'README.md'), d.SECRET_LINE);
  const r = d.hook('Stop', { cwd: repo, env: d.sessionEnv() });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /hygiene\/secret/);
});

// Killed at 12 s: past the 10 s at which SR-22f counts the Stop, with 2 s of
// slack for a loaded machine. About 40 s in all.
test('trusted SR-22f: three Stops killed after 10 s while git hangs count as attempts: the fourth Stop escalates', async (t) => {
  const repo = failingRepo(t);
  const dir = path.dirname(repo);
  const env = d.sessionEnv();
  for (let i = 0; i < 3; i++) await killedStop(repo, dir, env, COUNTED_AFTER_MS + 2_000, i > 0);
  fs.rmSync(path.join(repo, '.gitignore'));
  const r = d.hook('Stop', { cwd: repo, env, fields: { stop_hook_active: true } });
  assert.ok(d.escalated(r), `the fourth Stop did not escalate to the user (three Stops killed after 10 s were not counted):\n${d.show(r)}`);
});

// U-29's residual: a Stop killed before it has run 10 s is not counted.
test('trusted SR-22f: three Stops killed within 2 s are not counted: the fourth Stop blocks and does not escalate', async (t) => {
  const repo = failingRepo(t);
  const dir = path.dirname(repo);
  const env = d.sessionEnv();
  for (let i = 0; i < 3; i++) await killedStop(repo, dir, env, 1_500, i > 0);
  fs.rmSync(path.join(repo, '.gitignore'));
  const r = d.hook('Stop', { cwd: repo, env, fields: { stop_hook_active: true } });
  assert.equal(d.escalated(r), false, `the fourth Stop escalated, so Stops killed within 2 s were counted (they must not be before 10 s):\n${d.show(r)}`);
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /hygiene\/secret/);
});

// SR-22f2: a pass removes the count earlier Stops left.
test('trusted SR-22f SR-22f2: two blocked Stops, then a pass: the next failing Stop is attempt 1 again', (t) => {
  const repo = failingRepo(t);
  const env = d.sessionEnv();
  for (let i = 0; i < 2; i++) {
    const r = d.hook('Stop', { cwd: repo, env, fields: { stop_hook_active: i > 0 } });
    assert.equal(r.decision, 'deny', `Stop ${i + 1}:\n${d.show(r)}`);
  }
  const readme = path.join(repo, 'README.md');
  const failing = fs.readFileSync(readme);
  fs.writeFileSync(readme, 'fixture\na passing change\n');
  const pass = d.hook('Stop', { cwd: repo, env, fields: { stop_hook_active: true } });
  assert.equal(pass.decision, 'allow', d.show(pass));
  fs.writeFileSync(readme, failing);
  const r = d.hook('Stop', { cwd: repo, env });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /attempt 1\b/, `the failing Stop after a pass is not attempt 1:\n${r.reason}`);
});

// --- a passing Stop writes nothing ---------------------------------------------

function passingRepo() {
  const repo = d.shellRepo();
  fs.appendFileSync(path.join(repo, 'README.md'), 'a passing change\n');
  return repo;
}

function passingStop(repo, env) {
  const r = d.hook('Stop', { cwd: repo, env });
  assert.equal(r.decision, 'allow', d.show(r));
  assert.ok(r.ms < COUNTED_AFTER_MS, `the passing Stop took ${r.ms} ms, not under 10 s, so this test shows nothing`);
  return r;
}

test('trusted SR-22f: a passing Stop under 10 s leaves an existing state folder unchanged', () => {
  const repo = passingRepo();
  const env = d.sessionEnv();
  fs.mkdirSync(stateDir(env), { mode: 0o700 });
  // A first passing Stop, so that whatever a session sets up once is there.
  passingStop(repo, env);
  const before = snapshot(stateDir(env));
  passingStop(repo, env);
  assert.deepEqual(snapshot(stateDir(env)), before, 'the passing Stop wrote to the state folder');
});

test('trusted SR-22f: a passing Stop under 10 s in a new session leaves the state folder as it was: missing', () => {
  const repo = passingRepo();
  const env = d.sessionEnv();
  passingStop(repo, env);
  assert.equal(snapshot(stateDir(env)), 'missing', `the passing Stop made the state folder: ${JSON.stringify(snapshot(stateDir(env)))}`);
});

// --- outside any repository the counter is never touched ---------------------

for (const [label, project] of [
  ['without CLAUDE_PROJECT_DIR', () => ({})],
  ['with CLAUDE_PROJECT_DIR naming that folder', (dir) => ({ CLAUDE_PROJECT_DIR: dir })],
]) {
  test(`trusted SR-22f: outside any repository, ${label}, a Stop and a SubagentStop with a read-only state folder pass silently`, (t) => {
    const dir = path.join(c.mkTemp('acc-norepo-'), 'work');
    fs.mkdirSync(dir);
    const env = d.sessionEnv(project(dir));
    const state = stateDir(env);
    fs.mkdirSync(state, { mode: 0o700 });
    fs.chmodSync(state, 0o500);
    fs.chmodSync(env.CLAUDE_PLUGIN_DATA, 0o500);
    t.after(() => {
      fs.chmodSync(env.CLAUDE_PLUGIN_DATA, 0o700);
      fs.chmodSync(state, 0o700);
    });
    // The proof that the folder is read-only to this user (not root).
    assert.throws(() => fs.writeFileSync(path.join(state, 'probe'), 'x'), /EACCES|EPERM/);
    for (const [name, fields] of [['Stop', {}], ['SubagentStop', { agent_id: 'a1', agent_type: 'software-engineer' }]]) {
      const r = d.hook(name, { cwd: dir, env, fields });
      assert.equal(r.raw.status, 0, `${name}:\n${d.show(r)}`);
      assert.equal(r.decision, 'allow', `${name}:\n${d.show(r)}`);
      assert.equal(r.raw.stdout.trim(), '', `${name} said something on stdout:\n${d.show(r)}`);
      assert.equal(r.raw.stderr.trim(), '', `${name} said something on stderr:\n${d.show(r)}`);
    }
  });
}

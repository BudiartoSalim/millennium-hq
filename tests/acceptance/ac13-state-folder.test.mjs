// AC-13 (SEC-1), SR-27 and SR-29: when the engine's state folder falls back
// to the shared temporary directory (no MILLENNIUM_STATE_DIR, no
// CLAUDE_PLUGIN_DATA, no user cache directory), it is created owner-only,
// and an existing one that is a link, not a directory, or writable by group
// or others blocks, naming the folder and the fix. Observed through the Stop
// hook, which keeps its counter of blocked stops in the state folder, with
// TMPDIR pointed at a fresh directory.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';

if (process.platform === 'win32') throw new Error('these tests cover Linux and macOS; SR-28 (Windows) is a unit test in the Windows workflow');

const SECRET_LINE = 'aws_access_key_id = ' + 'AKIA' + 'Q7ZK3M5N2P4R6T8V' + '\n';

function failingRepo() {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': 'x\n' });
  fs.writeFileSync(path.join(repo, 'bad.txt'), SECRET_LINE);
  return repo;
}

function fallbackEnv(tmp) {
  return c.isolatedEnv({
    CLAUDE_PLUGIN_DATA: undefined,
    MILLENNIUM_STATE_DIR: undefined,
    HOME: undefined,
    XDG_CACHE_HOME: undefined,
    TMPDIR: tmp,
  });
}

function stop(repo, env) {
  const ev = { session_id: 'acc-session', transcript_path: '/dev/null', hook_event_name: 'Stop', cwd: repo, stop_hook_active: false };
  return c.run(c.engine(), ['hook'], { cwd: repo, env, input: JSON.stringify(ev), timeout: 120_000 });
}

function newEntries(dir) {
  return fs.readdirSync(dir);
}

// The engine's measurements store folder (docs/design.md, "Measurements"):
// a run that records anything — every gate run does — creates it in the
// fallback place beside the state folder, under the same owner-only rules.
const MEASUREMENTS = 'millennium-measurements';

// Learns the state folder's name from a run in an empty TMPDIR, which may
// also hold the measurements store folder.
let learned;
function fallbackName() {
  if (learned) return learned;
  const tmp = c.mkTemp('acc-tmp-');
  const r = stop(failingRepo(), fallbackEnv(tmp));
  const entries = newEntries(tmp);
  const state = entries.filter((e) => e !== MEASUREMENTS);
  assert.equal(state.length, 1, `expected the engine to create one state folder in TMPDIR, found ${JSON.stringify(entries)}; hook said: ${r.stdout}${r.stderr}`);
  learned = state[0];
  return learned;
}

test('AC-13 SR-27: the fallback state folder is created owner-only (0700) and holds the stop counter', () => {
  const tmp = c.mkTemp('acc-tmp-');
  const r = stop(failingRepo(), fallbackEnv(tmp));
  assert.match(r.stdout + r.stderr, /hygiene\/secret/, 'the Stop hook did not report the failing gate');
  const entries = newEntries(tmp);
  const state = entries.filter((e) => e !== MEASUREMENTS);
  assert.equal(state.length, 1, JSON.stringify(entries));
  const dir = path.join(tmp, state[0]);
  const st = fs.lstatSync(dir);
  assert.ok(st.isDirectory(), 'the state folder is not a directory');
  assert.equal(st.mode & 0o777, 0o700, `mode ${(st.mode & 0o777).toString(8)}`);
  assert.equal(st.uid, process.getuid());
  assert.ok(fs.readdirSync(dir).length > 0, 'nothing was kept in the state folder');
});

function assertBlocksNaming(r, folder) {
  const out = r.stdout + r.stderr;
  assert.equal(r.timedOut, false);
  assert.match(out, /MILLENNIUM_STATE_DIR/, `the hook did not name the fix:\n${out}`);
  assert.ok(out.includes(path.basename(folder)), `the hook did not name the folder:\n${out}`);
  assert.doesNotMatch(out, /"decision"\s*:\s*"approve"/);
}

test('AC-13 SR-27: an existing fallback folder writable by others (0777) blocks, naming it and MILLENNIUM_STATE_DIR', () => {
  const name = fallbackName();
  const tmp = c.mkTemp('acc-tmp-');
  const dir = path.join(tmp, name);
  fs.mkdirSync(dir);
  fs.chmodSync(dir, 0o777);
  const r = stop(failingRepo(), fallbackEnv(tmp));
  assertBlocksNaming(r, dir);
  assert.deepEqual(fs.readdirSync(dir), [], 'the engine wrote into a folder others can write');
});

test('AC-13 SR-27: an existing fallback folder writable by its group (0770) blocks', () => {
  const name = fallbackName();
  const tmp = c.mkTemp('acc-tmp-');
  const dir = path.join(tmp, name);
  fs.mkdirSync(dir);
  fs.chmodSync(dir, 0o770);
  const r = stop(failingRepo(), fallbackEnv(tmp));
  assertBlocksNaming(r, dir);
  assert.deepEqual(fs.readdirSync(dir), []);
});

test('AC-13 SR-27: a fallback folder that is a symlink, even to the user\'s own 0700 directory, blocks and is not followed', () => {
  const name = fallbackName();
  const tmp = c.mkTemp('acc-tmp-');
  const target = c.mkTemp('acc-own-');
  fs.chmodSync(target, 0o700);
  fs.symlinkSync(target, path.join(tmp, name));
  const r = stop(failingRepo(), fallbackEnv(tmp));
  assertBlocksNaming(r, path.join(tmp, name));
  assert.deepEqual(fs.readdirSync(target), [], 'the engine wrote through the link');
});

test('AC-13 SR-27: a fallback "folder" that is a regular file blocks', () => {
  const name = fallbackName();
  const tmp = c.mkTemp('acc-tmp-');
  fs.writeFileSync(path.join(tmp, name), 'not a folder\n');
  const r = stop(failingRepo(), fallbackEnv(tmp));
  assertBlocksNaming(r, path.join(tmp, name));
  assert.equal(fs.readFileSync(path.join(tmp, name), 'utf8'), 'not a folder\n');
});

test('AC-13: an existing owner-only fallback folder keeps working', () => {
  const name = fallbackName();
  const tmp = c.mkTemp('acc-tmp-');
  const dir = path.join(tmp, name);
  fs.mkdirSync(dir, { mode: 0o700 });
  fs.chmodSync(dir, 0o700);
  const r = stop(failingRepo(), fallbackEnv(tmp));
  assert.match(r.stdout + r.stderr, /hygiene\/secret/);
  assert.doesNotMatch(r.stdout + r.stderr, /MILLENNIUM_STATE_DIR/);
});

test('AC-13: with MILLENNIUM_STATE_DIR set, the shared temporary directory is not used', () => {
  const tmp = c.mkTemp('acc-tmp-');
  const state = c.mkTemp('acc-state-');
  const env = fallbackEnv(tmp);
  env.MILLENNIUM_STATE_DIR = state;
  const r = stop(failingRepo(), env);
  assert.match(r.stdout + r.stderr, /hygiene\/secret/);
  // No state folder in TMPDIR; the measurements store folder may be — it
  // follows the plugin data directory, not MILLENNIUM_STATE_DIR.
  assert.deepEqual(fs.readdirSync(tmp).filter((e) => e !== MEASUREMENTS), [], 'the engine wrote a state folder into TMPDIR');
});

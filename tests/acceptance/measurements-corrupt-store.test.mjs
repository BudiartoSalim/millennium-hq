// SR-3 of docs/specs/loop-measurements.md: bounded reads. `stats` bounds
// bytes read per file and skips malformed lines; a corrupt store degrades
// the report, never crashes it. Black-box: store files are placed by hand
// (the store is the user's local data, docs/cli.md) and `stats` is driven
// from the command line.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as t from './lib/measurements.mjs';

if (process.platform === 'win32') throw new Error('these tests cover Linux and macOS, as the engine does');

// A store seeded with one good record through the engine, so the folder and
// a valid line exist; returns the env and the seeded record.
function seeded() {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });
  const env = c.isolatedEnv();
  const r = t.postHook(env, repo, t.observeEvent(repo, { duration_ms: 77 }));
  assert.equal(r.status, 0, r.stderr);
  const file = t.storeFiles(env)[0];
  const line = fs.readFileSync(file, 'utf8').trim();
  return { env, file, good: JSON.parse(line) };
}

test('measurements SR-3: malformed, truncated and garbage lines are skipped; the good records stand', () => {
  const { env, file, good } = seeded();
  const truncated = JSON.stringify(good).slice(0, Math.floor(JSON.stringify(good).length / 2));
  const junk = [
    'this is not json',
    truncated,
    '',
    '   ',
    '{"foo": 1}',
    '{"kind": "tool_call", ',
    'null',
  ].join('\n');
  fs.appendFileSync(file, junk + '\n');

  const s = t.statsJson(env);
  assert.equal(s.status, 0, `stats did not exit 0 on a corrupt store: ${s.stdout}${s.stderr}`);
  assert.equal(s.signal, null, `stats crashed: ${s.signal}`);
  assert.equal(s.report.records, 1, JSON.stringify(s.report));
  assert.equal(s.report.counts.tool_call, 1);
  assert.equal(s.report.duration_ms.tool_call, 77);

  const txt = t.statsText(env);
  assert.equal(txt.status, 0);
  assert.match(txt.stderr, /1 records/, txt.stderr);
  assert.equal(good.kind, 'tool_call', 'the fixture changed; update the test');
});

// A day file name the engine reads inside the default 30-day window.
function dayFile(env, daysAgo) {
  const d = new Date(Date.now() - daysAgo * 86_400_000).toISOString().slice(0, 10);
  return path.join(t.storeDir(env), `${d}.jsonl`);
}

test('measurements SR-3: a file of pure garbage reports nothing from it and does not crash', () => {
  const { env } = seeded();
  // A day file inside the window that is nothing but garbage, and a folder
  // named like a store file: neither may take the command down.
  fs.writeFileSync(dayFile(env, 1), `${'x'.repeat(4096)}\n${'{bad\n'.repeat(50)}`);
  fs.mkdirSync(dayFile(env, 2));

  const s = t.statsJson(env);
  assert.equal(s.status, 0, `stats did not exit 0 on a garbage store: ${s.stdout}${s.stderr}`);
  assert.equal(s.signal, null, `stats crashed: ${s.signal}`);
  assert.equal(s.report.records, 1, JSON.stringify(s.report));
});

test('measurements SR-3: an unreadable store file is skipped', () => {
  // Root reads anything, so there is nothing to test as root.
  if (process.getuid && process.getuid() === 0) return;
  const { env } = seeded();
  // A second day file inside the window, holding a record, made unreadable:
  // the engine runs as this user, so it cannot read it either.
  const locked = dayFile(env, 1);
  fs.writeFileSync(locked, JSON.stringify({
    kind: 'tool_call', ts: new Date().toISOString(), harness: 'cli', project: '/locked',
    session: 's', tool: 'Read', duration_ms: 999,
  }) + '\n');
  fs.chmodSync(locked, 0o000);

  const s = t.statsJson(env);
  assert.equal(s.status, 0, `stats did not exit 0 with an unreadable store file: ${s.stdout}${s.stderr}`);
  assert.equal(s.signal, null, `stats crashed: ${s.signal}`);
  // The unreadable file is skipped and the readable one is reported.
  assert.equal(s.report.records, 1, JSON.stringify(s.report));
  assert.equal(s.report.duration_ms.tool_call, 77);
  fs.chmodSync(locked, 0o644);
});

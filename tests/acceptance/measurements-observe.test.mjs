// AC-2 and SR-2 of docs/specs/loop-measurements.md: the engine's hook
// command takes observe events — Claude Code's PostToolUse and
// millennium's MessageEnd — records them, and exits 0 with no output; and
// when the store is unwritable or missing, nothing changes: no verdict, no
// exit status, no noise (SR-2, fail-open). Black-box: the engine built from
// this checkout by run.sh, its hook protocol, and the store files.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as t from './lib/measurements.mjs';

if (process.platform === 'win32') throw new Error('these tests cover Linux and macOS, as the engine does');

test('measurements AC-2: a PostToolUse event records a tool_call and exits 0 with no output', () => {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });
  const env = c.isolatedEnv();
  const ev = t.observeEvent(repo, { tool_name: 'Bash', duration_ms: 1234, tool_use_id: 'toolu_acc1' });
  const r = t.postHook(env, repo, ev);
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.stdout, '', 'an observe event answers nothing on stdout');
  assert.equal(r.stderr, '', 'an observe event noises nothing on stderr');

  const calls = t.records(env).filter((x) => x.kind === 'tool_call');
  assert.equal(calls.length, 1, `expected one tool_call record, got ${JSON.stringify(t.records(env))}`);
  const rec = calls[0];
  assert.equal(rec.tool, 'Bash');
  assert.equal(rec.duration_ms, 1234);
  assert.equal(rec.tool_use_id, 'toolu_acc1');
  assert.equal(rec.session, ev.session_id);
  assert.equal(rec.project, repo);
  assert.equal(rec.harness, 'claude-code');

  const s = t.statsJson(env);
  assert.equal(s.status, 0, s.stderr);
  assert.equal(s.report.counts.tool_call, 1);
  assert.equal(s.report.duration_ms.tool_call, 1234);
});

test('measurements AC-2: a MessageEnd event records llm_usage with the model and token counts', () => {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });
  const env = c.isolatedEnv();
  const usage = { input_tokens: 100, output_tokens: 50, cache_read_tokens: 10, cache_write_tokens: 5 };
  const ev = t.messageEndEvent(repo, { model: 'acc-model', usage });
  const r = t.postHook(env, repo, ev);
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.stdout, '');
  assert.equal(r.stderr, '');

  const usages = t.records(env).filter((x) => x.kind === 'llm_usage');
  assert.equal(usages.length, 1, `expected one llm_usage record, got ${JSON.stringify(t.records(env))}`);
  const rec = usages[0];
  assert.equal(rec.model, 'acc-model');
  assert.equal(rec.session, ev.session_id);
  assert.equal(rec.project, repo);
  assert.equal(rec.tokens.input_tokens, 100);
  assert.equal(rec.tokens.output_tokens, 50);
  assert.equal(rec.tokens.cache_read_tokens, 10);
  assert.equal(rec.tokens.cache_write_tokens, 5);
  assert.equal(rec.tokens.total_tokens, 165);

  const s = t.statsJson(env);
  assert.equal(s.status, 0, s.stderr);
  assert.equal(s.report.counts.llm_usage, 1);
  assert.equal(s.report.tokens.total_tokens, 165);
});

test('measurements AC-2: the measurements fields are optional; a bare event still records', () => {
  // The runtime section of the spec: every measurements field is optional.
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });
  const env = c.isolatedEnv();
  const r1 = t.postHook(env, repo, t.observeEvent(repo, { tool_name: 'Read', duration_ms: undefined, tool_use_id: undefined }));
  assert.equal(r1.status, 0, r1.stderr);
  assert.equal(r1.stdout, '');
  const r2 = t.postHook(env, repo, t.messageEndEvent(repo, { model: 'acc-bare' }));
  assert.equal(r2.status, 0, r2.stderr);
  assert.equal(r2.stdout, '');

  const recs = t.records(env);
  assert.equal(recs.filter((x) => x.kind === 'tool_call').length, 1, JSON.stringify(recs));
  assert.equal(recs.filter((x) => x.kind === 'tool_call')[0].tool, 'Read');
  assert.equal(recs.filter((x) => x.kind === 'llm_usage').length, 1);
  assert.equal(recs.filter((x) => x.kind === 'llm_usage')[0].model, 'acc-bare');
});

test('measurements SR-2: an unwritable store changes no verdict and noises nothing', () => {
  // A store folder that is trusted (the test's own, not writable by group or
  // others) but not writable: every measurements write fails.
  const ro = c.mkTemp('acc-ro-');
  fs.chmodSync(ro, 0o555);
  const env = c.isolatedEnv({ CLAUDE_PLUGIN_DATA: ro });
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });
  fs.appendFileSync(path.join(repo, 'README.md'), '# changed\n');

  // Both observe events still exit 0 with no output.
  const events = [
    t.observeEvent(repo, { duration_ms: 5 }),
    t.messageEndEvent(repo, { model: 'acc-ro', usage: { input_tokens: 1, output_tokens: 1 } }),
  ];
  for (const ev of events) {
    const r = t.postHook(env, repo, ev);
    assert.equal(r.status, 0, `the observe event did not exit 0 with an unwritable store: ${r.stdout}${r.stderr}`);
    assert.equal(r.stdout, '');
    assert.equal(r.stderr, '');
  }

  // A gate run passes unchanged: the same report as with a writable store,
  // and nothing measurements-like printed.
  const roRun = c.gate(repo, ['--tier', 'fast'], { env });
  assert.equal(roRun.status, 0, roRun.stderr);
  const okRun = c.gate(repo, ['--tier', 'fast'], { env: c.isolatedEnv() });
  assert.equal(okRun.status, 0, okRun.stderr);
  assert.equal(roRun.stderr, okRun.stderr, 'measurements changed the gate report');
  assert.doesNotMatch(roRun.stderr, /measurements|record|store|stats/i);

  // A Stop hook with an unwritable store: it passes and its stderr carries
  // no measurements noise (the counter folder stays writable, so this is only
  // about the store).
  const state = c.mkTemp('acc-state-');
  const stopEnv = c.isolatedEnv({ CLAUDE_PLUGIN_DATA: ro, MILLENNIUM_STATE_DIR: state });
  const s = t.postHook(stopEnv, repo, t.stopEvent(repo), 120_000);
  assert.equal(s.status, 0, s.stdout + s.stderr);
  assert.equal(s.stderr, '', 'the Stop hook printed measurements noise');
  assert.equal(s.stdout, '');

  // A store location that cannot exist at all — a path under a regular file
  // — fails open the same way (SR-2: unwritable, missing).
  const base = c.mkTemp('acc-under-file-');
  const asFile = path.join(base, 'notadir');
  fs.writeFileSync(asFile, 'x');
  const missing = c.isolatedEnv({ CLAUDE_PLUGIN_DATA: path.join(asFile, 'sub') });
  const r3 = t.postHook(missing, repo, t.observeEvent(repo));
  assert.equal(r3.status, 0, r3.stdout + r3.stderr);
  assert.equal(r3.stdout, '');
  assert.equal(r3.stderr, '');

  // Control: the same events against a writable store are recorded. Without
  // this, the checks above would also pass on an engine that records
  // nothing at all — the fail-open must be the measurements' own.
  const ctl = c.isolatedEnv();
  for (const ev of events) {
    const r = t.postHook(ctl, repo, ev);
    assert.equal(r.status, 0, r.stderr);
  }
  const recs = t.records(ctl);
  assert.equal(recs.filter((x) => x.kind === 'tool_call').length, 1, JSON.stringify(recs));
  assert.equal(recs.filter((x) => x.kind === 'llm_usage').length, 1, JSON.stringify(recs));
});

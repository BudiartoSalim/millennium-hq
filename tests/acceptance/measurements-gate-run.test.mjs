// AC-1 of docs/specs/loop-measurements.md: after any gate run — direct, or
// through a Stop/SubagentStop hook — `millennium-code-qc stats` shows a
// gate_run record for it: timestamp, harness, project, session, tier,
// outcome, the whole run's duration_ms, and each gate's own duration_ms.
// Black-box: the engine built from this checkout by run.sh, driven through
// its command line and the store files it writes.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as t from './lib/measurements.mjs';

if (process.platform === 'win32') throw new Error('these tests cover Linux and macOS, as the engine does');

// An opted-in repository with one changed file, so a gate run executes.
function dirtyRepo() {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });
  fs.appendFileSync(path.join(repo, 'README.md'), '# changed\n');
  return repo;
}

function onlyGateRun(env) {
  const runs = t.records(env).filter((r) => r.kind === 'gate_run');
  assert.equal(runs.length, 1, `expected exactly one gate_run record, got ${JSON.stringify(t.records(env))}`);
  return runs[0];
}

function assertWellFormedGateRun(rec, { session }) {
  assert.ok(!Number.isNaN(Date.parse(rec.ts)), `the record's timestamp is not one: ${rec.ts}`);
  assert.ok(Date.parse(rec.ts) < Date.now() + 60_000, `the record's timestamp is in the future: ${rec.ts}`);
  assert.equal(typeof rec.project, 'string');
  assert.ok(rec.project.length > 0);
  assert.ok(Number.isInteger(rec.duration_ms) && rec.duration_ms >= 0, `duration_ms is not a non-negative integer: ${rec.duration_ms}`);
  assert.ok(Array.isArray(rec.gates) && rec.gates.length > 0, `the record carries no gate timings: ${JSON.stringify(rec)}`);
  for (const g of rec.gates) {
    assert.equal(typeof g.gate, 'string');
    assert.ok(g.gate.length > 0);
    assert.ok(Number.isInteger(g.duration_ms) && g.duration_ms >= 0, `gate ${g.gate} has no duration: ${JSON.stringify(g)}`);
  }
  if (session !== undefined) assert.equal(rec.session, session, 'the record does not carry the event\'s session');
}

test('measurements AC-1: a direct gate run leaves a gate_run record, and stats shows it', () => {
  const repo = dirtyRepo();
  const env = c.isolatedEnv();
  const g = c.gate(repo, ['--tier', 'fast'], { env });
  assert.equal(g.status, 0, g.stderr);
  assert.match(g.stderr, /passed/);

  const rec = onlyGateRun(env);
  // A direct run has no session: the session comes from the hook input
  // (docs/cli.md), so only hook runs carry one.
  assertWellFormedGateRun(rec, { session: undefined });
  assert.equal(rec.harness, 'cli', 'a direct run is measured as the cli harness');
  assert.equal(rec.project, repo);
  assert.equal(rec.tier, 'fast');
  assert.equal(rec.outcome, 'pass');

  const s = t.statsJson(env);
  assert.equal(s.status, 0, s.stderr);
  assert.equal(s.report.records, 1);
  assert.equal(s.report.counts.gate_run, 1);
  assert.equal(s.report.duration_ms.gate_run, rec.duration_ms, 'stats does not show the whole run\'s duration');
  const fromRecord = rec.gates.reduce((n, x) => n + x.duration_ms, 0);
  const fromReport = s.report.gates.reduce((n, x) => n + x.total_ms, 0);
  assert.equal(fromReport, fromRecord, 'stats\' gate table does not sum to the record\'s gate timings');
  for (const row of s.report.gates) {
    const inRecord = rec.gates.filter((x) => x.gate === row.gate);
    assert.ok(inRecord.length > 0, `the report shows a gate the record does not: ${row.gate}`);
    assert.equal(row.count, inRecord.length);
    assert.equal(row.total_ms, inRecord.reduce((n, x) => n + x.duration_ms, 0));
  }

  const txt = t.statsText(env);
  assert.equal(txt.status, 0);
  assert.match(txt.stderr, /1 records/);
  assert.match(txt.stderr, /gate_run: 1, \d+ ms/);
});

test('measurements AC-1: a Stop hook run leaves a gate_run record with the event\'s session', () => {
  const repo = dirtyRepo();
  const env = c.isolatedEnv();
  const ev = t.stopEvent(repo);
  const r = t.postHook(env, repo, ev, 120_000);
  assert.equal(r.status, 0, r.stdout + r.stderr);
  assert.equal(r.stdout, '', 'a passing Stop answers nothing');

  const rec = onlyGateRun(env);
  assertWellFormedGateRun(rec, { session: ev.session_id });
  assert.equal(rec.harness, 'claude-code', 'an event without a harness field means Claude Code');
  assert.equal(rec.project, repo);
  assert.equal(rec.tier, 'fast', 'a Stop runs the fast tier (docs/hooks.md)');
  assert.equal(rec.outcome, 'pass');

  const s = t.statsJson(env);
  assert.equal(s.status, 0, s.stderr);
  assert.equal(s.report.counts.gate_run, 1);
  assert.equal(s.report.duration_ms.gate_run, rec.duration_ms);
});

test('measurements AC-1: a SubagentStop hook run leaves a gate_run record', () => {
  const repo = dirtyRepo();
  const env = c.isolatedEnv();
  const ev = t.stopEvent(repo, { hook_event_name: 'SubagentStop' });
  const r = t.postHook(env, repo, ev, 120_000);
  assert.equal(r.status, 0, r.stdout + r.stderr);

  const rec = onlyGateRun(env);
  assertWellFormedGateRun(rec, { session: ev.session_id });
  assert.equal(rec.outcome, 'pass');
  assert.equal(t.statsJson(env).report.counts.gate_run, 1);
});

test('measurements AC-1: the harness comes from the hook input when the event names one', () => {
  const repo = dirtyRepo();
  const env = c.isolatedEnv();
  const ev = t.stopEvent(repo, { harness: 'pi' });
  const r = t.postHook(env, repo, ev, 120_000);
  assert.equal(r.status, 0, r.stdout + r.stderr);
  const rec = onlyGateRun(env);
  assert.equal(rec.harness, 'pi', 'the harness named in the event is not the one recorded');
});

test('measurements AC-1: a blocked gate run is recorded with its outcome', () => {
  // A secret-looking file makes the hygiene gate block; the run is measured
  // like any other, with the outcome it ended with.
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });
  const key = 'AKIA' + 'Q7ZK3M5N2P4R6T8V';
  fs.writeFileSync(path.join(repo, 'bad.txt'), `aws_access_key_id = ${key}\n`);
  const env = c.isolatedEnv();
  const g = c.gate(repo, ['--tier', 'fast'], { env });
  assert.equal(g.status, 2, g.stderr);
  assert.match(g.stderr, /BLOCKED/);

  const rec = onlyGateRun(env);
  assertWellFormedGateRun(rec, { session: undefined });
  assert.equal(rec.outcome, 'block');
  const s = t.statsJson(env);
  assert.equal(s.report.counts.gate_run, 1);
  assert.equal(s.report.duration_ms.gate_run, rec.duration_ms);
});

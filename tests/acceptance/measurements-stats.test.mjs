// AC-5 of docs/specs/loop-measurements.md: `millennium-code-qc stats
// [--project PATH] [--days N] [--format text|json]` aggregates the store:
// counts and totals by kind (gate, tool, agent, llm), a per-gate time table
// and the token totals; the text report goes to stderr, JSON to stdout, exit
// 0; the JSON numbers are exact integer sums of the recorded lines. Black-box:
// the engine built from this checkout by run.sh, its command line, and the
// store files' contents.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as t from './lib/measurements.mjs';

if (process.platform === 'win32') throw new Error('these tests cover Linux and macOS, as the engine does');

const KINDS = ['gate_run', 'tool_call', 'agent_run', 'llm_usage'];

// A store with every kind recorded, across two projects:
//   projectA: a passing gate run, a Bash tool call, a Task subagent run,
//             a message's token usage
//   projectB: a passing gate run, a Read tool call
function populated() {
  const env = c.isolatedEnv();
  const parent = c.mkTemp('acc-stats-');
  const repoA = path.join(parent, 'projectA');
  const repoB = path.join(parent, 'projectB');
  fs.mkdirSync(repoA);
  fs.mkdirSync(repoB);

  const gateIn = (repo) => {
    const r = c.gate(repo, ['--tier', 'fast'], { env });
    assert.equal(r.status, 0, r.stderr);
  };
  const repoAReady = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' }, { dir: repoA });
  fs.appendFileSync(path.join(repoAReady, 'README.md'), '# changed\n');
  gateIn(repoAReady);
  t.postHook(env, repoAReady, t.observeEvent(repoAReady, { tool_name: 'Bash', duration_ms: 111 }));
  t.postHook(env, repoAReady, t.observeEvent(repoAReady, {
    tool_name: 'Task',
    tool_input: { prompt: 'do the thing' },
    tool_response: { totalTokens: 700, totalDurationMs: 800, totalToolUseCount: 4 },
  }));
  t.postHook(env, repoAReady, t.messageEndEvent(repoAReady, {
    model: 'acc-model',
    usage: { input_tokens: 100, output_tokens: 50, cache_read_tokens: 10, cache_write_tokens: 5 },
  }));

  const repoBReady = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' }, { dir: repoB });
  fs.appendFileSync(path.join(repoBReady, 'README.md'), '# changed\n');
  gateIn(repoBReady);
  t.postHook(env, repoBReady, t.observeEvent(repoBReady, { tool_name: 'Read', duration_ms: 222 }));

  return { env, parent, repoA: repoAReady, repoB: repoBReady };
}

// What the store's lines say the report must be: exact sums.
function expectedFromStore(env) {
  const recs = t.records(env);
  const counts = Object.fromEntries(KINDS.map((k) => [k, 0]));
  const duration = Object.fromEntries(KINDS.map((k) => [k, 0]));
  const gates = new Map();
  const tokens = {};
  for (const r of recs) {
    counts[r.kind] = (counts[r.kind] ?? 0) + 1;
    duration[r.kind] += r.duration_ms ?? 0;
    for (const g of r.gates ?? []) {
      const row = gates.get(g.gate) ?? { count: 0, total_ms: 0 };
      row.count += 1;
      row.total_ms += g.duration_ms;
      gates.set(g.gate, row);
    }
    for (const [k, v] of Object.entries(r.tokens ?? {})) tokens[k] = (tokens[k] ?? 0) + v;
  }
  return { records: recs.length, counts, duration, gates, tokens };
}

test('measurements AC-5: the JSON report is the exact sum of the recorded lines', () => {
  const { env } = populated();
  const exp = expectedFromStore(env);
  assert.equal(exp.records, 6, 'the fixture did not record what it should: ' + JSON.stringify(exp));

  const s = t.statsJson(env);
  assert.equal(s.status, 0, s.stderr);
  assert.equal(s.stderr, '', 'the JSON report goes to stdout, not stderr');
  assert.ok(s.report, `stats printed no JSON object on stdout: ${s.stdout}${s.stderr}`);
  assert.equal(s.report.records, exp.records);
  assert.equal(s.report.days, 30, 'the default window is 30 days');
  for (const k of KINDS) {
    assert.equal(s.report.counts[k], exp.counts[k], `counts.${k}`);
    assert.equal(s.report.duration_ms[k], exp.duration[k], `duration_ms.${k}`);
  }

  // The per-gate table: every gate of the records, its count and total, in
  // no particular order but most time first.
  const table = new Map(s.report.gates.map((row) => [row.gate, row]));
  assert.deepEqual([...table.keys()].sort(), [...exp.gates.keys()].sort(), 'the gate table and the records disagree on which gates ran');
  for (const [gate, row] of table) {
    const expRow = exp.gates.get(gate);
    assert.equal(row.count, expRow.count, `gate ${gate}: count`);
    assert.equal(row.total_ms, expRow.total_ms, `gate ${gate}: total_ms`);
    assert.ok(Math.abs(row.avg_ms - row.total_ms / row.count) < 1, `gate ${gate}: avg_ms ${row.avg_ms} is not ${row.total_ms}/${row.count}`);
  }
  const totals = s.report.gates.map((row) => row.total_ms);
  assert.deepEqual(totals, [...totals].sort((a, b) => b - a), 'the gate table is not most time first');

  // The token totals: every token field summed over the records that hold it.
  for (const [k, v] of Object.entries(exp.tokens)) {
    assert.equal(s.report.tokens[k], v, `tokens.${k}`);
  }
  assert.equal(s.report.tokens.total_tokens, 865, 'the total is not the sum of the records\' totals');
});

test('measurements AC-5: the text report goes to stderr and carries the same numbers', () => {
  const { env } = populated();
  const s = t.statsText(env);
  assert.equal(s.status, 0, s.stdout + s.stderr);
  assert.equal(s.stdout, '', 'the text report goes to stderr');
  assert.match(s.stderr, /stats: 6 records/, s.stderr);
  assert.match(s.stderr, /gate_run: 2, \d+ ms/, s.stderr);
  assert.match(s.stderr, /tool_call: 2, 333 ms/, s.stderr);
  assert.match(s.stderr, /agent_run: 1, 800 ms/, s.stderr);
  assert.match(s.stderr, /llm_usage: 1/, s.stderr);
  assert.match(s.stderr, /"toolchain": 2 runs, \d+ ms total/, s.stderr);
  assert.match(s.stderr, /tokens: 865 total/, s.stderr);
});

test('measurements AC-5: --project filters to that project and to paths under it', () => {
  const { env, parent, repoA } = populated();

  const abs = t.statsJson(env, ['--project', repoA]);
  assert.equal(abs.status, 0, abs.stderr);
  assert.equal(abs.report.project, repoA);
  assert.equal(abs.report.records, 4, 'projectA holds four records');
  assert.deepEqual(abs.report.counts, { agent_run: 1, gate_run: 1, llm_usage: 1, tool_call: 1 });

  const rel = t.statsJson(env, ['--project', 'projectA'], { cwd: parent });
  assert.equal(rel.status, 0, rel.stderr);
  assert.equal(rel.report.project, repoA, 'a relative project path resolves against the current directory');
  assert.equal(rel.report.records, 4);

  const under = t.statsJson(env, ['--project', parent]);
  assert.equal(under.status, 0, under.stderr);
  assert.equal(under.report.project, parent);
  assert.equal(under.report.records, 6, 'both projects lie under the parent path');

  const none = t.statsJson(env, ['--project', path.join(parent, 'nowhere')]);
  assert.equal(none.status, 0, none.stderr);
  assert.equal(none.report.records, 0);
});

test('measurements AC-5: --days bounds the window', () => {
  const { env } = populated();
  const dir = t.storeDir(env);
  const old = new Date(Date.now() - 45 * 86_400_000);
  const day = old.toISOString().slice(0, 10);
  const line = JSON.stringify({
    kind: 'tool_call', ts: old.toISOString(), harness: 'cli', project: '/old/project',
    session: 'old', tool: 'Read', duration_ms: 4242,
  });
  fs.writeFileSync(path.join(dir, `${day}.jsonl`), line + '\n');

  const thirty = t.statsJson(env, ['--days', '30']);
  assert.equal(thirty.status, 0, thirty.stderr);
  assert.equal(thirty.report.days, 30);
  assert.equal(thirty.report.records, 6, 'the 45-day-old record is outside a 30-day window');

  const sixty = t.statsJson(env, ['--days', '60']);
  assert.equal(sixty.status, 0, sixty.stderr);
  assert.equal(sixty.report.days, 60);
  assert.equal(sixty.report.records, 7, 'the 45-day-old record is inside a 60-day window');
  assert.equal(sixty.report.counts.tool_call, 3);
  assert.equal(sixty.report.duration_ms.tool_call, 333 + 4242);
});

test('measurements AC-5: usage errors exit 2', () => {
  const env = c.isolatedEnv();
  // Control: the command exists and a valid call succeeds. Without this, an
  // engine without the command at all — every call exits 2 — would pass.
  const ok = c.run(c.engine(), ['stats', '--format', 'json'], { cwd: env.CLAUDE_PLUGIN_DATA, env });
  assert.equal(ok.status, 0, `stats is not a usable command: ${ok.stdout}${ok.stderr}`);
  const bad = [
    ['--days', '0'],
    ['--days', '367'],
    ['--days', '-1'],
    ['--days', 'x'],
    ['--days'],
    ['--project', ''],
    ['--project'],
    ['--format', 'yaml'],
    ['--format', ''],
    ['--format'],
    ['--nope'],
    ['positional'],
  ];
  for (const args of bad) {
    const r = c.run(c.engine(), ['stats', ...args], { cwd: env.CLAUDE_PLUGIN_DATA, env });
    assert.equal(r.status, 2, `stats ${JSON.stringify(args)} exited ${r.status}, not 2: ${r.stdout}${r.stderr}`);
    assert.ok((r.stdout + r.stderr).trim().length > 0, `stats ${JSON.stringify(args)} said nothing`);
  }
});

test('measurements AC-5: with no store, the report says 0 records and exits 0', () => {
  const env = c.isolatedEnv();
  const txt = t.statsText(env);
  assert.equal(txt.status, 0, txt.stdout + txt.stderr);
  assert.equal(txt.stdout, '');
  assert.match(txt.stderr, /0 records/, txt.stderr);

  const json = t.statsJson(env);
  assert.equal(json.status, 0, json.stderr);
  assert.ok(json.report, json.stdout + json.stderr);
  assert.equal(json.report.records, 0);
  for (const k of KINDS) {
    assert.equal(json.report.counts[k], 0, `counts.${k}`);
    assert.equal(json.report.duration_ms[k], 0, `duration_ms.${k}`);
  }
  assert.deepEqual(json.report.gates, []);
  assert.deepEqual(json.report.tokens, {});
});

// AC-7 / SR-1 of docs/specs/loop-measurements.md: no network I/O exists in
// the measurement code path. The guarantee itself — the measurements and stats
// packages import no network package, and nothing in the path opens a
// connection — is asserted in the change's unit tests (an import allowlist)
// and checked in review; the spec says it is not testable offline beyond
// that. From outside, the most the measurements can show is that it works with
// every proxy pointing at a closed port: nothing in the path consults a
// proxy setting or needs a connection. Black-box: the engine built from this
// checkout by run.sh, its command line.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as c from './lib/common.mjs';
import * as t from './lib/measurements.mjs';

if (process.platform === 'win32') throw new Error('these tests cover Linux and macOS, as the engine does');

test('measurements AC-7: measurements work with every proxy pointing at a closed port', () => {
  const dead = 'http://127.0.0.1:1'; // nothing listens there
  const env = c.isolatedEnv({
    HTTP_PROXY: dead,
    HTTPS_PROXY: dead,
    ALL_PROXY: dead,
    http_proxy: dead,
    https_proxy: dead,
    all_proxy: dead,
  });
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });

  const g = c.gate(repo, ['--tier', 'fast'], { env });
  assert.equal(g.status, 0, g.stderr);

  const r1 = t.postHook(env, repo, t.observeEvent(repo, { duration_ms: 9 }));
  assert.equal(r1.status, 0, r1.stdout + r1.stderr);
  const r2 = t.postHook(env, repo, t.messageEndEvent(repo, { model: 'acc-model', usage: { input_tokens: 2, output_tokens: 3 } }));
  assert.equal(r2.status, 0, r2.stdout + r2.stderr);

  const s = t.statsJson(env);
  assert.equal(s.status, 0, s.stderr);
  assert.equal(s.report.counts.gate_run, 1);
  assert.equal(s.report.counts.tool_call, 1);
  assert.equal(s.report.counts.llm_usage, 1);
  assert.equal(s.report.duration_ms.tool_call, 9);
  assert.equal(s.report.tokens.total_tokens, 5);
});

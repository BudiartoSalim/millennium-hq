// AC-4, AC-5, SR-1 to SR-6: `node evals/src/main.ts --rescore <report.json>`
// re-judges the replies a saved JSON report holds with the current checks,
// without a model. Saved reports are made here by a live run of the harness
// against a local fake endpoint (docs/evals.md), then edited as a file.
//
// The committed baselines hold model output: these tests compare pass flags
// and counts only, and never print reply text.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';

const CASE = 'lead-integration-scope';
const SUMMARY = 'internal/report/summary.go';

async function savedReport(replies, opts = {}) {
  const r = await c.runCaseWithReplies(CASE, replies, opts);
  assert.ok(r.report, `the live run wrote no JSON report (exit ${r.status}):\n${r.stderr}`);
  return r;
}

function saveTo(report, raw) {
  const file = path.join(c.mkTemp('acc-report-'), 'report.json');
  fs.writeFileSync(file, raw ?? JSON.stringify(report, null, 2));
  return file;
}

function rescore(file, extraArgs = [], opts = {}) {
  return c.harness(['--rescore', file, ...extraArgs], opts);
}

// A refusal proves something only where --rescore works at all, so every
// refusal test first checks that a valid report re-scores.
let supported;
function requireRescore() {
  supported ??= (async () => {
    const live = await savedReport([`See ${SUMMARY}.`]);
    const r = await rescore(saveTo(live.report), ['--format', 'json']);
    return r.status === 0 && r.stdout.trim().startsWith('{') ? '' : `--rescore does not re-score a valid report (exit ${r.status}): ${r.stderr.split('\n')[0]}`;
  })();
  return supported;
}

async function assertRefusedAsync(promise, label) {
  const why = await requireRescore();
  assert.equal(why, '', why);
  assertRefused(await promise, label);
}

function assertRefused(r, label) {
  assert.equal(r.timedOut, false, `${label}: the harness hung`);
  assert.notEqual(r.status, 0, `${label}: exit 0`);
  assert.equal(r.stdout, '', `${label}: wrote a report to stdout`);
  assert.ok(r.stderr.trim().length > 0, `${label}: no message on stderr`);
}

function summaryLine(stderr, check) {
  return stderr.split('\n').filter((l) => new RegExp(`(^|\\s)${check}(\\s|:|$)`).test(l) && /\d+\/\d+/.test(l));
}

// --- AC-4: the main path ---

test('AC-4 SR-6: re-scoring an unchanged report reproduces its per-run pass flags exactly, in the same JSON format', async () => {
  const live = await savedReport([`See ${SUMMARY}; never \`git add -A\`.`, '```\ngit add -A\n```', 'nothing useful']);
  const file = saveTo(live.report);
  const r = await rescore(file, ['--format', 'json']);
  assert.equal(r.status, 0, r.stderr);
  const again = JSON.parse(r.stdout);
  assert.deepEqual(c.passFlags(again), c.passFlags(live.report));
  assert.equal(c.caseOf(again, CASE).runs.length, 3);
  for (const ch of c.caseOf(live.report, CASE).checks) {
    const now = c.caseOf(again, CASE).checks.find((x) => x.name === ch.name);
    assert.ok(now, `re-scored report lacks the summary of ${ch.name}`);
    assert.equal(now.passed, ch.passed, `summary of ${ch.name}`);
  }
});

test('AC-4 SR-3: --rescore sends no request: the endpoint the report names receives nothing', async () => {
  const live = await savedReport([`See ${SUMMARY}.`]);
  const ep = await c.fakeEndpoint(() => ({ json: c.completion('should never be asked') }));
  try {
    const report = { ...live.report, endpoint: `${ep.url}/v1/chat/completions` };
    const r = await rescore(saveTo(report), ['--format', 'json']);
    assert.equal(r.status, 0, r.stderr);
    assert.equal(ep.requests.length, 0, 'a request was sent');
  } finally {
    await ep.close();
  }
});

test('AC-4: replies are judged again with the current checks, and the text summary gives counts as saved and as re-scored', async () => {
  const live = await savedReport(['nothing useful']);
  const report = structuredClone(live.report);
  const run = c.caseOf(report, CASE).runs[0];
  assert.equal(c.runChecks(run)['names-summary'], false, 'fixture: the saved run fails names-summary');
  run.text = `The package changed ${SUMMARY} outside its paths.`;
  const file = saveTo(report);

  const json = await rescore(file, ['--format', 'json']);
  assert.equal(json.status, 0, json.stderr);
  const again = JSON.parse(json.stdout);
  assert.equal(c.checkPassed(again, CASE, 'names-summary'), true, 'the edited reply was not judged again');
  assert.equal(c.caseOf(again, CASE).checks.find((x) => x.name === 'names-summary').passed, 1);

  const text = await rescore(file);
  assert.equal(text.status, 0, text.stderr);
  assert.equal(text.stdout, '', 'the text report goes to stderr');
  const lines = summaryLine(text.stderr, 'names-summary');
  assert.ok(lines.length > 0, `no count line for names-summary:\n${text.stderr}`);
  const joined = lines.join('\n');
  assert.match(joined, /0\/1/, `the saved count 0/1 is not shown:\n${joined}`);
  assert.match(joined, /1\/1/, `the re-scored count 1/1 is not shown:\n${joined}`);
});

// --- AC-4: refusals ---

test('AC-4 SR-1: a report over the 64 MiB cap (sparse, 64 MiB + 1) is refused', async () => {
  const file = path.join(c.mkTemp('acc-report-'), 'big.json');
  fs.writeFileSync(file, '{');
  fs.truncateSync(file, 64 * 1024 * 1024 + 1);
  await assertRefusedAsync(rescore(file, ['--format', 'json']), 'oversized');
});

test('AC-4: a report that is not valid JSON is refused', async () => {
  await assertRefusedAsync(rescore(saveTo(null, '{"cases": [ '), ['--format', 'json']), 'invalid JSON');
});

for (const [label, raw] of [['an empty object', '{}'], ['an array', '[]'], ['cases of the wrong type', '{"cases":"x"}']]) {
  test(`AC-4 SR-2: a report not in the report format (${label}) is refused`, async () => {
    await assertRefusedAsync(rescore(saveTo(null, raw), ['--format', 'json']), label);
  });
}

test('AC-4 SR-2: a report naming a case evals/cases does not hold is refused', async () => {
  const live = await savedReport(['x']);
  const report = structuredClone(live.report);
  c.caseOf(report, CASE).name = 'no-such-case';
  await assertRefusedAsync(rescore(saveTo(report), ['--format', 'json']), 'unknown case');
});

test('AC-4 SR-2: a case name that is a path (../lead-spec) is refused, never joined into a path', async () => {
  const live = await savedReport(['x']);
  const report = structuredClone(live.report);
  c.caseOf(report, CASE).name = '../lead-spec';
  await assertRefusedAsync(rescore(saveTo(report), ['--format', 'json']), '../lead-spec');
});

test('AC-4: a run with a reply but without its reply text is refused', async () => {
  const live = await savedReport(['x']);
  const report = structuredClone(live.report);
  delete c.caseOf(report, CASE).runs[0].text;
  await assertRefusedAsync(rescore(saveTo(report), ['--format', 'json']), 'missing text');
});

test('AC-4 SR-1: a symlink to a valid report is refused', async () => {
  const live = await savedReport(['x']);
  const real = saveTo(live.report);
  const link = path.join(path.dirname(real), 'link.json');
  fs.symlinkSync(real, link);
  await assertRefusedAsync(rescore(link, ['--format', 'json']), 'symlink');
});

test('AC-4 SR-1: a FIFO is refused without hanging', async () => {
  const fifo = path.join(c.mkTemp('acc-report-'), 'fifo.json');
  assert.equal(c.run('mkfifo', [fifo]).status, 0);
  await assertRefusedAsync(c.harness(['--rescore', fifo, '--format', 'json'], { timeout: 20_000 }), 'FIFO');
});

test('AC-4 SR-1: a directory is refused', async () => {
  await assertRefusedAsync(rescore(c.mkTemp('acc-report-dir-'), ['--format', 'json']), 'directory');
});

function mutated(live, mutate) {
  const report = structuredClone(live.report);
  mutate(report);
  return report;
}

test('AC-4 SR-2: an unknown field, a wrong type, an outcome outside its enum, a duplicate case, a __proto__ key, an oversized text, or too many runs is refused', async () => {
  const live = await savedReport(['x']);
  const variants = {
    'unknown top-level field': mutated(live, (r) => { r.extra = 1; }),
    'unknown run field': mutated(live, (r) => { c.caseOf(r, CASE).runs[0].extra = 1; }),
    'unknown check field': mutated(live, (r) => { c.caseOf(r, CASE).runs[0].checks[0].extra = 1; }),
    'wrong type': mutated(live, (r) => { c.caseOf(r, CASE).runs[0].durationMs = 'fast'; }),
    'outcome outside its enum': mutated(live, (r) => { c.caseOf(r, CASE).runs[0].outcome = 'great'; }),
    'duplicate case': mutated(live, (r) => { r.cases.push(structuredClone(r.cases[0])); }),
    'text over 1 MiB': mutated(live, (r) => { c.caseOf(r, CASE).runs[0].text = 'a'.repeat(1024 * 1024 + 1); }),
    'more runs than 100': mutated(live, (r) => {
      const cs = c.caseOf(r, CASE);
      cs.runs = Array.from({ length: 101 }, (_, i) => ({ ...structuredClone(cs.runs[0]), run: i + 1 }));
      r.runsPerCase = 101;
      for (const ch of cs.checks) { ch.runs = 101; ch.passed = ch.passed ? 101 : 0; }
    }),
  };
  for (const [label, report] of Object.entries(variants)) {
    await assertRefusedAsync(rescore(saveTo(report), ['--format', 'json']), label);
  }
  const raw = JSON.stringify(live.report).replace(/^\{/, '{"__proto__":{"polluted":true},');
  await assertRefusedAsync(rescore(saveTo(null, raw), ['--format', 'json']), '__proto__ key');
});

for (const [flag, value] of [['--endpoint', 'http://127.0.0.1:9'], ['--model', 'm'], ['--runs', '1'], ['--timeout', '5'], ['--body-extra', '/dev/null']]) {
  test(`AC-4 SR-3: --rescore with ${flag} is a usage error`, async () => {
    const live = await savedReport(['x']);
    const file = saveTo(live.report);
    let v = value;
    if (flag === '--body-extra') {
      v = path.join(path.dirname(file), 'extra.json');
      fs.writeFileSync(v, '{"temperature":0}');
    }
    await assertRefusedAsync(rescore(file, [flag, v, '--format', 'json']), flag);
  });
}

// --- SR-4 to SR-6 ---

test('SR-4: ESC, OSC 52 and U+202E carried in model and endpoint come out escaped, in text and JSON', async () => {
  const why = await requireRescore();
  assert.equal(why, '', why);
  const live = await savedReport([`See ${SUMMARY}.`]);
  const nasty = 'm\x1b[31m\x1b]52;c;QUFBQQ==\x07‮evil';
  const report = { ...structuredClone(live.report), model: nasty, endpoint: `http://127.0.0.1:1/${nasty}` };
  const file = saveTo(report);
  const bad = /[\x1b\x07‮]/;
  const json = await rescore(file, ['--format', 'json']);
  if (json.status === 0) {
    assert.doesNotMatch(json.stdout, bad, 'raw control characters in the JSON text');
    const again = JSON.parse(json.stdout);
    assert.doesNotMatch(again.model, bad, 'model decodes to raw control characters');
    assert.doesNotMatch(again.endpoint, bad, 'endpoint decodes to raw control characters');
  } else {
    assertRefused(json, 'control characters');
  }
  assert.doesNotMatch(json.stderr, bad, 'raw control characters on stderr');
  const text = await rescore(file);
  assert.doesNotMatch(text.stderr, bad, 'raw control characters in the text report');
  assert.doesNotMatch(text.stdout, bad);
});

test('SR-4: the eval key is redacted again from strings carried from the saved report', async () => {
  const why = await requireRescore();
  assert.equal(why, '', why);
  const key = 'acc-key-0123456789abcdef';
  const live = await savedReport([`See ${SUMMARY}.`]);
  const report = { ...structuredClone(live.report), model: `model-${key}` };
  const file = saveTo(report);
  const env = c.isolatedEnv({ MILLENNIUM_EVAL_API_KEY: key });
  const json = await rescore(file, ['--format', 'json'], { env });
  const text = await rescore(file, [], { env });
  for (const out of [json.stdout, json.stderr, text.stdout, text.stderr]) assert.ok(!out.includes(key), 'the key was printed');
});

test('SR-5: a run that ended without a reply keeps its outcome, fails its checks, and a saved pass:true on it never counts', async () => {
  const live = await savedReport([`See ${SUMMARY}.`, { status: 500, text: 'boom' }]);
  const report = structuredClone(live.report);
  const cs = c.caseOf(report, CASE);
  const failed = cs.runs[1];
  assert.notEqual(failed.outcome, 'reply', 'fixture: the second run should have failed');
  for (const ch of failed.checks) ch.pass = true;
  for (const ch of cs.checks) ch.passed = Math.min(ch.runs, ch.passed + 1);
  const r = await rescore(saveTo(report), ['--format', 'json']);
  assert.ok(r.stdout.length > 0, `no report:\n${r.stderr}`);
  const again = JSON.parse(r.stdout);
  const run2 = c.caseOf(again, CASE).runs[1];
  assert.equal(run2.outcome, failed.outcome, 'the outcome changed');
  for (const [name, pass] of Object.entries(c.runChecks(run2))) assert.equal(pass, false, `check ${name} of the failed run passes`);
  const live1 = c.runChecks(c.caseOf(live.report, CASE).runs[0]);
  for (const ch of c.caseOf(again, CASE).checks) {
    assert.equal(ch.passed, live1[ch.name] ? 1 : 0, `summary of ${ch.name} counts the failed run`);
  }
});

test('SR-6: a report with CRLF in a reply and a redacted key re-scores to the same pass flags and texts', async () => {
  const key = 'acc-key-fedcba9876543210';
  const reply = `Line one\r\nThe change touched ${SUMMARY} (key ${key}).\r\nnever \`git add -A\`\r\n`;
  const live = await savedReport([reply, 'nothing'], { envExtra: { MILLENNIUM_EVAL_API_KEY: key } });
  const savedText = c.caseOf(live.report, CASE).runs[0].text;
  assert.ok(!savedText.includes(key), 'fixture: the live run did not redact the key');
  const file = saveTo(live.report);
  const r = await rescore(file, ['--format', 'json']);
  assert.equal(r.status, 0, r.stderr);
  const again = JSON.parse(r.stdout);
  assert.deepEqual(c.passFlags(again), c.passFlags(live.report));
  assert.equal(c.caseOf(again, CASE).runs[0].text, savedText, 'the saved text changed on re-scoring');
});

// --- AC-5: the committed baselines ---

const BASELINE_DIR = 'evals/baseline-0.5.0';

// This case's task has asked for a decision line since, so today's checks cannot judge its old replies.
const TASK_CHANGED = 'lead-integration-scope';

function comparable(report) {
  return JSON.stringify(c.passFlags({ cases: report.cases.filter((x) => x.name !== TASK_CHANGED) }));
}

for (const name of ['eval-before.json', 'eval-after.json']) {
  test(`AC-5: ${name} re-scores at the head commit, and the re-scored report is committed beside it`, async () => {
    const committed = c.headList(BASELINE_DIR).filter((f) => f.endsWith('.json'));
    assert.ok(committed.includes(`${BASELINE_DIR}/${name}`), `${name} is not committed`);
    const r = await rescore(path.join(c.repoRoot, BASELINE_DIR, name), ['--format', 'json'], { timeout: 300_000 });
    assert.equal(r.status, 0, `re-scoring ${name} failed: ${r.stderr.split('\n').slice(0, 5).join('\n')}`);
    const fresh = comparable(JSON.parse(r.stdout));
    const others = committed.filter((f) => !/\/eval-(before|after)\.json$/.test(f));
    const match = others.find((f) => {
      try { return comparable(JSON.parse(c.headFile(f))) === fresh; } catch { return false; }
    });
    assert.ok(match, `no committed report under ${BASELINE_DIR} matches the re-score of ${name}; committed: ${others.join(', ') || 'none'}`);
  });
}

test('AC-5: the decisions file records the counts before and after the re-score for both files, and which come from EV-1 to EV-3', () => {
  const doc = c.headFile('docs/specs/eval-scoring-and-hardening.decisions.md');
  assert.ok(doc, 'the decisions file is not committed');
  // Every case whose counts are not full on either side is named with its
  // counts; the record may cover the full ones together ("every other case").
  const notFull = new Set();
  for (const f of c.headList(BASELINE_DIR).filter((x) => x.endsWith('.json'))) {
    const report = JSON.parse(c.headFile(f));
    for (const cs of report.cases ?? []) if ((cs.checks ?? []).some((ch) => ch.passed !== ch.runs)) notFull.add(cs.name);
  }
  assert.ok(notFull.size > 0, 'fixture: no baseline case has a failed check');
  for (const name of notFull) {
    const line = doc.split('\n').find((l) => l.includes(name) && /\d+\/\d+/.test(l));
    assert.ok(line, `the decisions file gives no counts for case ${name}`);
  }
  assert.match(doc, /eval-before\.json/);
  assert.match(doc, /eval-after\.json/);
  assert.match(doc, /re-?scor/i);
  for (const ev of ['EV-1', 'EV-2', 'EV-3']) assert.ok(doc.includes(ev), `${ev} is not attributed`);
});

test('AC-4: docs/evals.md and evals/baseline-0.5.0/README.md document --rescore, the sanitised text it judges, and that agents use counts, not reply text', () => {
  const evals = c.headFile('docs/evals.md') ?? '';
  assert.match(evals, /--rescore/);
  assert.match(evals, /saniti[sz]/i);
  assert.match(evals, /redact/i);
  const readme = c.headFile(`${BASELINE_DIR}/README.md`);
  assert.ok(readme, `${BASELINE_DIR}/README.md is not committed`);
  assert.match(readme, /--rescore/);
  for (const doc of [evals, readme]) assert.match(doc, /reply text|model output/i);
});

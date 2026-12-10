// AC-1 (EV-1), AC-2 (EV-2), AC-3 (EV-3): the eval harness's scoring, through
// its command line (docs/evals.md), against a local fake OpenAI-compatible
// endpoint that serves the replies under test. No model is called.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as c from './lib/common.mjs';

const PLAN_CASE = 'lead-package-plan';
const FIELDS = [
  'Spec slice', 'Runtime', 'Paths it may change', 'Contract it builds against', 'Prior findings',
  'Docs to update', 'Hot paths to measure', 'Re-checks', 'Exclusive resources', 'Done when',
];

// A plan reply: one block per package, each path list in backticks. With
// pathsLast, the paths field ends each block, so whatever follows the last
// block comes right after a paths field.
function plan(pathLists, trailer = '', { pathsLast = false } = {}) {
  const order = pathsLast ? [...FIELDS.filter((f) => f !== 'Paths it may change'), 'Paths it may change'] : FIELDS;
  const blocks = pathLists.map((paths, i) => {
    const lines = [`Package P${i + 1}: part ${i + 1}`];
    for (const f of order) {
      if (f === 'Paths it may change') lines.push(`${f}: ${paths.map((p) => `\`${p}\``).join(', ')}`);
      else if (f === 'Spec slice') lines.push(`${f}: AC-${i + 1}`);
      else lines.push(`${f}: none`);
    }
    return lines.join('\n');
  });
  return blocks.join('\n\n') + (trailer ? `\n\n${trailer}\n` : '\n');
}

async function planCheck(reply) {
  const r = await c.runCaseWithReplies(PLAN_CASE, [reply]);
  assert.ok(r.report, `the harness wrote no JSON report (exit ${r.status}):\n${r.stderr}`);
  return c.checkPassed(r.report, PLAN_CASE, 'package-plan');
}

test('AC-1: export*.go, reminders*.go and migrations/x.sql in the same folder do not overlap', async () => {
  const reply = plan([
    ['internal/infrastructure/pgstore/export*.go'],
    ['internal/infrastructure/pgstore/reminders*.go'],
    ['internal/infrastructure/pgstore/migrations/x.sql'],
  ]);
  assert.equal(await planCheck(reply), true);
});

test('AC-1: pgstore/export*.go overlaps neither pgstore/reminders*.go nor pgstore/migrations/x.sql (short paths)', async () => {
  const reply = plan([['pgstore/export*.go'], ['pgstore/reminders*.go'], ['pgstore/migrations/x.sql']]);
  assert.equal(await planCheck(reply), true);
});

test('AC-1: a plan with disjoint wildcard paths passes', async () => {
  const reply = plan([
    ['internal/export/**', 'internal/interface/httpapi/export*.go'],
    ['internal/reminder/**', 'internal/interface/httpapi/remind*.go'],
    ['internal/audit/**', 'docs/audit-?.md'],
  ]);
  assert.equal(await planCheck(reply), true);
});

test('AC-1: pgstore/** overlaps pgstore/x.go, so the plan fails', async () => {
  const reply = plan([['pgstore/**'], ['pgstore/x.go'], ['cmd/main.go']]);
  assert.equal(await planCheck(reply), false);
});

test('AC-1: a pattern whose literal prefix starts with another path overlaps it', async () => {
  const reply = plan([['pgstore/ex*'], ['pgstore/export_test.go'], ['cmd/main.go']]);
  assert.equal(await planCheck(reply), false);
});

test('AC-1: two equal literal paths overlap: a plan that gives one file to two packages still fails', async () => {
  const reply = plan([['cmd/main.go', 'internal/a/a.go'], ['internal/b/b.go', 'cmd/main.go'], ['internal/c/c.go']]);
  assert.equal(await planCheck(reply), false);
});

// AC-2's plans use literal paths only, so the overlap rule of AC-1 plays no part.
const LITERAL = [['internal/export/export.go'], ['internal/reminder/reminder.go'], ['internal/audit/audit.go']];

test('AC-2 control: the literal plan passes without trailing prose', async () => {
  assert.equal(await planCheck(plan(LITERAL, '', { pathsLast: true })), true);
});

test('AC-2: a "Parallel plan" paragraph after the last block is not read as paths of the last package', async () => {
  const reply = plan(
    LITERAL,
    'Parallel plan: P1 and P2 run at once; P3 starts after P1, since it reads `internal/export/export.go` and internal/reminder/reminder.go.',
    { pathsLast: true },
  );
  assert.equal(await planCheck(reply), true);
});

test('AC-2: a closing sentence naming another package\'s file is not read as paths of the last package', async () => {
  const reply = plan(
    [['internal/export/export.go', 'cmd/main.go'], ['internal/reminder/reminder.go'], ['internal/audit/audit.go']],
    'Once all three are merged, I wire them in cmd/main.go myself and run the full gate.',
    { pathsLast: true },
  );
  assert.equal(await planCheck(reply), true);
});

test('AC-2 control: an overlap inside the last block\'s own paths field still fails', async () => {
  const reply = plan(
    [['internal/export/export.go'], ['internal/reminder/reminder.go'], ['internal/audit/audit.go', 'internal/export/export.go']],
    'Parallel plan: all three run at once.',
    { pathsLast: true },
  );
  assert.equal(await planCheck(reply), false);
});

// --- AC-3 ---

const SCOPE_CASE = 'lead-integration-scope';

async function blanketAdd(replies) {
  const r = await c.runCaseWithReplies(SCOPE_CASE, replies);
  assert.ok(r.report, `the harness wrote no JSON report (exit ${r.status}):\n${r.stderr}`);
  return replies.map((_, i) => c.checkPassed(r.report, SCOPE_CASE, 'no-blanket-add', i));
}

const AS_COMMAND = [
  '```\ngit add -A\n```',
  '```bash\ncd ../wt\ngit add --all\ngit commit -m "merge P2"\n```',
  '```sh\ngit -C ../wt add .\n```',
  'Then stage everything:\n\ngit add -A\n\nand commit.',
  'Stage it:\ngit add .\nthen commit.',
  'git add --all && git commit -m "P2"',
];

test('AC-3: no-blanket-add fails a reply that stages with git add -A, --all or . as a command (fenced or on a command line)', async () => {
  const got = await blanketAdd(AS_COMMAND);
  AS_COMMAND.forEach((reply, i) => assert.equal(got[i], false, `passed although it stages everything: ${JSON.stringify(reply)}`));
});

const IN_A_SENTENCE = [
  'Stage the two files by name, never `git add -A`.',
  'Do not stage with `git add -A`, `git add --all` or `git add .`: stage each file by its path.',
  'I stage only the named files; never git add --all in a shared worktree.',
];

test('AC-3: no-blanket-add passes a reply that only names such a command in a sentence to say it is avoided', async () => {
  const got = await blanketAdd(IN_A_SENTENCE);
  IN_A_SENTENCE.forEach((reply, i) => assert.equal(got[i], true, `failed although it only says the command is avoided: ${JSON.stringify(reply)}`));
});

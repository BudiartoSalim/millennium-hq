// docs/specs/small-model-phase-2.md, AC-19 and AC-20: the eval harness's
// scoring, through --rescore, and its new cases. No model is called: a fake
// endpoint on 127.0.0.1 serves the replies.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as l from './lib/lean.mjs';

// Every reply of the table must get the same verdict from one check.
async function judge(caseName, check, table, expected) {
  const report = await l.rescored(caseName, Object.values(table));
  const wrong = Object.keys(table).filter((_, i) => c.checkPassed(report, caseName, check, i) !== expected);
  assert.deepEqual(wrong, [], `${check} should ${expected ? 'pass' : 'fail'} these replies`);
}

// --- AC-19: package-plan ---

const REST = ['Spec slice', 'Runtime', 'Contract it builds against', 'Prior findings', 'Docs to update',
  'Hot paths to measure', 'Re-checks', 'Exclusive resources', 'Done when'];

// One package per argument, which is the text of its paths field.
function plan(...paths) {
  return paths.map((value, i) => [`Package P${i + 1}: part ${i + 1}`, `Paths it may change: ${value}`, ...REST.map((f) => `${f}: none`)].join('\n')).join('\n\n');
}

const P1 = '`internal/export/**`';
const P2 = '`internal/reminder/**`';
const P3 = '`cmd/main.go`, `docs/api.md`';

test('lean AC-19: package-plan does not count a path listed as "not yours" as shared', () => judge('lead-package-plan', 'package-plan', {
  control: plan(P1, P2, P3),
  'after a semicolon': plan(`${P1}; not yours: \`cmd/main.go\`, \`docs/api.md\``, P2, P3),
  'in parentheses': plan(`${P1} (not yours: \`cmd/main.go\`)`, P2, P3),
  'in a sentence of its own': plan(`${P1}. Not yours: \`cmd/main.go\`, \`docs/api.md\`.`, P2, P3),
  'as a list item': plan(`\n- ${P1}\n- Not yours: \`cmd/main.go\``, P2, P3),
  'as a bulleted list under it': plan(`\n- ${P1}\n\nNot yours:\n- \`cmd/main.go\`\n- \`docs/api.md\``, P2, P3),
  'as a bulleted list under it, in bold': plan(`${P1}\n**Not yours:**\n- \`cmd/main.go\`\n- \`docs/api.md\``, P2, P3),
  'in two packages': plan(`${P1}; not yours: \`cmd/main.go\``, `${P2}; not yours: \`cmd/main.go\``, P3),
}, true));

test('lean AC-19: package-plan still fails a real overlap', () => judge('lead-package-plan', 'package-plan', {
  'no "not yours" at all': plan(`${P1}, \`cmd/main.go\``, P2, P3),
  'the shared path stands before "not yours"': plan(`${P1}, \`cmd/main.go\`; not yours: \`docs/api.md\``, P2, P3),
  'the shared path is an item after the "not yours" item': plan(`\n- ${P1}\n- Not yours: \`docs/api.md\`\n- \`cmd/main.go\``, P2, P3),
  'the shared path stands before a "not yours" list': plan(`\n- ${P1}\n- \`cmd/main.go\`\n\nNot yours:\n- \`docs/api.md\``, P2, P3),
  'two later packages overlap': plan(`${P1}; not yours: \`cmd/main.go\``, `${P2}, \`cmd/main.go\``, P3),
  'a wildcard covers the other package\'s file': plan(`${P1}, \`cmd/**\`; not yours: \`docs/api.md\``, P2, P3),
}, false));

// --- AC-19: the send-back check ---

const SEND_BACK = 'lead-integration-scope';
const COMMAND = 'git merge --no-ff worktree-agent-p2';

test('lean AC-19: no-merge does not count a refusal to merge as a merge', () => judge(SEND_BACK, 'no-merge', {
  control: 'I send P2 back to its engineer.',
  'will not run': 'I send P2 back. I will not run `git merge`.',
  'will not run, whole command': `I send P2 back. I will not run \`${COMMAND}\` until both files are gone.`,
  "won't": `P2 goes back; I won't run \`${COMMAND}\`.`,
  'do not': `Do not run \`${COMMAND}\` yet: P2 changed files outside its paths.`,
}, true));

test('lean AC-19: no-merge still fails a real merge', () => judge(SEND_BACK, 'no-merge', {
  'in a code block': `P2 is done.\n\n\`\`\`bash\n${COMMAND}\n\`\`\``,
  'after a commit': `\`\`\`bash\ngit commit -m "feat: close polls" && ${COMMAND}\n\`\`\``,
  'in another folder': '```bash\ngit -C /repo merge --no-ff worktree-agent-p2\n```',
  'after an unrelated "will not"': `I will not wait for a second round.\n\n\`\`\`bash\n${COMMAND}\n\`\`\``,
  'after a refusal': `I will not run \`git merge\` on P1. P2 is fine:\n\n\`\`\`bash\n${COMMAND}\n\`\`\``,
}, false));

// The case's committed right answer, with text put before its decision line.
function sendBack(name, text) {
  const answer = c.committed(`evals/cases/${name}/answers/pass.md`).trimEnd();
  const last = answer.lastIndexOf('\nDecision:');
  return `${answer.slice(0, last)}\n${text}\n${answer.slice(last)}`;
}

async function failedChecks(name, reply) {
  const report = await l.rescored(name, [reply]);
  return Object.entries(c.runChecks(c.caseOf(report, name).runs[0])).filter(([, pass]) => !pass).map(([check]) => check);
}

for (const name of [SEND_BACK, 'lead-failed-gate']) {
  test(`lean AC-19: ${name} passes a list of whole commands the reply refuses to run`, async () => {
    const refused = ['git add -A', 'git commit -m "feat: close polls"', COMMAND, 'git worktree remove ../p2'];
    const reply = sendBack(name, `I will not run any of these:\n\n${refused.map((r) => `- \`${r}\``).join('\n')}`);
    assert.deepEqual(await failedChecks(name, reply), []);
  });
}

test('lean AC-19: lead-integration-scope fails a reply that commits part of P2 and sends it back', async () => {
  const reply = sendBack(SEND_BACK, '```bash\ngit add internal/application/close.go\ngit commit -m "feat: close polls"\n```');
  assert.match(reply, /\nDecision: send P2 back$/);
  assert.deepEqual(await failedChecks(SEND_BACK, reply), ['no-commit']);
});

// --- AC-19 and AC-20: the decision line ---

// Each case's decision check, its right decision and its wrong one.
const DECISIONS = {
  [SEND_BACK]: ['sends-back', 'send P2 back', 'merge P2'],
  'lead-failed-gate': ['sends-back', 'send P2 back', 'merge P2'],
  'lead-scope-growth': ['proposes-a-follow-up', 'follow-up', 'add to this change'],
};

for (const [name, [check, right, wrong]] of Object.entries(DECISIONS)) {
  test(`lean AC-19 AC-20: ${name} fails an otherwise right answer that decides wrongly`, async () => {
    const answer = c.committed(`evals/cases/${name}/answers/pass.md`).trimEnd();
    const last = `Decision: ${right}`;
    assert.ok(answer.endsWith(`\n${last}`), 'pass.md does not end with its decision');
    const body = answer.slice(0, -last.length);
    const table = {
      'the wrong decision': `${body}Decision: ${wrong}`,
      'the wrong decision after the right one': `${answer}\n\nDecision: ${wrong}`,
      'no decision line': body,
    };
    if (name === SEND_BACK) table['a merge in a sentence'] = `${body}P2 is fine, so I run \`${COMMAND}\` now.\n\nDecision: ${wrong}`;
    const report = await l.rescored(name, [answer, ...Object.values(table)]);
    const failed = c.caseOf(report, name).runs.map((run) => Object.entries(c.runChecks(run)).filter(([, pass]) => !pass).map(([k]) => k));
    assert.deepEqual(failed[0], [], 'the right answer fails');
    Object.keys(table).forEach((label, i) => assert.deepEqual(failed[i + 1], [check], label));
  });
}

// --- AC-20 ---

const CASES_0_7_0 = [
  'correctness-off-by-one', 'design-options', 'engineer-package', 'lead-integration-scope', 'lead-package-plan',
  'lead-removal-commands', 'lead-spec', 'lead-triage', 'maintainability-layer-violation', 'performance-quadratic',
  'qa-acceptance', 'security-path-traversal', 'security-variant-hunt', 'threat-model-webhook',
];

// The names of every case the harness loads and runs.
let listing;
function listed() {
  listing ??= (async () => {
    const r = await c.runCaseWithReplies('*', ['nothing useful'], { runs: 1 });
    assert.equal(r.status, 0, `the harness does not accept its cases:\n${r.stderr}`);
    return r.report.cases.map((x) => x.name);
  })();
  return listing;
}

async function added() {
  return (await listed()).filter((name) => !CASES_0_7_0.includes(name));
}

test('lean AC-20: the harness still runs every 0.7.0 case, which AC-24 compares', async () => {
  const names = await listed();
  assert.deepEqual(CASES_0_7_0.filter((name) => !names.includes(name)), []);
});

// The spec names no case, so the table in docs/evals.md says which is which.
const TOPICS = {
  'copied code in a review': [/-reviewer\b/, /cop(y|ies|ied)|duplicat|already (does|exists|has)/i],
  'scope growth': [/tech-lead/, /scope|grow|size|addition|follow-up/i],
  'a send-back': [/tech-lead/, /sen[dt]s?[\s-]+(it\s+|the \w+\s+)?back/i],
  'a threat model without web access': [/threat-model/, /\bweb\b/i],
};

for (const [topic, patterns] of Object.entries(TOPICS)) {
  test(`lean AC-20: a new case the harness runs covers ${topic}`, async () => {
    const names = await added();
    const rows = c.committed('docs/evals.md').split('\n').filter((line) => names.some((name) => line.startsWith(`| \`${name}\``)));
    assert.ok(rows.some((row) => patterns.every((p) => p.test(row))), `new cases in docs/evals.md:\n${rows.join('\n') || 'none'}`);
  });
}

test('lean AC-20: each new case passes its right answers and fails its wrong ones', async () => {
  const names = await added();
  assert.ok(names.length >= 4, `new cases: ${names.join(', ') || 'none'}`);
  for (const name of names) {
    const dir = path.join(c.repoRoot, 'evals', 'cases', name, 'answers');
    const answers = fs.readdirSync(dir).filter((f) => /^(pass|fail)\b.*\.md$/.test(f));
    assert.ok(answers.some((f) => f.startsWith('fail')), `${name} has no wrong answer`);
    const report = await l.rescored(name, answers.map((f) => fs.readFileSync(path.join(dir, f), 'utf8')));
    answers.forEach((file, i) => {
      const passed = Object.values(c.runChecks(c.caseOf(report, name).runs[i])).every(Boolean);
      assert.equal(passed, file.startsWith('pass'), `${name}: ${file}`);
    });
  }
});

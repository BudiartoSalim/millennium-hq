// docs/specs/hook-runs-only-trusted-code.md, SR-24 and SR-24a, SR-24b,
// SR-24e, SR-24f (T3, T4, U-31, U-32, U-34): what the session's project is.
// CLAUDE_PROJECT_DIR must be an absolute path with no `..` part naming an
// existing folder (an empty value counts as unset; unset, as on pi, the
// hook's cwd takes its place); the project is the nearest repository at or
// above it plus every opted-in repository around it, and any folder from
// there up to the root holding the config file with no .git blocks, however
// many .git folders lie below it; the CLI acts on its own folder only; a Stop
// blocked by the project from outside it says so, and still escalates after
// three.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as d from './lib/deadlines.mjs';

const SUBAGENT = { agent_id: 'a1', agent_type: 'software-engineer' };

// Every hook, from cwd. A short timeout: a hook that waited on a FIFO named
// by CLAUDE_PROJECT_DIR would otherwise hold the file up.
function everyHook(cwd, env, file = path.join(cwd, 'notes.txt')) {
  const t = { timeout: 30_000 };
  return {
    SessionStart: d.hook('SessionStart', { cwd, env, fields: { source: 'startup' }, ...t }),
    SubagentStart: d.hook('SubagentStart', { cwd, env, fields: SUBAGENT, ...t }),
    'PreToolUse Write': d.hook('PreToolUse', { cwd, env, file, ...t }),
    'PreToolUse Bash': d.hook('PreToolUse', { cwd, env, fields: { tool_name: 'Bash', tool_input: { command: 'ls' } }, ...t }),
    Stop: d.hook('Stop', { cwd, env, ...t }),
    SubagentStop: d.hook('SubagentStop', { cwd, env, fields: SUBAGENT, ...t }),
  };
}

// Asserts that every run blocked with a message matching re, listing every
// hook that did not, not only the first.
function assertAllBlock(runs, re, what) {
  const wrong = [];
  for (const [name, r] of Object.entries(runs)) {
    if (r.decision !== 'deny' && r.decision !== 'block') wrong.push(`${name} did not block:\n${d.show(r)}`);
    else if (!re.test(r.reason)) wrong.push(`${name}'s message does not match ${re}:\n${r.reason}`);
  }
  assert.deepEqual(wrong, [], `${what}:\n${wrong.join('\n')}`);
}

function assertAllAllow(runs, names, what) {
  const wrong = names.filter((n) => runs[n].decision !== 'allow').map((n) => `${n}:\n${d.show(runs[n])}`);
  assert.deepEqual(wrong, [], `${what}:\n${wrong.join('\n')}`);
}

const GUARD_AND_STOPS = ['PreToolUse Write', 'PreToolUse Bash', 'Stop', 'SubagentStop'];

// --- SR-24, SR-24a: CLAUDE_PROJECT_DIR's value ---------------------------------

test('trusted SR-24a control: an absolute CLAUDE_PROJECT_DIR naming a clean opted-in project: the guard and the Stops pass', () => {
  const repo = d.shellRepo();
  assertAllAllow(everyHook(repo, d.sessionEnv({ CLAUDE_PROJECT_DIR: repo })), GUARD_AND_STOPS, 'with an absolute CLAUDE_PROJECT_DIR');
});

// Each relative value names the project from the working directory the
// hooks run in, so a hook that resolved it there would pass.
for (const value of ['.', '../repo']) {
  test(`trusted SR-24 SR-24a: a relative CLAUDE_PROJECT_DIR (${value}) blocks every hook with a message naming CLAUDE_PROJECT_DIR`, () => {
    const repo = d.shellRepo();
    assert.equal(path.basename(repo), 'repo');
    assertAllBlock(everyHook(repo, d.sessionEnv({ CLAUDE_PROJECT_DIR: value })), /CLAUDE_PROJECT_DIR/, `with CLAUDE_PROJECT_DIR=${value}`);
  });
}

// Values that are absolute but name no folder the project could be, or name
// it through a `..` part. The `..` value resolves to the project, so a hook
// that resolved it would pass.
const BAD_VALUES = [
  ['an absolute path with a .. part', (repo) => {
    fs.mkdirSync(path.join(path.dirname(repo), 'x'));
    return path.join(path.dirname(repo), 'x') + '/../repo';
  }],
  ['a missing path', (repo) => path.join(path.dirname(repo), 'missing')],
  ['a regular file', (repo) => path.join(repo, 'README.md')],
  ['a named pipe', (repo) => d.fifo(path.join(path.dirname(repo), 'pipe'))],
];

for (const [label, value] of BAD_VALUES) {
  test(`trusted SR-24a: CLAUDE_PROJECT_DIR ${label} blocks every hook with a message naming CLAUDE_PROJECT_DIR`, (t) => {
    const repo = d.shellRepo();
    t.after(() => d.killIn(path.dirname(repo)));
    const v = value(repo);
    assertAllBlock(everyHook(repo, d.sessionEnv({ CLAUDE_PROJECT_DIR: v })), /CLAUDE_PROJECT_DIR/, `with CLAUDE_PROJECT_DIR=${v}`);
  });
}

test('trusted SR-24a: CLAUDE_PROJECT_DIR a link to the project folder: the guard and the Stops pass, and the project is still checked', () => {
  const repo = d.shellRepo();
  const link = path.join(path.dirname(repo), 'link');
  fs.symlinkSync(repo, link);
  const env = d.sessionEnv({ CLAUDE_PROJECT_DIR: link });
  assertAllAllow(everyHook(repo, env), GUARD_AND_STOPS, 'with CLAUDE_PROJECT_DIR a link');
  fs.appendFileSync(path.join(repo, 'README.md'), d.SECRET_LINE);
  const r = d.hook('Stop', { cwd: repo, env });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /hygiene\/secret/);
});

test('trusted SR-24a: an empty CLAUDE_PROJECT_DIR counts as unset: in a clean opted-in project the guard and the Stops pass', () => {
  const repo = d.shellRepo();
  assertAllAllow(everyHook(repo, d.sessionEnv({ CLAUDE_PROJECT_DIR: '' })), GUARD_AND_STOPS, 'with an empty CLAUDE_PROJECT_DIR');
});

test('trusted SR-24a: an empty CLAUDE_PROJECT_DIR counts as unset: the working directory\'s failing change blocks the Stop with its finding, not with a word on the variable', () => {
  const repo = d.shellRepo();
  fs.appendFileSync(path.join(repo, 'README.md'), d.SECRET_LINE);
  const r = d.hook('Stop', { cwd: repo, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: '' }) });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /hygiene\/secret/);
  assert.doesNotMatch(r.reason, /CLAUDE_PROJECT_DIR/);
});

test('trusted SR-24a: a Stop blocked by a relative CLAUDE_PROJECT_DIR counts as an attempt: three block, the fourth escalates', () => {
  const repo = d.shellRepo();
  const env = d.sessionEnv({ CLAUDE_PROJECT_DIR: '.' });
  for (let i = 0; i < 3; i++) {
    const r = d.hook('Stop', { cwd: repo, env, fields: { stop_hook_active: i > 0 } });
    assert.equal(r.decision, 'deny', `Stop ${i + 1}:\n${d.show(r)}`);
  }
  const r = d.hook('Stop', { cwd: repo, env, fields: { stop_hook_active: true } });
  assert.ok(d.escalated(r), `the fourth Stop did not escalate:\n${d.show(r)}`);
});

// --- SR-24b: the project around the session folder (T3, T4, U-34) ------------

// The two ways a session names its folder: Claude Code sets
// CLAUDE_PROJECT_DIR; pi sets none and runs every hook with the session
// folder as its cwd, which is then the project folder for SR-24b.
const SESSIONS = [
  ['CLAUDE_PROJECT_DIR the session folder', (dir) => d.sessionEnv({ CLAUDE_PROJECT_DIR: dir })],
  ['CLAUDE_PROJECT_DIR unset (pi)', () => d.sessionEnv()],
];

// T3: the session starts in P/sub and an agent runs `git init` there: the
// opted-in P around it is still the project. With sub inside a component of
// P (the spec's case), P's report is the nested repository in its component
// (eval-scoring-and-hardening.md AC-10), which stops P's other checks; with
// sub outside every component, P's report is its failing change.
const SCRIPTS_ONLY = { version: 1, components: [{ paths: ['scripts'], languages: ['shell'] }], shell: { lint: 'off' } };

function sessionInNewRepoUnderProject(envOf, config = c.SHELL_CONFIG) {
  const project = c.makeRepo(config, { 'README.md': 'fixture\n', 'scripts/x.sh': '#!/bin/bash\nset -euo pipefail\necho hi\n' });
  fs.appendFileSync(path.join(project, 'README.md'), d.SECRET_LINE);
  const sub = path.join(project, 'sub');
  fs.mkdirSync(sub);
  c.git(sub, ['init', '-q'], c.isolatedEnv());
  c.write(path.join(sub, 'work.txt'), 'the agent works here\n');
  return { project, sub, env: envOf(sub) };
}

for (const [session, envOf] of SESSIONS) {
  test(`trusted SR-24b: ${session}: session in P/sub, inside a component of P, with \`git init\` there: the Stop blocks with P's report`, () => {
    const { project, sub, env } = sessionInNewRepoUnderProject(envOf);
    const r = d.hook('Stop', { cwd: sub, env });
    assert.equal(r.decision, 'deny', `the Stop in the new repository did not block, so P went unchecked:\n${d.show(r)}`);
    assert.ok(r.reason.includes(project), `the block does not name P (${project})`);
    assert.match(r.reason, /hygiene\/secret|another repository where a component's files are/, 'the block does not give P\'s finding');
  });

  test(`trusted SR-24b: ${session}: session in P/sub, outside every component of P, with \`git init\` there: the Stop blocks with P's failing change`, () => {
    const { sub, env } = sessionInNewRepoUnderProject(envOf, SCRIPTS_ONLY);
    const r = d.hook('Stop', { cwd: sub, env });
    assert.equal(r.decision, 'deny', `the Stop in the new repository did not block, so P went unchecked:\n${d.show(r)}`);
    assert.match(r.reason, /hygiene\/secret/, 'the block does not give P\'s finding');
    assert.match(r.reason, /README\.md/, 'the block does not name P\'s failing file');
  });

  test(`trusted SR-24b: ${session}: session in P/sub with \`git init\` there: a Write of P's ${c.RULES_DIR}/config.json is denied`, () => {
    const { project, sub, env } = sessionInNewRepoUnderProject(envOf);
    const r = d.hook('PreToolUse', { cwd: sub, env, fields: { tool_name: 'Write', tool_input: { file_path: path.join(project, c.RULES_DIR, 'config.json'), content: '{}' } } });
    assert.equal(r.decision, 'deny', `the guard let a Write of P's rules through:\n${d.show(r)}`);
  });

  // T4: P holds the config file, and its .git has been renamed; in the last
  // case a repository made in the session folder below it is the first .git
  // a walk up meets (round 4's SEC-2).
  for (const [label, start] of [
    ['P', (p) => p],
    ['P/sub', (p) => path.join(p, 'sub')],
    ['P/sub after `git init` there', (p) => {
      c.git(path.join(p, 'sub'), ['init', '-q'], c.isolatedEnv());
      return path.join(p, 'sub');
    }],
  ]) {
    test(`trusted SR-24b: ${session}: P with its config and its .git renamed, session in ${label}: every hook blocks, saying the project's .git is missing or moved`, () => {
      const project = d.shellRepo();
      fs.mkdirSync(path.join(project, 'sub'));
      const cwd = start(project);
      fs.renameSync(path.join(project, '.git'), path.join(project, 'moved-git'));
      const runs = everyHook(cwd, envOf(cwd), path.join(project, 'notes.txt'));
      assertAllBlock(runs, /missing or moved/i, 'with P\'s .git renamed');
    });
  }
}

const EVERY_HOOK = ['SessionStart', 'SubagentStart', ...GUARD_AND_STOPS];

test('trusted SR-24b control: CLAUDE_PROJECT_DIR unset, cwd a folder outside every repository with no config file above it: every hook passes', () => {
  const dir = path.join(c.mkTemp('acc-outside-'), 'outside');
  fs.mkdirSync(dir);
  c.write(path.join(dir, 'work.txt'), 'the agent works here\n');
  const probe = c.run('git', ['rev-parse', '--git-dir'], { cwd: dir });
  assert.notEqual(probe.status, 0, `git takes ${dir} for a repository, so this test shows nothing:\n${probe.stdout}`);
  assertAllAllow(everyHook(dir, d.sessionEnv()), EVERY_HOOK, 'outside every repository with CLAUDE_PROJECT_DIR unset');
});

test('trusted SR-24b control: CLAUDE_PROJECT_DIR unset, cwd a clean opted-in project: the guard and the Stops pass', () => {
  const repo = d.shellRepo();
  assertAllAllow(everyHook(repo, d.sessionEnv()), GUARD_AND_STOPS, 'in a clean opted-in project with CLAUDE_PROJECT_DIR unset');
});

// --- SR-24e: the CLI acts on its own folder -------------------------------------

// P with a failing change in docs.md, a file Q does not have; Q a clean
// opted-in repository elsewhere.
function projectAndQ() {
  const project = c.makeRepo({ version: 1, languages: ['shell'], shell: { lint: 'off' } }, { 'README.md': 'p\n', 'docs.md': 'docs\n' });
  fs.appendFileSync(path.join(project, 'docs.md'), d.SECRET_LINE);
  return { project, q: d.shellRepo() };
}

test('trusted SR-24e: gate --tier fast in Q with CLAUDE_PROJECT_DIR=P checks Q only: Q clean passes, Q failing names only Q\'s file', () => {
  const { project, q } = projectAndQ();
  const env = c.isolatedEnv({ CLAUDE_PROJECT_DIR: project });
  const clean = c.gate(q, ['--tier', 'fast'], { env, timeout: 120_000 });
  assert.equal(clean.status, 0, `gate in a clean Q did not pass; P may have been checked:\n${clean.stderr}`);
  fs.appendFileSync(path.join(q, 'README.md'), d.SECRET_LINE);
  const failing = c.gate(q, ['--tier', 'fast'], { env, timeout: 120_000 });
  assert.equal(failing.status, 2, failing.stderr);
  assert.match(failing.stderr, /README\.md/);
  assert.doesNotMatch(failing.stderr, /docs\.md/, 'the report names P\'s failing file');
});

test(`trusted SR-24e: config apply in Q with CLAUDE_PROJECT_DIR=P changes Q's config and leaves P's ${c.RULES_DIR}/config.json byte for byte`, () => {
  const { project, q } = projectAndQ();
  const pConfig = path.join(project, c.RULES_DIR, 'config.json');
  const qConfig = path.join(q, c.RULES_DIR, 'config.json');
  const pBefore = fs.readFileSync(pConfig);
  const qBefore = fs.readFileSync(qConfig);
  fs.writeFileSync(path.join(q, 'millennium.proposal.json'), JSON.stringify({
    version: 1,
    config: { version: 1, languages: ['shell'], shell: { lint: 'off' }, paths: { acceptanceTests: 'tests/acceptance' } },
  }));
  const env = c.isolatedEnv({ CLAUDE_PROJECT_DIR: project });
  const first = c.run(c.engine(), ['config', 'apply'], { cwd: q, env, input: '' });
  const m = (first.stdout + first.stderr).match(/--confirm ([0-9a-f]+)/);
  assert.ok(m, `config apply printed no digest:\n${first.stdout}${first.stderr}`);
  const r = c.run(c.engine(), ['config', 'apply', '--confirm', m[1]], { cwd: q, env });
  assert.equal(r.status, 0, r.stdout + r.stderr);
  assert.notDeepEqual(fs.readFileSync(qConfig), qBefore, 'Q\'s config did not change, so this test shows nothing');
  assert.deepEqual(fs.readFileSync(pConfig), pBefore, 'P\'s config changed');
});

// --- SR-24f: a Stop blocked by the project from elsewhere ----------------------

test('trusted SR-24f: working directory in Q, not opted in, and P with a failing change: three Stops block naming P as the session\'s project, the fourth escalates', () => {
  const project = c.makeRepo({ version: 1, languages: ['shell'], shell: { lint: 'off' } }, { 'README.md': 'p\n' });
  fs.appendFileSync(path.join(project, 'README.md'), d.SECRET_LINE);
  const q = path.join(c.mkTemp('acc-q-'), 'q');
  fs.mkdirSync(q);
  const genv = c.isolatedEnv();
  c.git(q, ['init', '-q', '-b', 'main'], genv);
  c.write(path.join(q, 'q.txt'), 'q\n');
  c.git(q, ['add', 'q.txt'], genv);
  c.git(q, ['commit', '-q', '-m', 'base'], genv);
  const env = d.sessionEnv({ CLAUDE_PROJECT_DIR: project });
  for (let i = 0; i < 3; i++) {
    const r = d.hook('Stop', { cwd: q, env, fields: { stop_hook_active: i > 0 } });
    assert.equal(r.decision, 'deny', `Stop ${i + 1}:\n${d.show(r)}`);
    assert.match(r.reason, /hygiene\/secret/);
    assert.ok(r.reason.includes(project), `Stop ${i + 1} does not name the project ${project}:\n${r.reason}`);
    assert.match(r.reason, /session's project/, 'the reason does not say the finding is in the session\'s project');
    assert.match(r.reason, /CLAUDE_PROJECT_DIR/);
    assert.match(r.reason, /stash/i, 'the reason does not give the way out (commit or stash the project\'s changes)');
  }
  const r = d.hook('Stop', { cwd: q, env, fields: { stop_hook_active: true } });
  assert.ok(d.escalated(r), `the fourth Stop did not escalate:\n${d.show(r)}`);
});

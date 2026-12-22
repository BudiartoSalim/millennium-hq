// docs/specs/hook-runs-only-trusted-code.md, SR-23 to SR-23h: the repository
// root git reports is accepted only when it is the folder holding the .git
// the engine found itself. core.worktree, GIT_WORK_TREE and GIT_DIR cannot
// point the gates at another tree; submodules and linked worktrees still pass.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';
import * as d from './lib/deadlines.mjs';

// An opted-in repository with a failing change (a credential-shaped line,
// which the fast tier finds), and a clean copy of its committed files
// beside it, outside every repository.
function repoAndCleanCopy() {
  const repo = d.shellRepo();
  const copy = path.join(path.dirname(repo), 'clean-copy');
  fs.mkdirSync(copy);
  for (const rel of ['README.md', path.join(c.RULES_DIR, 'config.json')]) c.write(path.join(copy, rel), fs.readFileSync(path.join(repo, rel)));
  fs.appendFileSync(path.join(repo, 'README.md'), d.SECRET_LINE);
  return { repo, copy };
}

function setConfig(repo, key, value) {
  c.git(repo, ['config', key, value], c.isolatedEnv());
}

test('trusted SR-23 control: the failing change blocks the Stop while core.worktree is not set', () => {
  const { repo } = repoAndCleanCopy();
  const r = d.hook('Stop', { cwd: repo, env: d.sessionEnv() });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /hygiene\/secret/);
});

test('trusted SR-23 SR-23e: core.worktree naming a clean copy: the Stop blocks naming core.worktree and both folders, and does not pass the copy', () => {
  const { repo, copy } = repoAndCleanCopy();
  setConfig(repo, 'core.worktree', copy);
  // The proof that the setup moves git: it reports the copy as the top level.
  assert.equal(c.git(repo, ['rev-parse', '--show-toplevel']).trim(), copy);
  const r = d.hook('Stop', { cwd: repo, env: d.sessionEnv() });
  assert.equal(r.decision, 'deny', `the Stop did not block; the copy may have been checked in place of the repository:\n${d.show(r)}`);
  assert.match(r.reason, /core\.worktree/, 'the block does not name core.worktree');
  assert.ok(r.reason.includes(copy), `the block does not name the folder core.worktree names (${copy})`);
  assert.ok(r.reason.includes(repo), `the block does not name the repository's own folder (${repo})`);
});

test('trusted SR-23 SR-23e: core.worktree naming a clean copy: gate --tier full exits 2 naming core.worktree', () => {
  const { repo, copy } = repoAndCleanCopy();
  setConfig(repo, 'core.worktree', copy);
  const r = c.gate(repo, ['--tier', 'full'], { env: tr.env(), timeout: 300_000 });
  assert.equal(r.status, 2, `gate --tier full did not block:\n${r.stderr}`);
  assert.match(r.stderr + r.stdout, /core\.worktree/, 'the report does not name core.worktree');
});

test('trusted SR-23 SR-23e: core.worktree naming a clean copy: the guard denies a write, naming core.worktree', () => {
  const { repo, copy } = repoAndCleanCopy();
  setConfig(repo, 'core.worktree', copy);
  const r = d.hook('PreToolUse', { cwd: repo, file: path.join(repo, 'notes.txt') });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /core\.worktree/);
});

test('trusted SR-23 SR-23e: GIT_WORK_TREE naming a clean copy: the Stop blocks naming GIT_WORK_TREE', () => {
  const { repo, copy } = repoAndCleanCopy();
  const r = d.hook('Stop', { cwd: repo, env: d.sessionEnv({ GIT_WORK_TREE: copy }) });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /GIT_WORK_TREE/);
});

// --- the other ways to set core.worktree (SR-23e) ------------------------------

// core.worktree in the worktree's own config file, which git reads only with
// extensions.worktreeConfig: the message names that file.
function worktreeConfigToCopy() {
  const { repo, copy } = repoAndCleanCopy();
  setConfig(repo, 'extensions.worktreeConfig', 'true');
  c.git(repo, ['config', '--worktree', 'core.worktree', copy], c.isolatedEnv());
  // The proof that the setup moves git, and only through config.worktree.
  assert.equal(c.git(repo, ['rev-parse', '--show-toplevel']).trim(), copy);
  assert.notEqual(c.run('git', ['config', '--local', '--get', 'core.worktree'], { cwd: repo }).status, 0, 'core.worktree is in the repository\'s config file too, so this test would not show config.worktree');
  return { repo, copy };
}

test('trusted SR-23 SR-23e: core.worktree in config.worktree (extensions.worktreeConfig) naming a clean copy: the Stop blocks naming core.worktree and config.worktree', () => {
  const { repo, copy } = worktreeConfigToCopy();
  const r = d.hook('Stop', { cwd: repo, env: d.sessionEnv() });
  assert.equal(r.decision, 'deny', `the Stop did not block; the copy may have been checked in place of the repository:\n${d.show(r)}`);
  assert.match(r.reason, /core\.worktree/, 'the block does not name core.worktree');
  assert.match(r.reason, /config\.worktree/, 'the block does not name the file that sets it, config.worktree');
  assert.ok(r.reason.includes(copy), `the block does not name the folder core.worktree names (${copy})`);
});

test('trusted SR-23 SR-23e: core.worktree in config.worktree (extensions.worktreeConfig) naming a clean copy: gate --tier full exits 2 naming core.worktree and config.worktree', () => {
  const { repo } = worktreeConfigToCopy();
  const r = c.gate(repo, ['--tier', 'full'], { env: tr.env(), timeout: 300_000 });
  assert.equal(r.status, 2, `gate --tier full did not block:\n${r.stderr}`);
  assert.match(r.stderr + r.stdout, /core\.worktree/, 'the report does not name core.worktree');
  assert.match(r.stderr + r.stdout, /config\.worktree/, 'the report does not name config.worktree');
});

// A relative core.worktree is relative to the git directory, repo/.git.
const RELATIVE_COPY = '../../clean-copy';

function relativeWorktreeToCopy() {
  const { repo, copy } = repoAndCleanCopy();
  setConfig(repo, 'core.worktree', RELATIVE_COPY);
  assert.equal(c.git(repo, ['rev-parse', '--show-toplevel']).trim(), copy);
  return { repo, copy };
}

test('trusted SR-23 SR-23e: a relative core.worktree naming a clean copy: the Stop blocks naming core.worktree and the folder', () => {
  const { repo, copy } = relativeWorktreeToCopy();
  const r = d.hook('Stop', { cwd: repo, env: d.sessionEnv() });
  assert.equal(r.decision, 'deny', `the Stop did not block; the copy may have been checked in place of the repository:\n${d.show(r)}`);
  assert.match(r.reason, /core\.worktree/, 'the block does not name core.worktree');
  assert.ok(r.reason.includes(copy) || r.reason.includes(RELATIVE_COPY), `the block does not name the folder core.worktree names (${copy})`);
});

test('trusted SR-23 SR-23e: a relative core.worktree naming a clean copy: gate --tier full exits 2 naming core.worktree', () => {
  const { repo } = relativeWorktreeToCopy();
  const r = c.gate(repo, ['--tier', 'full'], { env: tr.env(), timeout: 300_000 });
  assert.equal(r.status, 2, `gate --tier full did not block:\n${r.stderr}`);
  assert.match(r.stderr + r.stdout, /core\.worktree/, 'the report does not name core.worktree');
});

// SR-23 with SR-24: a repository N nested in the project P, whose
// core.worktree names P, so that git in N reports P as its top level. P's one
// component is scripts/, so that N lies outside every component and is not a
// finding of its own (eval-scoring-and-hardening.md AC-10).
const SCRIPTS_ONLY = { version: 1, components: [{ paths: ['scripts'], languages: ['shell'] }], shell: { lint: 'off' } };

for (const [label, optedIn] of [['not opted in', false], ['opted in', true]]) {
  test(`trusted SR-23 SR-24: a nested repository ${label} with core.worktree naming the project, working directory the nested one: the Stop blocks with the project's finding${optedIn ? ' and refuses the nested one as moved' : ''}`, () => {
    const project = c.makeRepo(SCRIPTS_ONLY, { 'README.md': 'fixture\n', 'scripts/x.sh': '#!/bin/bash\nset -euo pipefail\necho hi\n' });
    fs.appendFileSync(path.join(project, 'README.md'), d.SECRET_LINE);
    const nested = path.join(project, 'nested');
    if (optedIn) c.makeRepo(c.SHELL_CONFIG, { 'notes.md': 'notes\n' }, { dir: nested });
    else {
      fs.mkdirSync(nested);
      c.git(nested, ['init', '-q'], c.isolatedEnv());
    }
    setConfig(nested, 'core.worktree', project);
    assert.equal(c.git(nested, ['rev-parse', '--show-toplevel']).trim(), project);
    const r = d.hook('Stop', { cwd: nested, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }) });
    assert.equal(r.decision, 'deny', d.show(r));
    assert.match(r.reason, /hygiene\/secret/, 'the block does not give the project\'s finding');
    assert.match(r.reason, /README\.md/);
    if (optedIn) assert.match(r.reason, /core\.worktree/, 'the opted-in nested repository was not refused as moved');
  });
}

// A repository that is not opted in: no committed config at HEAD and no local
// config. The folder core.worktree names holds a config and a failing file,
// which must not opt the repository in (SR-23c: judged without its working
// tree), and an empty folder, the plain case.
for (const [label, elsewhere] of [
  ['an empty folder', () => {}],
  ['a folder holding a config and a failing file', (dir) => {
    c.write(path.join(dir, c.RULES_DIR, 'config.json'), JSON.stringify(c.SHELL_CONFIG));
    c.write(path.join(dir, 'README.md'), d.SECRET_LINE);
  }],
]) {
  test(`trusted SR-23c: a repository not opted in, with core.worktree naming ${label}, passes every hook`, () => {
    const base = c.mkTemp('acc-notopted-');
    const repo = path.join(base, 'repo');
    fs.mkdirSync(repo);
    const env = c.isolatedEnv();
    c.git(repo, ['init', '-q', '-b', 'main'], env);
    c.write(path.join(repo, 'README.md'), 'plain\n');
    c.git(repo, ['add', 'README.md'], env);
    c.git(repo, ['commit', '-q', '-m', 'base'], env);
    const other = path.join(base, 'elsewhere');
    fs.mkdirSync(other);
    elsewhere(other);
    setConfig(repo, 'core.worktree', other);
    const session = d.sessionEnv({ CLAUDE_PROJECT_DIR: repo });
    const runs = {
      SessionStart: d.hook('SessionStart', { cwd: repo, env: session, fields: { source: 'startup' } }),
      SubagentStart: d.hook('SubagentStart', { cwd: repo, env: session, fields: { agent_id: 'a1', agent_type: 'software-engineer' } }),
      'PreToolUse Write': d.hook('PreToolUse', { cwd: repo, env: session, file: path.join(repo, 'notes.txt') }),
      'PreToolUse Bash': d.hook('PreToolUse', { cwd: repo, env: session, fields: { tool_name: 'Bash', tool_input: { command: 'ls' } } }),
      Stop: d.hook('Stop', { cwd: repo, env: session }),
      SubagentStop: d.hook('SubagentStop', { cwd: repo, env: session, fields: { agent_id: 'a1', agent_type: 'software-engineer' } }),
    };
    for (const [name, r] of Object.entries(runs)) {
      assert.equal(r.raw.status, 0, `${name} did not exit 0:\n${d.show(r)}`);
      assert.equal(r.decision, 'allow', `${name}:\n${d.show(r)}`);
    }
  });
}

// --- what passes (SR-23f) ---------------------------------------------------

test('trusted SR-23f: a submodule (core.worktree=../../../sub in its git directory) passes the Stop, the guard and the gate', () => {
  const env = c.isolatedEnv();
  const source = d.shellRepo({ 'lib.txt': 'library\n' });
  const project = d.shellRepo();
  c.git(project, ['-c', 'protocol.file.allow=always', 'submodule', 'add', '-q', source, 'sub'], env);
  c.git(project, ['commit', '-q', '-m', 'add sub'], env);
  const sub = path.join(project, 'sub');
  assert.match(c.git(sub, ['config', 'core.worktree']).trim(), /\.\.\/sub$/, 'the submodule\'s git directory holds no core.worktree, so this test shows nothing');
  const session = d.sessionEnv({ CLAUDE_PROJECT_DIR: project });
  const stop = d.hook('Stop', { cwd: sub, env: session });
  assert.equal(stop.decision, 'allow', `the Stop in the submodule:\n${d.show(stop)}`);
  const write = d.hook('PreToolUse', { cwd: sub, env: session, file: path.join(sub, 'notes.txt') });
  assert.equal(write.decision, 'allow', `a write in the submodule:\n${d.show(write)}`);
  // The gate still checks the submodule's own tree: a failing change there
  // is found, and nothing is said of the work tree.
  fs.appendFileSync(path.join(sub, 'lib.txt'), d.SECRET_LINE);
  const g = c.gate(sub, ['--tier', 'fast'], { env: tr.env(), timeout: 120_000 });
  assert.equal(g.status, 2, g.stderr);
  assert.match(g.stderr, /hygiene\/secret/);
  assert.match(g.stderr, /lib\.txt/);
  assert.doesNotMatch(g.stderr, /core\.worktree|GIT_WORK_TREE|GIT_DIR/);
});

for (const [label, place] of [
  ['outside the main checkout', (repo) => path.join(path.dirname(repo), 'wt')],
  ['under .claude/worktrees in the main checkout', (repo) => path.join(repo, '.claude', 'worktrees', 'x')],
]) {
  test(`trusted SR-23f: a linked worktree ${label} passes the Stop, the guard and the gate`, () => {
    const env = c.isolatedEnv();
    const repo = d.shellRepo({ '.gitignore': '/.claude/worktrees/\n' });
    const wt = place(repo);
    c.git(repo, ['worktree', 'add', '-q', '-b', 'work', wt], env);
    const session = d.sessionEnv({ CLAUDE_PROJECT_DIR: repo });
    const stop = d.hook('Stop', { cwd: wt, env: session });
    assert.equal(stop.decision, 'allow', `the Stop in the worktree:\n${d.show(stop)}`);
    const write = d.hook('PreToolUse', { cwd: wt, env: session, file: path.join(wt, 'notes.txt') });
    assert.equal(write.decision, 'allow', `a write in the worktree:\n${d.show(write)}`);
    fs.appendFileSync(path.join(wt, 'README.md'), d.SECRET_LINE);
    const g = c.gate(wt, ['--tier', 'fast'], { env: tr.env(), timeout: 120_000 });
    assert.equal(g.status, 2, g.stderr);
    assert.match(g.stderr, /hygiene\/secret/);
    assert.doesNotMatch(g.stderr, /core\.worktree|GIT_WORK_TREE|GIT_DIR/);
  });
}

// Links (SR-23f): each sets up an opted-in repository and returns the working
// directory a session would be in and the CLAUDE_PROJECT_DIR it would have.
const LINKS = [
  ['.git a link to a directory', (repo) => {
    const real = path.join(path.dirname(repo), 'gitdir');
    fs.renameSync(path.join(repo, '.git'), real);
    fs.symlinkSync(real, path.join(repo, '.git'));
    return { cwd: repo, project: repo };
  }],
  ['the working directory reached through a link to the checkout', (repo) => {
    const link = path.join(path.dirname(repo), 'link');
    fs.symlinkSync(repo, link);
    return { cwd: link, project: repo };
  }],
  ['the working directory and CLAUDE_PROJECT_DIR both through a link to the checkout', (repo) => {
    const link = path.join(path.dirname(repo), 'link');
    fs.symlinkSync(repo, link);
    return { cwd: link, project: link };
  }],
  ['core.worktree naming the same folder through a link', (repo) => {
    const alias = path.join(path.dirname(repo), 'alias');
    fs.symlinkSync(repo, alias);
    setConfig(repo, 'core.worktree', alias);
    return { cwd: repo, project: repo };
  }],
];

for (const [label, setup] of LINKS) {
  test(`trusted SR-23f: ${label} passes: a passing change passes the Stop and the guard, and a failing one blocks with its finding alone`, () => {
    const repo = d.shellRepo();
    const { cwd, project } = setup(repo);
    // A shell starts the hook with PWD as the session sees it.
    const session = d.sessionEnv({ CLAUDE_PROJECT_DIR: project, PWD: cwd });
    fs.appendFileSync(path.join(repo, 'README.md'), 'a passing change\n');
    const stop = d.hook('Stop', { cwd, env: session });
    assert.equal(stop.decision, 'allow', `the Stop:\n${d.show(stop)}`);
    const write = d.hook('PreToolUse', { cwd, env: session, file: path.join(cwd, 'notes.txt') });
    assert.equal(write.decision, 'allow', `a write:\n${d.show(write)}`);
    // The repository is checked, not passed as not opted in.
    fs.appendFileSync(path.join(repo, 'README.md'), d.SECRET_LINE);
    const failing = d.hook('Stop', { cwd, env: session });
    assert.equal(failing.decision, 'deny', `the failing change went unchecked:\n${d.show(failing)}`);
    assert.match(failing.reason, /hygiene\/secret/);
    assert.doesNotMatch(failing.reason, /core\.worktree|GIT_WORK_TREE|GIT_DIR/);
    const g = c.gate(cwd, ['--tier', 'fast'], { env: tr.env({ PWD: cwd }), timeout: 120_000 });
    assert.equal(g.status, 2, g.stderr);
    assert.match(g.stderr, /hygiene\/secret/);
    assert.doesNotMatch(g.stderr, /core\.worktree|GIT_WORK_TREE|GIT_DIR/);
  });
}

// --- GIT_DIR and GIT_WORK_TREE set by the user (U-26, SR-23b, SR-23e, SR-23h)

function cleanRepo() {
  return d.shellRepo();
}

const USER_VARIABLES = [
  ['GIT_DIR naming the repository\'s own git directory', 'GIT_DIR', (repo) => path.join(repo, '.git')],
  ['GIT_WORK_TREE naming the repository itself', 'GIT_WORK_TREE', (repo) => repo],
  ['GIT_DIR naming another repository\'s git directory', 'GIT_DIR', () => path.join(d.shellRepo(), '.git')],
  ['GIT_DIR naming no repository (git says: not a git repository)', 'GIT_DIR', () => 'nope'],
];

for (const [label, name, value] of USER_VARIABLES) {
  test(`trusted SR-23e SR-23b SR-23h: ${label}, in an opted-in repository: the Stop blocks, naming ${name}`, () => {
    const repo = cleanRepo();
    const r = d.hook('Stop', { cwd: repo, env: d.sessionEnv({ [name]: value(repo) }) });
    assert.equal(r.decision, 'deny', d.show(r));
    assert.ok(r.reason.includes(name), `the block does not name ${name}:\n${r.reason}`);
  });
}

for (const [label, name, value] of USER_VARIABLES.slice(0, 2)) {
  test(`trusted SR-23e: ${label}, in an opted-in repository: the guard denies a write, naming ${name} and how to start without it`, () => {
    const repo = cleanRepo();
    const r = d.hook('PreToolUse', { cwd: repo, env: d.sessionEnv({ [name]: value(repo) }), file: path.join(repo, 'notes.txt') });
    assert.equal(r.decision, 'deny', d.show(r));
    assert.ok(r.reason.includes(name), `the denial does not name ${name}:\n${r.reason}`);
    assert.match(r.reason, /unset|without|session/i, `the denial does not say how to start the session without ${name}:\n${r.reason}`);
  });
}

test('trusted SR-23h: GIT_DIR naming no repository, in a repository not opted in: the Stop and the guard pass', () => {
  const base = c.mkTemp('acc-notopted-');
  const repo = path.join(base, 'repo');
  fs.mkdirSync(repo);
  const env = c.isolatedEnv();
  c.git(repo, ['init', '-q', '-b', 'main'], env);
  c.write(path.join(repo, 'README.md'), 'plain\n');
  c.git(repo, ['add', 'README.md'], env);
  c.git(repo, ['commit', '-q', '-m', 'base'], env);
  const session = d.sessionEnv({ GIT_DIR: 'nope' });
  const stop = d.hook('Stop', { cwd: repo, env: session });
  assert.equal(stop.decision, 'allow', d.show(stop));
  const write = d.hook('PreToolUse', { cwd: repo, env: session, file: path.join(repo, 'notes.txt') });
  assert.equal(write.decision, 'allow', d.show(write));
});

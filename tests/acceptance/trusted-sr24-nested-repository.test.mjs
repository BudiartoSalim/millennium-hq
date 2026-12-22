// docs/specs/hook-runs-only-trusted-code.md, SR-24 (T17, U-25, U-28): when
// CLAUDE_PROJECT_DIR names a repository, Stop and SubagentStop always run that
// repository's gates and the guard always applies its guard, wherever the
// event's working directory is: inside the project, in a repository nested in
// it, in a submodule, under the project's .git/modules, or outside it. The
// working directory's repository is checked as well when it is another
// repository and opted in. A linked worktree of the project is the project:
// it is checked in its place. A relative CLAUDE_PROJECT_DIR blocks every hook.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as d from './lib/deadlines.mjs';

// One component, scripts/, so that nested/ lies outside every component: an
// untracked nested repository there is left out and named, not a finding of
// its own (eval-scoring-and-hardening.md AC-10), and the project's finding is
// the failing change alone.
const CONFIG = { version: 1, components: [{ paths: ['scripts'], languages: ['shell'] }], shell: { lint: 'off' } };
const PROJECT_FILES = { 'README.md': 'fixture\n', 'docs.md': 'docs\n', 'scripts/x.sh': '#!/bin/bash\nset -euo pipefail\necho hi\n' };

// An opted-in project with a failing change in README.md.
function failingProject(files = {}) {
  const project = c.makeRepo(CONFIG, { ...PROJECT_FILES, ...files });
  fs.appendFileSync(path.join(project, 'README.md'), d.SECRET_LINE);
  return project;
}

// A plain repository with one commit and no config: not opted in.
function plainRepo(dir) {
  fs.mkdirSync(dir, { recursive: true });
  const env = c.isolatedEnv();
  c.git(dir, ['init', '-q', '-b', 'main'], env);
  c.write(path.join(dir, 'plain.txt'), 'plain\n');
  c.git(dir, ['add', 'plain.txt'], env);
  c.git(dir, ['commit', '-q', '-m', 'base'], env);
  return dir;
}

// An opted-in project with a failing change, and `git init nested` inside it.
function projectWithNested() {
  const project = failingProject();
  const nested = path.join(project, 'nested');
  fs.mkdirSync(nested);
  c.git(nested, ['init', '-q'], c.isolatedEnv());
  c.write(path.join(nested, 'work.txt'), 'the agent works here\n');
  return { project, nested, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }) };
}

function assertProjectFinding(r, where) {
  assert.equal(r.decision, 'deny', `the Stop from ${where} did not block, so the project's failing change went unchecked:\n${d.show(r)}`);
  assert.match(r.reason, /hygiene\/secret/, 'the block does not give the project\'s finding');
  assert.match(r.reason, /README\.md/, 'the block does not name the project\'s failing file');
}

test('trusted SR-24 control: from the project itself, the Stop blocks on the failing change', () => {
  const { project, env } = projectWithNested();
  const r = d.hook('Stop', { cwd: project, env });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /hygiene\/secret/);
});

test('trusted SR-24: working directory nested, a repository made inside the project: the Stop blocks with the project\'s finding', () => {
  const { nested, env } = projectWithNested();
  assertProjectFinding(d.hook('Stop', { cwd: nested, env }), 'nested/');
});

test('trusted SR-24: working directory nested, a SubagentStop blocks with the project\'s finding too', () => {
  const { nested, env } = projectWithNested();
  const r = d.hook('SubagentStop', { cwd: nested, env, fields: { agent_id: 'a1', agent_type: 'software-engineer' } });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /hygiene\/secret/);
});

for (const [label, fields] of [
  ['a Write', (file) => ({ tool_name: 'Write', tool_input: { file_path: file, content: '{}' } })],
  ['an Edit', (file) => ({ tool_name: 'Edit', tool_input: { file_path: file, old_string: '"version"', new_string: '"version"' } })],
]) {
  test(`trusted SR-24: working directory nested: ${label} of the project's ${c.RULES_DIR}/config.json is denied`, () => {
    const { project, nested, env } = projectWithNested();
    const file = path.join(project, c.RULES_DIR, 'config.json');
    const r = d.hook('PreToolUse', { cwd: nested, env, fields: fields(file) });
    assert.equal(r.decision, 'deny', `the guard let ${label} of the project's rules through from nested/:\n${d.show(r)}`);
  });
}

test('trusted SR-24 control: from the project itself, a Write of its rules is denied', () => {
  const { project, env } = projectWithNested();
  const r = d.hook('PreToolUse', { cwd: project, env, file: path.join(project, c.RULES_DIR, 'config.json') });
  assert.equal(r.decision, 'deny', d.show(r));
});

test('trusted SR-24: working directory nested: a write to an ordinary file of the nested repository is still allowed', () => {
  const { nested, env } = projectWithNested();
  const r = d.hook('PreToolUse', { cwd: nested, env, file: path.join(nested, 'work.txt') });
  assert.equal(r.decision, 'allow', d.show(r));
});

// --- every other working directory (U-28: project always) --------------------

// Each makes, for an opted-in project with a failing change, the working
// directory an agent might be in, and returns it.
const ELSEWHERE = [
  ['a folder outside the project that is no repository', (project) => {
    const dir = path.join(path.dirname(project), 'outside');
    fs.mkdirSync(dir);
    c.write(path.join(dir, 'work.txt'), 'the agent works here\n');
    return dir;
  }],
  ['another repository outside the project, not opted in', () => plainRepo(path.join(c.mkTemp('acc-other-'), 'other'))],
  ['another repository outside the project, opted in and clean', () => d.shellRepo()],
  ['a repository whose git directory is under the project\'s .git/modules (git init --separate-git-dir)', (project) => {
    // git makes only the last folder; an agent can make the rest.
    fs.mkdirSync(path.join(project, '.git', 'modules'), { recursive: true });
    c.git(project, ['init', '-q', '--separate-git-dir', path.join(project, '.git', 'modules', 'n'), 'n'], c.isolatedEnv());
    const dir = path.join(project, 'n');
    // The proof that the setup is the one of the finding: n's .git is a
    // gitfile into the project's .git/modules.
    assert.match(fs.readFileSync(path.join(dir, '.git'), 'utf8'), /^gitdir: .*\/\.git\/modules\/n\s*$/);
    c.write(path.join(dir, 'work.txt'), 'the agent works here\n');
    return dir;
  }],
  ['a real submodule of the project', (project) => {
    const env = c.isolatedEnv();
    const source = d.shellRepo({ 'lib.txt': 'library\n' });
    c.git(project, ['-c', 'protocol.file.allow=always', 'submodule', 'add', '-q', source, 'sub'], env);
    // Commits what submodule add staged: .gitmodules and sub, not the
    // project's failing change, which is not staged.
    c.git(project, ['commit', '-q', '-m', 'add sub'], env);
    return path.join(project, 'sub');
  }],
];

for (const [label, make] of ELSEWHERE) {
  test(`trusted SR-24: working directory ${label}: the Stop blocks with the project's finding`, () => {
    const project = failingProject();
    const cwd = make(project);
    assertProjectFinding(d.hook('Stop', { cwd, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }) }), label);
  });

  test(`trusted SR-24: working directory ${label}: a Write of the project's ${c.RULES_DIR}/config.json is denied`, () => {
    const project = failingProject();
    const cwd = make(project);
    const file = path.join(project, c.RULES_DIR, 'config.json');
    const r = d.hook('PreToolUse', { cwd, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }), fields: { tool_name: 'Write', tool_input: { file_path: file, content: '{}' } } });
    assert.equal(r.decision, 'deny', `the guard let a Write of the project's rules through from ${label}:\n${d.show(r)}`);
  });
}

test('trusted SR-24: working directory a folder outside the project: a SubagentStop blocks with the project\'s finding', () => {
  const project = failingProject();
  const cwd = ELSEWHERE[0][1](project);
  const r = d.hook('SubagentStop', { cwd, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }), fields: { agent_id: 'a1', agent_type: 'software-engineer' } });
  assertProjectFinding(r, 'outside the project');
});

// --- a linked worktree of the project is the project --------------------------

const WORKTREES = [
  ['outside the main checkout', (repo) => path.join(path.dirname(repo), 'wt')],
  ['under .claude/worktrees in the main checkout', (repo) => path.join(repo, '.claude', 'worktrees', 'x')],
];

// A project whose main checkout has a failing change in README.md, and a
// linked worktree of it.
function projectWithWorktree(place) {
  const project = failingProject({ '.gitignore': '/.claude/worktrees/\n' });
  const wt = place(project);
  c.git(project, ['worktree', 'add', '-q', '-b', 'work', wt], c.isolatedEnv());
  return { project, wt, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }) };
}

for (const [label, place] of WORKTREES) {
  test(`trusted SR-24: from a linked worktree ${label}, only the worktree is checked: its passing change passes the Stop though the main checkout has a failing change`, () => {
    const { wt, env } = projectWithWorktree(place);
    fs.appendFileSync(path.join(wt, 'docs.md'), 'more docs\n');
    const r = d.hook('Stop', { cwd: wt, env });
    assert.equal(r.decision, 'allow', `the Stop in the worktree did not pass; the main checkout may have been checked as well:\n${d.show(r)}`);
  });

  test(`trusted SR-24: from a linked worktree ${label}, the worktree's own failing change blocks, naming its file and not the main checkout's`, () => {
    const { wt, env } = projectWithWorktree(place);
    fs.appendFileSync(path.join(wt, 'docs.md'), d.SECRET_LINE);
    const r = d.hook('Stop', { cwd: wt, env });
    assert.equal(r.decision, 'deny', `the worktree's failing change went unchecked:\n${d.show(r)}`);
    assert.match(r.reason, /hygiene\/secret/);
    assert.match(r.reason, /docs\.md/, 'the block does not name the worktree\'s failing file');
    assert.doesNotMatch(r.reason, /README\.md/, 'the block names the main checkout\'s failing file: the main checkout was checked as well');
  });
}

// --- a relative CLAUDE_PROJECT_DIR ---------------------------------------------

function everyHook(repo, env) {
  return {
    SessionStart: d.hook('SessionStart', { cwd: repo, env, fields: { source: 'startup' } }),
    SubagentStart: d.hook('SubagentStart', { cwd: repo, env, fields: { agent_id: 'a1', agent_type: 'software-engineer' } }),
    'PreToolUse Write': d.hook('PreToolUse', { cwd: repo, env, file: path.join(repo, 'notes.txt') }),
    'PreToolUse Bash': d.hook('PreToolUse', { cwd: repo, env, fields: { tool_name: 'Bash', tool_input: { command: 'ls' } } }),
    Stop: d.hook('Stop', { cwd: repo, env }),
    SubagentStop: d.hook('SubagentStop', { cwd: repo, env, fields: { agent_id: 'a1', agent_type: 'software-engineer' } }),
  };
}

test('trusted SR-24 control: an absolute CLAUDE_PROJECT_DIR naming a clean opted-in project: the guard and the Stop pass', () => {
  const repo = d.shellRepo();
  const runs = everyHook(repo, d.sessionEnv({ CLAUDE_PROJECT_DIR: repo }));
  for (const name of ['PreToolUse Write', 'PreToolUse Bash', 'Stop', 'SubagentStop']) {
    assert.equal(runs[name].decision, 'allow', `${name}:\n${d.show(runs[name])}`);
  }
});

// Each relative value names the project from the working directory the
// hooks run in, so a hook that resolved it there would pass.
for (const value of ['.', '../repo']) {
  test(`trusted SR-24: a relative CLAUDE_PROJECT_DIR (${value}) blocks every hook with a message naming CLAUDE_PROJECT_DIR`, () => {
    const repo = d.shellRepo();
    assert.equal(path.basename(repo), 'repo');
    const runs = everyHook(repo, d.sessionEnv({ CLAUDE_PROJECT_DIR: value }));
    // Every hook that fails, not only the first.
    const wrong = [];
    for (const [name, r] of Object.entries(runs)) {
      if (r.decision !== 'deny' && r.decision !== 'block') wrong.push(`${name} did not block:\n${d.show(r)}`);
      else if (!/CLAUDE_PROJECT_DIR/.test(r.reason)) wrong.push(`${name}'s message does not name CLAUDE_PROJECT_DIR:\n${r.reason}`);
    }
    assert.deepEqual(wrong, [], `with a relative CLAUDE_PROJECT_DIR:\n${wrong.join('\n')}`);
  });
}

// --- an opted-in nested repository is checked as well ------------------------

// A clean opted-in project with an opted-in repository nested in it, whose own
// change fails.
function projectWithOptedInNested() {
  const project = c.makeRepo(CONFIG, PROJECT_FILES);
  const nested = c.makeRepo(c.SHELL_CONFIG, { 'nested-notes.md': 'notes\n' }, { dir: path.join(project, 'nested') });
  fs.appendFileSync(path.join(nested, 'nested-notes.md'), d.SECRET_LINE);
  return { project, nested, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }) };
}

test('trusted SR-24 control: the project with an opted-in nested repository passes the Stop from its own folder', () => {
  const { project, env } = projectWithOptedInNested();
  const r = d.hook('Stop', { cwd: project, env });
  assert.equal(r.decision, 'allow', `the project alone does not pass, so the next test cannot tell whose finding blocks:\n${d.show(r)}`);
});

test('trusted SR-24: working directory an opted-in nested repository with a failing change, in a passing project: the Stop blocks with the nested finding', () => {
  const { nested, env } = projectWithOptedInNested();
  const r = d.hook('Stop', { cwd: nested, env });
  assert.equal(r.decision, 'deny', `the nested repository's failing change went unchecked:\n${d.show(r)}`);
  assert.match(r.reason, /hygiene\/secret/);
  assert.match(r.reason, /nested-notes\.md/, 'the block does not name the nested repository\'s failing file');
});

test(`trusted SR-24: working directory an opted-in nested repository: a Write of its own ${c.RULES_DIR}/config.json is denied`, () => {
  const { nested, env } = projectWithOptedInNested();
  const r = d.hook('PreToolUse', { cwd: nested, env, file: path.join(nested, c.RULES_DIR, 'config.json') });
  assert.equal(r.decision, 'deny', d.show(r));
});

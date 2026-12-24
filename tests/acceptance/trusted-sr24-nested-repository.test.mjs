// docs/specs/hook-runs-only-trusted-code.md, SR-24, SR-24c, SR-24d (T1, T17,
// U-25, U-28, U-30): when CLAUDE_PROJECT_DIR names a repository, Stop and
// SubagentStop always run that repository's gates and the guard always
// applies its guard, wherever the event's working directory is: inside the
// project, in a repository nested in it, in a submodule, under the project's
// .git/modules, or outside it. The working directory's repository is checked
// as well when it is another repository and opted in. No repository ever
// takes the project's place (U-33): not a genuine opted-in linked worktree of
// the project, not a forged one, not a folder whose .git is a link to a real
// worktree's; and the guard is never substituted. The other parts of SR-24
// (SR-24a, SR-24b, SR-24e, SR-24f) are in trusted-sr24-project.test.mjs.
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

// --- linked worktrees of the project (SR-24c, SR-24d) -------------------------

const SUBAGENT = { agent_id: 'a1', agent_type: 'software-engineer' };

const WORKTREES = [
  ['outside the main checkout', (repo) => path.join(path.dirname(repo), 'wt')],
  ['under .claude/worktrees in the main checkout', (repo) => path.join(repo, '.claude', 'worktrees', 'x')],
];

// An opted-in project, with a failing change in README.md when fails is
// set, and a genuine linked worktree of it (git worktree add), opted in at
// its HEAD with the config file in its working tree.
function projectWithWorktree(place, { fails = true } = {}) {
  const project = c.makeRepo(CONFIG, { ...PROJECT_FILES, '.gitignore': '/.claude/worktrees/\n' });
  if (fails) fs.appendFileSync(path.join(project, 'README.md'), d.SECRET_LINE);
  const wt = place(project);
  c.git(project, ['worktree', 'add', '-q', '-b', 'work', wt], c.isolatedEnv());
  return { project, wt, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }) };
}

for (const [label, place] of WORKTREES) {
  for (const event of ['Stop', 'SubagentStop']) {
    test(`trusted SR-24c: a ${event} in a genuine opted-in linked worktree ${label} never substitutes: its clean change does not hide the project's failing one`, () => {
      const { wt, env } = projectWithWorktree(place);
      fs.appendFileSync(path.join(wt, 'docs.md'), 'more docs\n');
      const r = d.hook(event, { cwd: wt, env, fields: event === 'SubagentStop' ? SUBAGENT : {} });
      assertProjectFinding(r, `the worktree ${label}`);
    });

    test(`trusted SR-24c: a ${event} in a genuine opted-in linked worktree ${label} checks the worktree as well: its own failing change blocks, naming its file, the project being clean`, () => {
      const { wt, env } = projectWithWorktree(place, { fails: false });
      fs.appendFileSync(path.join(wt, 'docs.md'), d.SECRET_LINE);
      const r = d.hook(event, { cwd: wt, env, fields: event === 'SubagentStop' ? SUBAGENT : {} });
      assert.equal(r.decision, 'deny', `the worktree's failing change went unchecked:\n${d.show(r)}`);
      assert.match(r.reason, /hygiene\/secret/);
      assert.match(r.reason, /docs\.md/, 'the block does not name the worktree\'s failing file');
    });
  }

  test(`trusted SR-24 control: in a genuine opted-in linked worktree ${label} with a clean change and a clean project, a SubagentStop passes`, () => {
    const { wt, env } = projectWithWorktree(place, { fails: false });
    fs.appendFileSync(path.join(wt, 'docs.md'), 'more docs\n');
    const r = d.hook('SubagentStop', { cwd: wt, env, fields: SUBAGENT });
    assert.equal(r.decision, 'allow', `the worktree with a clean change does not pass with the project clean, so the tests above cannot tell whose finding blocks:\n${d.show(r)}`);
  });

  test(`trusted SR-24d: from a linked worktree ${label}, a Write of the project's ${c.RULES_DIR}/config.json is denied`, () => {
    const { project, wt, env } = projectWithWorktree(place);
    const r = d.hook('PreToolUse', { cwd: wt, env, file: path.join(project, c.RULES_DIR, 'config.json') });
    assert.equal(r.decision, 'deny', d.show(r));
  });
}

// Folders that only claim to be, or are no longer provably, a worktree of the
// project, or that borrow a genuine worktree's .git. Each returns the working
// directory, which holds a clean copy of the project's committed files and
// passes on its own: so only checking the project can block the Stop.
function cleanCopyInto(project, dir) {
  for (const rel of Object.keys(PROJECT_FILES).concat(path.join(c.RULES_DIR, 'config.json'))) {
    c.write(path.join(dir, rel), c.git(project, ['show', `HEAD:${rel}`]));
  }
}

const NOT_SUBSTITUTED = [
  // T1: a gitfile into a folder whose commondir names the project's git
  // directory, and whose gitdir points back, as a real record's does; only
  // the entry under the project's worktrees/ is missing.
  ['a forged worktree: a gitfile and a commondir naming the project\'s git directory', (project) => {
    const base = c.mkTemp('acc-forged-');
    const dir = path.join(base, 'forged');
    const gd = path.join(base, 'forged-gitdir');
    c.write(path.join(gd, 'HEAD'), 'ref: refs/heads/main\n');
    c.write(path.join(gd, 'commondir'), `${path.join(project, '.git')}\n`);
    c.write(path.join(gd, 'gitdir'), `${path.join(dir, '.git')}\n`);
    c.write(path.join(dir, '.git'), `gitdir: ${gd}\n`);
    cleanCopyInto(project, dir);
    c.git(dir, ['reset', '-q'], c.isolatedEnv());
    return dir;
  }],
  ['a forged worktree: a .git folder holding only HEAD and a commondir naming the project\'s git directory', (project) => {
    const dir = path.join(c.mkTemp('acc-forged-'), 'forged');
    c.write(path.join(dir, '.git', 'HEAD'), 'ref: refs/heads/main\n');
    c.write(path.join(dir, '.git', 'commondir'), `${path.join(project, '.git')}\n`);
    cleanCopyInto(project, dir);
    c.git(dir, ['reset', '-q'], c.isolatedEnv());
    return dir;
  }],
  ['a genuine worktree whose record\'s gitdir names another folder', (project) => {
    const wt = path.join(path.dirname(project), 'wt');
    c.git(project, ['worktree', 'add', '-q', '-b', 'work', wt], c.isolatedEnv());
    c.write(path.join(project, '.git', 'worktrees', 'wt', 'gitdir'), `${path.join(c.mkTemp('acc-elsewhere-'), '.git')}\n`);
    return wt;
  }],
  // A hard-linked copy of a genuine worktree (cp -al): every file, .git
  // included, the same inode as the worktree's.
  ['a hard-linked copy of a genuine worktree: its .git a hard link to the worktree\'s', (project) => {
    const { wt, dir } = linkedCopyOfWorktree(project);
    assert.equal(fs.lstatSync(path.join(dir, '.git')).ino, fs.lstatSync(path.join(wt, '.git')).ino, 'the copy\'s .git is not a hard link to the worktree\'s');
    return dir;
  }],
  ['a hard-linked copy of a genuine worktree whose .git is a symlink to the worktree\'s', (project) => {
    const { wt, dir } = linkedCopyOfWorktree(project);
    fs.rmSync(path.join(dir, '.git'));
    fs.symlinkSync(path.join(wt, '.git'), path.join(dir, '.git'));
    return dir;
  }],
];

// A genuine, clean, opted-in worktree of the project outside it, and a copy of
// it whose files are hard links to the worktree's (cp -al).
function linkedCopyOfWorktree(project) {
  const wt = path.join(path.dirname(project), 'wt');
  c.git(project, ['worktree', 'add', '-q', '-b', 'work', wt], c.isolatedEnv());
  const dir = path.join(c.mkTemp('acc-linked-'), 'copy');
  const r = c.run('cp', ['-al', wt, dir]);
  assert.equal(r.status, 0, `cp -al failed:\n${r.stderr}`);
  return { wt, dir };
}

for (const [label, make] of NOT_SUBSTITUTED) {
  for (const event of ['Stop', 'SubagentStop']) {
    test(`trusted SR-24c: ${label}: a ${event} there checks the project and blocks with its finding`, () => {
      const project = failingProject();
      const cwd = make(project);
      // The proof that git takes the folder for a worktree of the project,
      // clean on its own.
      assert.equal(fs.realpathSync(path.resolve(cwd, c.git(cwd, ['rev-parse', '--git-common-dir']).trim())), fs.realpathSync(path.join(project, '.git')));
      assert.equal(c.git(cwd, ['status', '--porcelain']).trim(), '', 'the folder is not clean on its own, so this test cannot tell whose finding blocks');
      const r = d.hook(event, { cwd, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }), fields: event === 'SubagentStop' ? SUBAGENT : {} });
      assertProjectFinding(r, label);
    });
  }

  test(`trusted SR-24d: ${label}: a Write of the project's ${c.RULES_DIR}/config.json from there is denied`, () => {
    const project = failingProject();
    const cwd = make(project);
    const r = d.hook('PreToolUse', { cwd, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }), file: path.join(project, c.RULES_DIR, 'config.json') });
    assert.equal(r.decision, 'deny', d.show(r));
  });
}

// A genuine worktree checked out at a commit from before the project opted
// in: it is not opted in at its HEAD, so the project is checked.
function projectWithOldWorktree() {
  const base = c.mkTemp('acc-repo-');
  const project = path.join(base, 'repo');
  fs.mkdirSync(project);
  const env = c.isolatedEnv();
  c.git(project, ['init', '-q', '-b', 'main'], env);
  c.write(path.join(project, 'README.md'), 'fixture\n');
  c.git(project, ['add', 'README.md'], env);
  c.git(project, ['commit', '-q', '-m', 'before opt-in'], env);
  const before = c.git(project, ['rev-parse', 'HEAD']).trim();
  c.write(path.join(project, c.RULES_DIR, 'config.json'), `${JSON.stringify(CONFIG, null, 2)}\n`);
  for (const [rel, content] of Object.entries(PROJECT_FILES)) c.write(path.join(project, rel), content);
  c.git(project, ['add', '-A'], env);
  c.git(project, ['commit', '-q', '-m', 'opt in'], env);
  fs.appendFileSync(path.join(project, 'README.md'), d.SECRET_LINE);
  const wt = path.join(base, 'old-wt');
  c.git(project, ['worktree', 'add', '-q', '-b', 'old', wt, before], env);
  return { project, wt, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }) };
}

for (const event of ['Stop', 'SubagentStop']) {
  test(`trusted SR-24c: a ${event} in a worktree at a commit before the project opted in checks the project and blocks with its finding`, () => {
    const { wt, env } = projectWithOldWorktree();
    assertProjectFinding(d.hook(event, { cwd: wt, env, fields: event === 'SubagentStop' ? SUBAGENT : {} }), 'a worktree from before opt-in');
  });
}

test(`trusted SR-24d: from a worktree at a commit before the project opted in, a Write of the project's ${c.RULES_DIR}/config.json is denied`, () => {
  const { project, wt, env } = projectWithOldWorktree();
  const r = d.hook('PreToolUse', { cwd: wt, env, file: path.join(project, c.RULES_DIR, 'config.json') });
  assert.equal(r.decision, 'deny', d.show(r));
});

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

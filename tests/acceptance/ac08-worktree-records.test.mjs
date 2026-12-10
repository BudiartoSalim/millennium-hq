// AC-8 (R2-PERF-2), SR-8 to SR-12: the guard learns the repository's other
// worktrees from the records under the common git directory, without a git
// process, and agrees with `git worktree list --porcelain`.
//
// Observed from outside through the role rule that applies in every
// worktree git lists: the software-engineer agent may not write under
// tests/acceptance in any listed worktree. The linked worktrees lie beside
// the main checkout, so a worktree the guard does not know is outside the
// repository and the same write is allowed.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';

const ENGINEER = { agent_type: 'software-engineer', agent_id: 'acc-engineer' };

function setup(opts = {}) {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': 'x\n' }, opts);
  const base = path.dirname(repo);
  const env = c.isolatedEnv();
  return { repo, base, env };
}

function addWorktree(s, name, extraArgs = []) {
  const wt = path.join(s.base, name);
  c.git(s.repo, ['worktree', 'add', '-q', ...extraArgs, wt], s.env);
  return wt;
}

function commonDir(s) {
  return c.git(s.repo, ['rev-parse', '--path-format=absolute', '--git-common-dir'], s.env).trim();
}

function recordDir(s, wt) {
  return path.join(commonDir(s), 'worktrees', path.basename(wt));
}

function gitLists(s, wt) {
  const out = c.git(s.repo, ['worktree', 'list', '--porcelain'], s.env);
  return out.split('\n').some((l) => l === `worktree ${wt}`);
}

function engineerWrite(s, wt, envOverride) {
  return c.preToolUse(s.repo, 'Write', { file_path: path.join(wt, 'tests', 'acceptance', 'a.test.mjs'), content: 'x' }, { extra: ENGINEER, env: envOverride, timeout: 20_000 });
}

function assertAgreesWithGit(s, wt, label) {
  const listed = gitLists(s, wt);
  const r = engineerWrite(s, wt);
  assert.notEqual(r.decision, 'timeout', `${label}: the hook hung`);
  assert.equal(r.decision, listed ? 'deny' : 'allow', `${label}: git ${listed ? 'lists' : 'does not list'} ${wt}, the guard answered ${r.decision}: ${r.reason}`);
}

test('AC-8 SR-8: a plain linked worktree is seen as git sees it', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  assertAgreesWithGit(s, wt, 'linked');
  assert.equal(engineerWrite(s, wt).decision, 'deny');
});

test('AC-8 SR-8: a locked worktree is seen as git sees it', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  c.git(s.repo, ['worktree', 'lock', '--reason', 'acceptance', wt], s.env);
  assertAgreesWithGit(s, wt, 'locked');
});

test('AC-8 SR-8: a record whose worktree directory is gone is seen as git sees it', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  fs.rmSync(wt, { recursive: true, force: true });
  assertAgreesWithGit(s, wt, 'directory gone');
});

test('AC-8 SR-8: an unreadable gitdir record is skipped as git skips it', { skip: process.getuid?.() === 0 ? 'root reads mode 000 files' : false }, () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  const keep = addWorktree(s, 'keep');
  const gd = path.join(recordDir(s, wt), 'gitdir');
  fs.chmodSync(gd, 0o000);
  try {
    assertAgreesWithGit(s, wt, 'unreadable gitdir');
    assertAgreesWithGit(s, keep, 'other worktree beside an unreadable record');
  } finally {
    fs.chmodSync(gd, 0o644);
  }
});

test('AC-8 SR-8: an empty gitdir record is skipped as git skips it', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  const keep = addWorktree(s, 'keep');
  fs.writeFileSync(path.join(recordDir(s, wt), 'gitdir'), '');
  assertAgreesWithGit(s, wt, 'empty gitdir');
  assertAgreesWithGit(s, keep, 'other worktree beside an empty record');
});

for (const [label, suffix] of [['trailing whitespace', '  \t\n'], ['CRLF', '\r\n']]) {
  test(`AC-8 SR-8: a gitdir with ${label} is read as git reads it`, () => {
    const s = setup();
    const wt = addWorktree(s, 'wt');
    const gd = path.join(recordDir(s, wt), 'gitdir');
    const content = fs.readFileSync(gd, 'utf8').replace(/\s+$/, '');
    fs.writeFileSync(gd, content + suffix);
    assertAgreesWithGit(s, wt, label);
    assert.equal(engineerWrite(s, wt).decision, 'deny', `${label}: git lists the worktree, so the write must be denied`);
  });
}

test('AC-8 SR-8 SR-11: a relative gitdir (worktree.useRelativePaths) is resolved as git resolves it', () => {
  const s = setup();
  const wt = path.join(s.base, 'wt');
  c.git(s.repo, ['worktree', 'add', '-q', wt], s.env);
  // Hand-write the relative form git 2.48+ writes, so the test does not
  // depend on the local git's version.
  const rd = recordDir(s, wt);
  const rel = path.relative(rd, path.join(wt, '.git'));
  fs.writeFileSync(path.join(rd, 'gitdir'), rel + '\n');
  assertAgreesWithGit(s, wt, 'relative gitdir');
  assert.equal(engineerWrite(s, wt).decision, 'deny');
});

test('AC-8 SR-8: a non-directory entry under worktrees/ is ignored as git ignores it', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  fs.writeFileSync(path.join(commonDir(s), 'worktrees', 'stray-file'), 'not a record\n');
  assertAgreesWithGit(s, wt, 'stray file beside a record');
  assert.equal(engineerWrite(s, wt).decision, 'deny');
});

test('AC-8 SR-8: a record directory that is a symlink is followed as git follows it', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  const rd = recordDir(s, wt);
  const moved = path.join(s.base, 'moved-record');
  fs.renameSync(rd, moved);
  fs.symlinkSync(moved, rd);
  assertAgreesWithGit(s, wt, 'linked record directory');
});

test('AC-8: a guarded write learns the worktrees without starting `git worktree`', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  const bin = c.mkTemp('acc-gitlog-');
  const log = path.join(bin, 'git.log');
  const realGit = c.run('sh', ['-c', 'command -v git']).stdout.trim();
  c.write(path.join(bin, 'git'), `#!/bin/sh\nprintf '%s\\n' "$*" >> '${log}'\nexec '${realGit}' "$@"\n`, 0o755);
  const env = c.isolatedEnv({ PATH: `${bin}:${process.env.PATH}` });
  const r = engineerWrite(s, wt, env);
  assert.equal(r.decision, 'deny', r.reason);
  const calls = fs.existsSync(log) ? fs.readFileSync(log, 'utf8') : '';
  assert.ok(calls.length > 0, 'the engine never ran the git on PATH, so this test observes nothing');
  assert.doesNotMatch(calls, /(^|\s)worktree(\s|$)/m, `the guard started git worktree:\n${calls}`);
});

function assertBlocksNamingRecord(s, wt, label) {
  const r = engineerWrite(s, wt);
  assert.notEqual(r.decision, 'timeout', `${label}: the hook hung`);
  assert.ok(r.ms < 5_000, `${label}: took ${r.ms} ms`);
  assert.ok(r.decision === 'deny' || r.decision === 'block', `${label}: expected a block, got ${r.decision}`);
  // Any other write in the repository blocks as well: the set of worktrees is unknown.
  const other = c.preToolUse(s.repo, 'Write', { file_path: path.join(s.repo, 'notes.txt'), content: 'x' }, { timeout: 20_000 });
  assert.ok(other.decision === 'deny' || other.decision === 'block', `${label}: an ordinary write was ${other.decision}`);
  return r.reason + other.reason;
}

test('AC-8 SR-9: a gitdir that is a FIFO is never opened, and blocks fast naming the record and the fix', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  const gd = path.join(recordDir(s, wt), 'gitdir');
  fs.rmSync(gd);
  const mk = c.run('mkfifo', [gd]);
  assert.equal(mk.status, 0, mk.stderr);
  const reason = assertBlocksNamingRecord(s, wt, 'FIFO gitdir');
  assert.match(reason, /wt/, 'the message names the record');
  assert.match(reason, /git worktree (remove|prune)/, 'the message gives the fix');
});

test('AC-8 SR-9: a gitdir that is a directory blocks naming the record', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  const gd = path.join(recordDir(s, wt), 'gitdir');
  fs.rmSync(gd);
  fs.mkdirSync(gd);
  const reason = assertBlocksNamingRecord(s, wt, 'directory gitdir');
  assert.match(reason, /git worktree (remove|prune)/);
});

test('AC-8 SR-9: a gitdir that is a symlink is never followed and blocks', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  const gd = path.join(recordDir(s, wt), 'gitdir');
  const real = path.join(s.base, 'real-gitdir');
  fs.renameSync(gd, real);
  fs.symlinkSync(real, gd);
  const reason = assertBlocksNamingRecord(s, wt, 'symlink gitdir');
  assert.match(reason, /git worktree (remove|prune)/);
});

test('AC-8 SR-10: a gitdir over 64 KiB blocks', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  const gd = path.join(recordDir(s, wt), 'gitdir');
  fs.writeFileSync(gd, path.join(wt, '.git') + ' '.repeat(64 * 1024 + 16) + '\n');
  assertBlocksNamingRecord(s, wt, 'oversized gitdir');
});

test('AC-8 SR-10: a gitdir holding a NUL byte blocks', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  const gd = path.join(recordDir(s, wt), 'gitdir');
  fs.writeFileSync(gd, path.join(wt, '.git') + '\0x\n');
  assertBlocksNamingRecord(s, wt, 'NUL in gitdir');
});

test('AC-8 SR-10: more than 10,000 worktree records block', () => {
  const s = setup();
  const wt = addWorktree(s, 'wt');
  const root = path.join(commonDir(s), 'worktrees');
  for (let i = 0; i < 10_001; i++) {
    const d = path.join(root, `many${i}`);
    fs.mkdirSync(d);
    fs.writeFileSync(path.join(d, 'gitdir'), path.join(s.base, `gone${i}`, '.git') + '\n');
  }
  const r = engineerWrite(s, wt);
  assert.notEqual(r.decision, 'timeout');
  assert.ok(r.decision === 'deny' || r.decision === 'block', `expected a block, got ${r.decision}`);
  const other = c.preToolUse(s.repo, 'Write', { file_path: path.join(s.repo, 'notes.txt'), content: 'x' }, { timeout: 30_000 });
  assert.ok(other.decision === 'deny' || other.decision === 'block', `an ordinary write was ${other.decision}`);
});

test('AC-8 SR-12: a common git directory not named .git falls back to git worktree list', () => {
  const parent = c.mkTemp('acc-sepgit-');
  const repo = path.join(parent, 'repo');
  const gd = path.join(parent, 'store.gitdir');
  const env = c.isolatedEnv();
  c.git(parent, ['init', '-q', '-b', 'main', `--separate-git-dir=${gd}`, repo], env);
  c.write(path.join(repo, c.RULES_DIR, 'config.json'), JSON.stringify(c.SHELL_CONFIG) + '\n');
  c.write(path.join(repo, 'README.md'), 'x\n');
  c.git(repo, ['add', '-A'], env);
  c.git(repo, ['commit', '-q', '-m', 'base'], env);
  const s = { repo, base: parent, env };
  const wt = addWorktree(s, 'wt');
  assertAgreesWithGit(s, wt, 'separate git dir');
  assert.equal(engineerWrite(s, wt).decision, 'deny');
});

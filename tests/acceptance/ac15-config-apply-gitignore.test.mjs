// AC-15 (L-1): `millennium-code-qc config apply` adds no worktree directory
// line to .gitignore when an equivalent pattern is already there, and the
// last matching line decides, as in git. Run in throwaway repositories under
// TMPDIR, through the documented non-interactive flow (`--confirm DIGEST`).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';

function applyWith(gitignore) {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': 'x\n', '.gitignore': gitignore });
  fs.writeFileSync(path.join(repo, 'millennium.proposal.json'), JSON.stringify({
    version: 1,
    config: { version: 1, languages: ['shell'], shell: { lint: 'off' }, paths: { acceptanceTests: 'tests/acceptance' } },
  }));
  const env = c.isolatedEnv();
  const first = c.run(c.engine(), ['config', 'apply'], { cwd: repo, env, input: '' });
  const m = (first.stdout + first.stderr).match(/--confirm ([0-9a-f]+)/);
  assert.ok(m, `config apply printed no digest:\n${first.stdout}${first.stderr}`);
  const r = c.run(c.engine(), ['config', 'apply', '--confirm', m[1]], { cwd: repo, env });
  assert.equal(r.status, 0, r.stdout + r.stderr);
  return { repo, text: fs.readFileSync(path.join(repo, '.gitignore'), 'utf8'), env };
}

function count(text, re) {
  return text.split('\n').filter((l) => re.test(l)).length;
}

const CLAUDE_WT = /^\/?\.claude\/worktrees\/?$/;

function isIgnoredByGit(s, rel) {
  const r = c.run('git', ['check-ignore', '-q', rel], { cwd: s.repo, env: s.env });
  return r.status === 0;
}

for (const existing of ['/.claude/worktrees/', '/.claude/worktrees', '.claude/worktrees/', '.claude/worktrees']) {
  test(`AC-15: with ${JSON.stringify(existing)} already in .gitignore, no worktree line is added`, () => {
    const s = applyWith(`node_modules/\n${existing}\n`);
    assert.equal(count(s.text, CLAUDE_WT), 1, `.gitignore now:\n${s.text}`);
    assert.ok(isIgnoredByGit(s, '.claude/worktrees/x'));
  });
}

test('AC-15: a pattern under a different path does not count, so the line is added', () => {
  const s = applyWith('/sub/.claude/worktrees/\n');
  assert.equal(count(s.text, CLAUDE_WT), 1, `.gitignore now:\n${s.text}`);
  assert.ok(isIgnoredByGit(s, '.claude/worktrees/x'), 'the worktree directory is still not ignored');
});

test('AC-15: a pattern that does not cover the directory does not count, so the line is added', () => {
  const s = applyWith('/.claude/worktrees-old/\n');
  assert.equal(count(s.text, CLAUDE_WT), 1, `.gitignore now:\n${s.text}`);
  assert.ok(isIgnoredByGit(s, '.claude/worktrees/x'));
});

test('AC-15 T37: a later negation of the directory means it is not ignored, so the line is added after it', () => {
  const s = applyWith('/.claude/worktrees/\n!/.claude/worktrees/\n');
  assert.ok(isIgnoredByGit(s, '.claude/worktrees/x'), `git does not ignore the worktree directory after apply:\n${s.text}`);
});

test('AC-15: an earlier negation followed by an equivalent pattern counts as ignored: no line is added', () => {
  const s = applyWith('!/.claude/worktrees/\n/.claude/worktrees\n');
  assert.equal(count(s.text, CLAUDE_WT), 1, `.gitignore now:\n${s.text}`);
  assert.ok(isIgnoredByGit(s, '.claude/worktrees/x'));
});

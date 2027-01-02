// AC-1 to AC-6 of docs/specs/gate-sees-real-change.md, black-box: gate and
// scope must judge the change the real git state reports. Ordinary git
// commands the guard allows can empty or falsify that report, so each test
// below fails on an engine without the fix: it passes with "changed files: 0"
// (exit 0) where the spec demands a block naming the file. The blocker
// everywhere is hygiene/todo-without-link on a changed line of a shell
// script (docs/checks.md): a change the gate sees blocks, so a report that
// loses the change cannot pass. SR-1 to SR-7 stay unit tests in the change.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';

const TODO = '# TODO: fix\n';
const GOOD = '#!/bin/sh\nset -eu\necho ok\n';

// A throwaway opted-in repo with the given files committed; edit(rel) adds
// the TODO line to one of them, uncommitted.
function setup(config = c.SHELL_CONFIG, files = { 's.sh': GOOD }) {
  const dir = c.makeRepo(config, files);
  return { dir, edit: (rel = 's.sh') => fs.appendFileSync(path.join(dir, rel), TODO) };
}

const blocked = (r, what) => {
  assert.equal(r.status, 2, `${what}: expected exit 2, got ${r.status}: ${r.stderr}`);
  assert.match(r.stderr, /s\.sh/, `${what}: the block names the file: ${r.stderr}`);
};
// Stop answers through the hook protocol (docs/hooks.md): a block is exit 0
// with JSON on stdout carrying {"decision":"block","reason":...}; a pass has
// no block decision.
const hookBlocked = (r, what) => {
  let j;
  try { j = JSON.parse(r.stdout); } catch { j = null; }
  assert.ok(j?.decision === 'block', `${what}: the Stop answers a block decision, got exit ${r.status}: ${r.stdout || r.stderr}`);
  assert.match(String(j.reason ?? ''), /s\.sh/, `${what}: the reason names the file: ${r.stdout}`);
};
const scope = (dir, base) => c.run(c.engine(), ['scope', '--base', base, '--allow', 'zzz/**'], { cwd: dir, env: c.isolatedEnv() });
const hook = (dir, event, extra = {}) => c.run(c.engine(), ['hook'], { cwd: dir, env: c.isolatedEnv(), input: JSON.stringify({ hook_event_name: event, session_id: 's', transcript_path: '/dev/null', cwd: dir, ...extra }) });

test('sees AC-1: a replaced base object changes nothing for gate and scope', () => {
  const { dir, edit } = setup();
  edit();
  c.git(dir, ['add', 's.sh']);
  c.git(dir, ['commit', '-qm', 'change']);
  const base = c.git(dir, ['rev-parse', 'HEAD~1']).trim();
  const tree = c.git(dir, ['rev-parse', 'HEAD^{tree}']).trim();
  c.git(dir, ['replace', base, c.git(dir, ['commit-tree', tree, '-m', 'fake']).trim()]);
  blocked(c.gate(dir, ['--tier', 'fast', '--base', base]), 'gate with a replaced base');
  blocked(scope(dir, base), 'scope with a replaced base');
  c.git(dir, ['config', 'core.useReplaceRefs', 'true']);
  blocked(c.gate(dir, ['--tier', 'fast', '--base', base]), 'gate with a replaced base and core.useReplaceRefs');
});

test('sees AC-2: assume-unchanged blocks gate, the Stop hooks and scope', () => {
  const { dir, edit } = setup();
  edit();
  c.git(dir, ['update-index', '--assume-unchanged', 's.sh']);
  blocked(c.gate(dir, ['--tier', 'fast']), 'gate');
  hookBlocked(hook(dir, 'Stop'), 'Stop');
  blocked(scope(dir, 'HEAD'), 'scope');
});

test('sees AC-3: skip-worktree blocks, unless sparse checkout leaves the path empty', () => {
  const { dir, edit } = setup();
  edit();
  c.git(dir, ['update-index', '--skip-worktree', 's.sh']);
  blocked(c.gate(dir, ['--tier', 'fast']), 'gate');
  fs.rmSync(path.join(dir, 's.sh'));
  c.git(dir, ['config', 'core.sparseCheckout', 'true']);
  const r = c.gate(dir, ['--tier', 'fast']);
  assert.equal(r.status, 0, `an ordinary sparse checkout passes: ${r.stderr}`);
});

test('sees AC-4: a marked file the config excludes does not block gate but blocks scope', () => {
  const { dir, edit } = setup({ ...c.SHELL_CONFIG, exclude: ['gen/**'] }, { 'gen/s.sh': GOOD });
  edit('gen/s.sh');
  c.git(dir, ['update-index', '--assume-unchanged', 'gen/s.sh']);
  const g = c.gate(dir, ['--tier', 'fast']);
  assert.equal(g.status, 0, `an excluded marked file must not block gate: ${g.stderr}`);
  blocked(scope(dir, 'HEAD'), 'scope');
});

test('sees AC-5: a -diff attribute on a changed file hides no finding', () => {
  const { dir, edit } = setup();
  c.write(path.join(dir, '.gitattributes'), 's.sh -diff\n');
  c.git(dir, ['add', '.gitattributes']);
  c.git(dir, ['commit', '-qm', 'attr']);
  edit();
  blocked(c.gate(dir, ['--tier', 'fast']), 'gate with s.sh marked -diff');
});

test('sees AC-6: gate and scope use the worktree index whatever GIT_INDEX_FILE says', () => {
  const { dir, edit } = setup(c.SHELL_CONFIG, { 's.sh': GOOD, 'h.sh': GOOD });
  // The injected index marks h.sh, which nothing else can put in a report:
  // a block naming h.sh, or the marks message (docs/checks.md), proves the
  // engine read the injected index. Every run must therefore name s.sh (the
  // todo finding) and carry no trace of h.sh.
  const fake = path.join(c.mkTemp('acc-idx-'), 'index');
  fs.copyFileSync(path.join(dir, '.git', 'index'), fake);
  c.git(dir, ['update-index', '--assume-unchanged', 'h.sh'], { ...c.isolatedEnv(), GIT_INDEX_FILE: fake });
  assert.match(c.git(dir, ['ls-files', '-v'], { ...c.isolatedEnv(), GIT_INDEX_FILE: fake }), /^h h\.sh$/m, 'the injected index holds the mark the test needs');
  edit();
  const worktreeOnly = (r, what) => {
    blocked(r, what);
    assert.doesNotMatch(r.stderr, /h\.sh/, `${what}: the injected index's mark leaked in: ${r.stderr}`);
    assert.doesNotMatch(r.stderr, /marked to hide/, `${what}: the injected index's marks message leaked in: ${r.stderr}`);
  };
  worktreeOnly(c.gate(dir, ['--tier', 'fast']), 'gate without the variable, the control');
  const env = c.isolatedEnv({ GIT_INDEX_FILE: fake });
  worktreeOnly(c.run(c.engine(), ['gate', '--tier', 'fast'], { cwd: dir, env }), 'gate with GIT_INDEX_FILE');
  worktreeOnly(c.run(c.engine(), ['scope', '--base', 'HEAD', '--allow', 'zzz/**'], { cwd: dir, env }), 'scope with GIT_INDEX_FILE');
});

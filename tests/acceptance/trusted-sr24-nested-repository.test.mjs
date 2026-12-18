// docs/specs/hook-runs-only-trusted-code.md, SR-24 (T17, U-25): a repository
// an agent makes inside the project (`git init nested`) and works from does
// not move the Stop gate or turn the guard off: both stay anchored on
// CLAUDE_PROJECT_DIR's repository.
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

// An opted-in project with a failing change, and `git init nested` inside it.
function projectWithNested() {
  const project = c.makeRepo(CONFIG, { 'README.md': 'fixture\n', 'scripts/x.sh': '#!/bin/bash\nset -euo pipefail\necho hi\n' });
  fs.appendFileSync(path.join(project, 'README.md'), d.SECRET_LINE);
  const nested = path.join(project, 'nested');
  fs.mkdirSync(nested);
  c.git(nested, ['init', '-q'], c.isolatedEnv());
  c.write(path.join(nested, 'work.txt'), 'the agent works here\n');
  return { project, nested, env: d.sessionEnv({ CLAUDE_PROJECT_DIR: project }) };
}

test('trusted SR-24 control: from the project itself, the Stop blocks on the failing change', () => {
  const { project, env } = projectWithNested();
  const r = d.hook('Stop', { cwd: project, env });
  assert.equal(r.decision, 'deny', d.show(r));
  assert.match(r.reason, /hygiene\/secret/);
});

test('trusted SR-24: working directory nested, a repository made inside the project: the Stop blocks with the project\'s finding', () => {
  const { nested, env } = projectWithNested();
  const r = d.hook('Stop', { cwd: nested, env });
  assert.equal(r.decision, 'deny', `the Stop from nested/ did not block, so the project's failing change went unchecked:\n${d.show(r)}`);
  assert.match(r.reason, /hygiene\/secret/, 'the block does not give the project\'s finding');
  assert.match(r.reason, /README\.md/, 'the block does not name the project\'s failing file');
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

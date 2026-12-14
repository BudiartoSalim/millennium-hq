// docs/specs/hook-runs-only-trusted-code.md, AC-11 (and AC-9 for mypy): mypy
// runs in the full tier only, and the fast tier says that it did not run. A
// stand-in mypy records its runs and reports the error it is told to.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';

function project(typeCheck = 'mypy') {
  const repo = c.makeRepo({ version: 1, languages: ['python'], python: { typeCheck } }, {
    '.gitignore': '.venv\n__pycache__\n',
    'app.py': 'def a():\n    return 1\n',
    'tests/test_app.py': 'import unittest\n\nimport app\n\n\nclass AppTest(unittest.TestCase):\n    def test_a(self):\n        self.assertEqual(app.a(), 1)\n',
  });
  fs.appendFileSync(path.join(repo, 'app.py'), '\n\ndef b():\n    return 2\n');
  return repo;
}

function fakeMypy(dir, marker, error = '') {
  c.write(path.join(dir, 'mypy'), `#!/bin/sh
printf 'mypy %s\\n' "$*" >> '${marker}'
if [ "$1" = --version ]; then echo 'mypy 1.11.0 (compiled: yes)'; exit 0; fi
${error ? `echo '${error}'\nexit 1` : 'exit 0'}
`, 0o755);
  return dir;
}

// The note: mypy was not run, and the full gate runs it.
function assertSaysNotRun(report) {
  const note = report.split('\n').filter((l) => /mypy/.test(l)).join('\n');
  assert.match(note, /not (been )?run|did not run|skipped|only in the full/i, `the report does not say that mypy was not run:\n${report}`);
  assert.match(note, /full/i, `the report does not say that the full gate runs mypy:\n${report}`);
}

const ERROR = 'app.py:2: error: boom  [misc]';

test('trusted AC-11: the fast tier does not run mypy, passes, and says that the full gate runs it', () => {
  const repo = project();
  const marker = tr.newMarker();
  const r = tr.gateFast(repo, { PATH: tr.pathWith(fakeMypy(c.mkTemp('acc-mypy-'), marker, ERROR)) });
  tr.assertNothingRan(marker, 'mypy ran in the fast tier');
  assert.equal(r.status, 0, r.stderr);
  assertSaysNotRun(r.stderr);
});

test('trusted AC-11: the full tier runs mypy and reports its errors', () => {
  const repo = project();
  const marker = tr.newMarker();
  const PATH = tr.pathWith(fakeMypy(c.mkTemp('acc-mypy-'), marker, ERROR));
  const r = tr.gateFull(repo, { PATH });
  assert.match(tr.ran(marker), /^mypy .*app\.py/m, 'mypy did not run in the full tier');
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /\[build\/type-error\] app\.py:2/);
});

test('trusted AC-11: the fast tier blocks on other findings and still says that mypy was not run', () => {
  const repo = project();
  fs.appendFileSync(path.join(repo, 'app.py'), '\n\n# TODO later\n');
  const r = tr.gateFast(repo);
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /todo-without-link/);
  assertSaysNotRun(r.stderr);
});

test('trusted AC-11: a missing mypy is reported in the full tier only', () => {
  assert.equal(c.hasCommand('mypy'), false, 'this test needs a PATH without mypy');
  const repo = project();
  const fast = tr.gateFast(repo);
  assert.equal(fast.status, 0, fast.stderr);
  assertSaysNotRun(fast.stderr);
  const full = tr.gateFull(repo);
  assert.equal(full.status, 2, full.stderr);
  assert.match(full.stderr, /\[toolchain\/tool-missing\] .*mypy/);
});

test('trusted AC-11: the Stop hook does not run mypy, nor a plugin its config names', () => {
  const repo = project();
  const marker = tr.newMarker();
  fs.writeFileSync(path.join(repo, 'mypy.ini'), '[mypy]\nplugins = planted.py\n');
  const r = tr.hook('Stop', { cwd: repo, env: { PATH: tr.pathWith(fakeMypy(c.mkTemp('acc-mypy-'), marker, ERROR)) } });
  tr.assertNothingRan(marker, 'the Stop hook ran mypy');
  assert.equal(r.decision, 'allow', r.reason);
});

test('trusted AC-11: without typeCheck the fast tier says nothing about mypy', () => {
  const r = tr.gateFast(project('off'));
  assert.equal(r.status, 0, r.stderr);
  assert.doesNotMatch(r.stderr, /mypy/);
});

test('trusted AC-9 AC-11: a mypy in the repository\'s .venv/bin runs in the full tier and not in the fast one', () => {
  const repo = project();
  const marker = tr.newMarker();
  const PATH = tr.pathWith(fakeMypy(path.join(repo, '.venv', 'bin'), marker));
  const fast = tr.gateFast(repo, { PATH });
  tr.assertNothingRan(marker, 'mypy ran in the fast tier');
  assert.equal(fast.status, 0, fast.stderr);
  const full = tr.gateFull(repo, { PATH });
  assert.match(tr.ran(marker), /^mypy .*app\.py/m, `the virtualenv's mypy did not run in the full tier:\n${full.stderr}`);
  assert.equal(full.status, 0, full.stderr);
});

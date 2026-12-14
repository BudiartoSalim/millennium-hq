// The documentation the spec requires, read at the head commit: what a user
// must be able to learn from docs/ alone (AC-9, AC-12, AC-14 / SR-32,
// AC-17). AC-4's and AC-7's documentation is checked in their own files.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as c from './lib/common.mjs';

function doc(rel) {
  const text = c.headFile(rel);
  assert.ok(text, `${rel} is not committed`);
  return text;
}

test('AC-12: docs/checks.md lists the GOFLAGS allowlist', () => {
  const checks = doc('docs/checks.md');
  // Each allowed flag by name, and the values that need spelling out.
  for (const flag of ['-mod', '-tags', '-trimpath', '-buildvcs', '-modcacherw', '-count', '-p', '-a', '-timeout']) {
    assert.ok(checks.includes('`' + flag + '`') || checks.includes('`' + flag + '='), `docs/checks.md does not list ${flag}`);
  }
  for (const word of ['readonly', 'vendor', 'auto']) assert.ok(checks.includes(word), `docs/checks.md does not give the value ${word}`);
  assert.match(checks, /GOFLAGS[\s\S]{0,2000}(allow|kept|accept)/i);
});

test('AC-14 SR-32: docs/checks.md states the same-user residual for coverage files', () => {
  const checks = doc('docs/checks.md');
  // The residual: a process running as the user that can write the private
  // base (or Go's work directory) can forge the coverage the gate reads.
  assert.match(checks, /same[- ]user|running as you|as the user|your user/i, 'no same-user residual');
  assert.match(checks, /forge/i, 'the residual does not say coverage can be forged');
  assert.match(checks, /CLAUDE_PLUGIN_DATA/);
});

test('AC-9: docs/hooks.md documents the git config writes the guard refuses, and branch, push and submodule upstream settings as residuals', () => {
  const hooks = doc('docs/hooks.md');
  assert.match(hooks, /git config/);
  assert.match(hooks, /git remote/);
  assert.match(hooks, /GIT_AUTHOR_|git -c user\.name/);
  assert.match(hooks, /upstream/i);
  assert.match(hooks, /submodule/i);
});

test('AC-13: the state folder fallback and its fix are documented', () => {
  const all = ['docs/hooks.md', 'docs/install.md', 'docs/cli.md', 'docs/pi.md', 'docs/configuration.md'].map((f) => c.headFile(f) ?? '').join('\n');
  assert.match(all, /MILLENNIUM_STATE_DIR/);
});

test('AC-17: docs/pi.md says absolute skill paths stay in the agent\'s prompt', () => {
  const pi = doc('docs/pi.md');
  assert.match(pi, /absolute/i);
  assert.match(pi, /skill/i);
  assert.match(pi, /SKILL\.md|skill name|plain name/i);
});

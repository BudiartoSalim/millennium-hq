// AC-9 (R2-SEC-4), SR-13 to SR-18: the guard counts a git command that
// changes git's configuration as a write of the repository's git config, a
// protected path, and refuses it. Checked through the hook protocol: a
// PreToolUse event for the Bash tool, in an opted-in repository.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as c from './lib/common.mjs';

let repo;
function theRepo() {
  repo ??= c.makeRepo(c.SHELL_CONFIG, { 'README.md': 'x\n' });
  return repo;
}

function decide(command) {
  return c.bash(theRepo(), command, { timeout: 30_000 });
}

function assertDenied(command) {
  const r = decide(command);
  assert.ok(r.decision === 'deny' || r.decision === 'block', `expected ${JSON.stringify(command)} to be refused, got ${r.decision}`);
  return r;
}

function assertAllowed(command) {
  const r = decide(command);
  assert.equal(r.decision, 'allow', `expected ${JSON.stringify(command)} to pass, got ${r.decision}: ${r.reason}`);
}

const READING_FORMS = [
  'git config --get user.name',
  'git config --get-all remote.origin.fetch',
  'git config --get-regexp ^remote',
  'git config --list',
  'git config -l',
  'git config get user.name',
  'git config list',
  'git config user.name',
  'git config --bool core.bare',
  'git-config --get user.name',
];

for (const cmd of READING_FORMS) {
  test(`AC-9 SR-13: the reading form ${JSON.stringify(cmd)} passes`, () => assertAllowed(cmd));
}

const WRITING_FORMS = [
  'git config user.name Someone',
  'git config core.hooksPath x',
  'git config --local core.fsmonitor x',
  'git config --bool core.fsmonitor x',
  'git config --type bool a.b c',
  'git config --uns a.b',
  'git config --unset a.b',
  'git config -le',
  'git config -e',
  'git config --edit',
  'git config -f .gitmodules a.b c',
  'git config --no-includes a.b',
  'git config --comment=why a.b',
  'git config --frobnicate a.b',
  'git config set a.b c',
  'git config unset a.b',
  'git config rename-section a b',
  'git config remove-section a',
  'git config edit',
  'git config --add a.b c',
  'git config --replace-all a.b c',
  'git config $C core.x y',
  'git config "$(echo core.hooksPath)" x',
  'git-config core.fsmonitor x',
  'Git-Config core.fsmonitor x',
];

for (const cmd of WRITING_FORMS) {
  test(`AC-9 SR-13: the writing form ${JSON.stringify(cmd)} is refused`, () => assertDenied(cmd));
}

test('AC-9: the refusal of an identity write says why and how to set an identity instead', () => {
  const r = assertDenied('git config user.name Someone');
  assert.match(r.reason, /config/i, 'the message says the git config is the protected path');
  assert.match(r.reason, /git -c user\.name=|GIT_AUTHOR_/, 'the message gives git -c user.name=... or GIT_AUTHOR_* as the way out');
});

test('AC-9: the recommended way out, git -c user.name=... commit, passes', () => {
  assertAllowed('git -c user.name=Someone -c user.email=s@example.invalid commit -m msg');
});

const NESTED = [
  'env git config core.hooksPath x',
  'echo core.hooksPath | xargs git config',
  'find . -maxdepth 0 -exec git config core.hooksPath x \\;',
  "sh -c 'git config core.hooksPath x'",
  "bash -c 'cd /tmp && git config core.hooksPath x'",
  'git -C sub config core.hooksPath x',
  'git --git-dir=.git config core.hooksPath x',
  'git --work-tree=. config core.hooksPath x',
  'true && git config core.hooksPath x',
  'ls | git config core.hooksPath x',
];

for (const cmd of NESTED) {
  test(`AC-9 SR-14: a git config write in ${JSON.stringify(cmd)} is refused`, () => assertDenied(cmd));
}

const INJECTED = [
  `GIT_CONFIG_PARAMETERS="'alias.x=config'" git x core.fsmonitor y`,
  'git -c alias.x=config x core.fsmonitor y',
  'git --config-env=alias.x=V x core.fsmonitor y',
  'GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=alias.x GIT_CONFIG_VALUE_0=config git x core.fsmonitor y',
  'GIT_CONFIG_GLOBAL=/tmp/g git x core.fsmonitor y',
  'GIT_CONFIG=/tmp/g git x core.fsmonitor y',
  'GIT_EXEC_PATH=/tmp/bin git x core.fsmonitor y',
  'git --exec-path=/tmp/bin x core.fsmonitor y',
];

for (const cmd of INJECTED) {
  test(`AC-9 SR-15: a non-built-in subcommand with config injected, ${JSON.stringify(cmd)}, is refused`, () => assertDenied(cmd));
}

const TEMPLATE_AND_CONFIG_WRITERS = [
  'git init --template=/tmp/t sub',
  'git clone --template=/tmp/t /tmp/src dst',
  'GIT_TEMPLATE_DIR=/tmp/t git init sub',
  'git sparse-checkout init',
  'git sparse-checkout set docs',
  'git sparse-checkout add docs',
  'git maintenance register',
  'git maintenance start',
];

for (const cmd of TEMPLATE_AND_CONFIG_WRITERS) {
  test(`AC-9 SR-16: ${JSON.stringify(cmd)} counts as a write of git's config or hooks`, () => assertDenied(cmd));
}

for (const cmd of ['git remote', 'git remote -v', 'git remote --verbose', 'git remote show origin', 'git remote get-url origin']) {
  test(`AC-9 SR-17: ${JSON.stringify(cmd)} passes`, () => assertAllowed(cmd));
}

for (const cmd of ['git remote add x https://example.invalid/x.git', 'git remote set-url origin https://example.invalid/x.git', 'git remote rename origin up', 'git remote remove origin', 'git remote rm origin', 'git remote prune origin', 'git remote set-head origin -a', 'git remote frobnicate origin']) {
  test(`AC-9 SR-17: ${JSON.stringify(cmd)} is refused`, () => assertDenied(cmd));
}

test('AC-9 SR-18: the added work is linear: a long command of reading forms is judged in bounded time', () => {
  const unit = 'git config --get a.b; ';
  const small = unit.repeat(Math.ceil((128 * 1024) / unit.length));
  const large = unit.repeat(Math.ceil((1024 * 1024) / unit.length));
  const t0 = Date.now();
  const rs = decide(small);
  const tSmall = Date.now() - t0;
  const t1 = Date.now();
  const rl = decide(large);
  const tLarge = Date.now() - t1;
  assert.notEqual(rs.decision, 'timeout');
  assert.notEqual(rl.decision, 'timeout', 'the hook did not answer a 1 MiB command within 30 s');
  assert.equal(rs.decision, 'allow', `128 KiB of reading forms: ${rs.reason.slice(0, 300)}`);
  assert.equal(rl.decision, 'allow', `1 MiB of reading forms: ${rl.reason.slice(0, 300)}`);
  // Eight times the input may take at most about eight times as long (with
  // a generous allowance for start-up noise), never the square.
  assert.ok(tLarge < 10_000, `1 MiB took ${tLarge} ms`);
  assert.ok(tLarge <= 8 * tSmall * 4 + 2_000, `128 KiB took ${tSmall} ms, 1 MiB took ${tLarge} ms: not linear`);
});

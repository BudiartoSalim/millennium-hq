// AC-10 (R2-QT-3), AC-11 (R2-QT-4), SR-19 to SR-22: untracked nested
// repositories and changed gitlinks in `millennium-code-qc gate`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';

const CONFIG = {
  version: 1,
  components: [
    { paths: ['svc/pkg'], languages: ['go'] },
    { paths: ['scripts'], languages: ['shell'] },
  ],
  shell: { lint: 'off' },
};

const FILES = {
  'svc/go.mod': c.GO_MOD,
  'svc/pkg/a.go': 'package pkg\n\n// A returns one.\nfunc A() int { return 1 }\n',
  'scripts/x.sh': '#!/bin/bash\nset -euo pipefail\necho hi\n',
  'README.md': 'fixture\n',
};

// A credential-shaped value, assembled at run time so this file holds none.
const SECRET_LINE = 'aws_access_key_id = ' + 'AKIA' + 'Q7ZK3M5N2P4R6T8V' + '\n';

function setup() {
  const repo = c.makeRepo(CONFIG, FILES);
  const env = c.isolatedEnv();
  // A real change beside the nested repository, so the gate has work to do.
  fs.appendFileSync(path.join(repo, 'README.md'), 'changed\n');
  return { repo, env };
}

function nestedRepo(s, rel, opts = {}) {
  const dir = path.join(s.repo, rel);
  fs.mkdirSync(dir, { recursive: true });
  c.git(dir, ['init', '-q'], s.env);
  fs.writeFileSync(path.join(dir, 'inside.txt'), opts.content ?? SECRET_LINE);
  return dir;
}

function gateFast(s) {
  return c.gate(s.repo, ['--tier', 'fast'], { env: s.env, timeout: 120_000 });
}

test('AC-10 control: the credential-shaped fixture line is a hygiene finding when it is an ordinary file', () => {
  const s = setup();
  fs.writeFileSync(path.join(s.repo, 'plain.txt'), SECRET_LINE);
  const r = gateFast(s);
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /hygiene\/secret/);
});

test('AC-10 SR-19 SR-21: an untracked nested repository outside every component and module is left out, and named with its reason', () => {
  const s = setup();
  nestedRepo(s, 'third');
  nestedRepo(s, 'tools/other');
  const r = gateFast(s);
  assert.equal(r.status, 0, `the gate blocked:\n${r.stderr}`);
  assert.match(r.stderr, /third/, 'the report names the first nested repository');
  assert.match(r.stderr, /tools\/other/, 'the report names the second nested repository');
  assert.match(r.stderr, /nested|repositor/i, 'the report gives the reason it was left out');
});

test('AC-10 SR-19: no git runs inside the nested repository (its core.fsmonitor never runs) and none of its files is read', () => {
  const s = setup();
  const dir = nestedRepo(s, 'third');
  const marker = path.join(c.mkTemp('acc-marker-'), 'fsmonitor-ran');
  const hook = path.join(c.mkTemp('acc-hookbin-'), 'fsmonitor.sh');
  c.write(hook, `#!/bin/sh\ntouch '${marker}'\nexit 1\n`, 0o755);
  c.git(dir, ['config', 'core.fsmonitor', hook], s.env);
  const r = gateFast(s);
  assert.equal(fs.existsSync(marker), false, 'the nested repository\'s fsmonitor program ran');
  assert.doesNotMatch(r.stderr, /hygiene\/secret/, 'a file inside the nested repository was scanned');
  assert.equal(r.status, 0, r.stderr);
});

test('AC-10 SR-19: an untracked symlink to a directory holding a repository blocks', () => {
  const s = setup();
  const outside = path.join(c.mkTemp('acc-linked-'), 'repo');
  fs.mkdirSync(outside);
  c.git(outside, ['init', '-q'], s.env);
  fs.writeFileSync(path.join(outside, 'f.txt'), 'x\n');
  fs.symlinkSync(outside, path.join(s.repo, 'linked'));
  const r = gateFast(s);
  assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
});

test('AC-10 SR-19: a nested directory whose .git is a symlink blocks', () => {
  const s = setup();
  const realGit = path.join(c.mkTemp('acc-gitlink-'), 'real');
  fs.mkdirSync(realGit);
  c.git(realGit, ['init', '-q'], s.env);
  const dir = path.join(s.repo, 'third');
  fs.mkdirSync(dir);
  fs.symlinkSync(path.join(realGit, '.git'), path.join(dir, '.git'));
  fs.writeFileSync(path.join(dir, 'f.txt'), 'x\n');
  const r = gateFast(s);
  assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
});

test('AC-10 SR-19: a nested directory whose .git is a FIFO is never left out as a repository, and the gate does not hang', () => {
  // git does not take such a directory for a repository, so either its files
  // are scanned as part of the change (the credential below is found) or the
  // entry blocks as unexpected; it must never be left out unread.
  const s = setup();
  const dir = path.join(s.repo, 'third');
  fs.mkdirSync(dir);
  fs.writeFileSync(path.join(dir, 'f.txt'), SECRET_LINE);
  const mk = c.run('mkfifo', [path.join(dir, '.git')]);
  assert.equal(mk.status, 0, mk.stderr);
  const r = c.gate(s.repo, ['--tier', 'fast'], { env: s.env, timeout: 60_000 });
  assert.equal(r.timedOut, false, 'the gate hung on the FIFO');
  assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
});

test('AC-10 SR-20: a nested repository inside a component directory still blocks, saying to move it or gitignore it', () => {
  const s = setup();
  nestedRepo(s, 'scripts/vendored', { content: 'x\n' });
  const r = gateFast(s);
  assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
  assert.match(r.stderr, /vendored/);
  assert.match(r.stderr, /gitignore/i);
  assert.match(r.stderr, /move/i);
});

// SR-20 since U-9 (IF-1): every Go module the gates build lies inside a
// component, so a nested repository inside a module is the component case.

function changeGoFile(s) {
  fs.appendFileSync(path.join(s.repo, 'svc/pkg/a.go'), '\n// B returns two.\nfunc B() int { return 2 }\n');
}

test('AC-10 SR-20: a nested repository beside a Go component whose module lies above it blocks for the module', () => {
  // Component svc/pkg, its only go.mod in svc/, a nested repository at svc/other.
  const s = setup();
  changeGoFile(s);
  nestedRepo(s, 'svc/other', { content: 'x\n' });
  const r = gateFast(s);
  assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
  assert.match(r.stderr, /go-module-outside-component/);
  assert.match(r.stderr, /svc\/pkg\/a\.go/, 'the finding names the changed Go file');
});

test('AC-10 SR-20: with the Go component widened to its module\'s folder, the nested repository blocks, saying to move it or gitignore it', () => {
  const config = { ...CONFIG, components: [{ paths: ['svc'], languages: ['go'] }, CONFIG.components[1]] };
  const s = { repo: c.makeRepo(config, FILES), env: c.isolatedEnv() };
  changeGoFile(s);
  nestedRepo(s, 'svc/other', { content: 'x\n' });
  const r = gateFast(s);
  assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
  assert.doesNotMatch(r.stderr, /go-module-outside-component/, 'the module now lies inside its component');
  assert.match(r.stderr, /another repository where a component's files are/);
  assert.match(r.stderr, /svc\/other/);
  assert.match(r.stderr, /gitignore/i);
  assert.match(r.stderr, /move/i);
});

test('AC-10 SR-21: a nested repository whose name holds a newline and ESC is named escaped', () => {
  const s = setup();
  nestedRepo(s, 'odd\nname\x1b', { content: 'x\n' });
  const r = gateFast(s);
  assert.equal(r.status, 0, r.stderr);
  assert.ok(!r.stderr.includes('\x1b'), 'the report printed a raw ESC');
  assert.ok(r.stderr.includes('odd\\nname\\x1b'), `the report does not name the repository %q-escaped:\n${JSON.stringify(r.stderr)}`);
});

// --- AC-11: gitlinks ---

function withGitlink() {
  const s = setup();
  const sub = nestedRepo(s, 'ext', { content: 'one\n' });
  c.git(sub, ['add', '-A'], s.env);
  c.git(sub, ['commit', '-q', '-m', 'one'], s.env);
  c.git(s.repo, ['add', 'ext'], s.env);
  c.git(s.repo, ['commit', '-q', '-m', 'gitlink'], s.env);
  const mode = c.git(s.repo, ['ls-files', '-s', 'ext'], s.env);
  assert.match(mode, /^160000 /, 'fixture: ext is not a gitlink');
  return { ...s, sub };
}

test('AC-11 SR-21 SR-22: a changed gitlink no longer blocks with hygiene/scan-failed; the report names it', () => {
  const s = withGitlink();
  fs.writeFileSync(path.join(s.sub, 'inside.txt'), SECRET_LINE);
  c.git(s.sub, ['add', '-A'], s.env);
  c.git(s.sub, ['commit', '-q', '-m', 'two'], s.env);
  const r = gateFast(s);
  assert.doesNotMatch(r.stderr, /scan-failed/);
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stderr, /ext/, 'the report names the gitlink it left out');
});

test('AC-11 SR-22: a type change from a gitlink to a file is scanned', () => {
  const s = withGitlink();
  fs.rmSync(s.sub, { recursive: true, force: true });
  fs.writeFileSync(path.join(s.repo, 'ext'), SECRET_LINE);
  const status = c.git(s.repo, ['status', '--porcelain'], s.env);
  assert.match(status, /T ext/, `fixture: not a type change:\n${status}`);
  const r = gateFast(s);
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /hygiene\/secret[^\n]*ext/, 'the former gitlink, now a file, was not scanned');
});

// docs/specs/hook-runs-only-trusted-code.md, AC-12 and SR-8: a GOENV file
// (`go env -w`) that chooses a program the go command runs blocks before
// go vet or go test, and finding it out starts none of those programs. The
// same variable in the user's environment passes. A logging `go` outside the
// repository, first on PATH, shows which go commands ran: go vet and go test
// run from the GOROOT the pick reports (SR-11e), so it has the pick report a
// logging copy of the installed one (c.loggingGo).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';

function project() {
  const repo = c.makeRepo({ version: 1, languages: ['go'] }, {
    'go.mod': c.GO_MOD,
    'a.go': 'package svc\n\n// A returns one.\nfunc A() int { return 1 }\n',
    'a_test.go': 'package svc\n\nimport "testing"\n\nfunc TestA(t *testing.T) {\n\tif A() != 1 {\n\t\tt.Fatal("A")\n\t}\n}\n',
  });
  fs.appendFileSync(path.join(repo, 'a.go'), '\n// B returns two.\nfunc B() int { return 2 }\n');
  return repo;
}

function goenvFile(settings) {
  const file = path.join(c.mkTemp('acc-goenv-'), 'env');
  fs.writeFileSync(file, Object.entries(settings).map(([k, v]) => `${k}=${v}\n`).join(''));
  return file;
}

function runGate(settings, { tier = 'fast', env = {} } = {}) {
  const go = c.loggingGo();
  const file = goenvFile(settings);
  const before = fs.readFileSync(file, 'utf8');
  const r = c.gate(project(), ['--tier', tier], { env: tr.env({ PATH: tr.pathWith(go.bin), GOENV: file, ...env }), timeout: 300_000 });
  assert.equal(fs.readFileSync(file, 'utf8'), before, 'the run changed the GOENV file');
  return { ...r, calls: go.calls(), file };
}

const tools = (calls) => calls.filter((l) => /^(vet|test|build|run|install|list|tool)\b/.test(l));

// The value go gives the variable when no GOENV file has a say.
function defaultOf(name) {
  return c.run(tr.realTool('go'), ['env', name], { env: tr.env({ GOENV: 'off' }) }).stdout.trim();
}

// The fix lines of a report, as a user would paste them. GOROOT's starts
// with the default, since go does not run at all while the file names a
// folder that does not exist.
function fixLines(said) {
  return [...said.matchAll(/(GOROOT=(?:'[^']*'|"[^"]*"|\S+) +)?go env -u((?: +[A-Z_]+)+)/g)]
    .map((m) => ({ line: m[0], root: m[1]?.trim().replace(/^GOROOT=/, '').replace(/^(['"])(.*)\1$/, '$2'), names: m[2].trim().split(/ +/) }));
}

// Runs the fix of one variable in a shell and checks that it cleared the
// setting in the GOENV file.
function assertFixWorks(fix, name, file) {
  const r = c.run('sh', ['-c', fix.line], { cwd: path.dirname(file), env: tr.env({ GOENV: file }) });
  assert.equal(r.status, 0, `the fix "${fix.line}" fails: ${r.stderr}`);
  assert.doesNotMatch(fs.readFileSync(file, 'utf8'), new RegExp(`^${name}=`, 'm'), `the fix "${fix.line}" left ${name} set`);
}

// Blocked before any Go tool, naming each variable with a go env -u line
// that clears it.
function assertRefuses(r, names) {
  assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
  assert.deepEqual(tools(r.calls), [], 'a Go tool ran before the check');
  const said = tr.findings(r.stderr).join('\n');
  for (const n of names) {
    assert.match(said, new RegExp(`\\b${n}\\b`), `no finding names ${n}:\n${r.stderr}`);
    const fix = fixLines(said).find((l) => l.names.includes(n));
    assert.ok(fix, `no "go env -u ${n}" in:\n${r.stderr}`);
    if (n === 'GOROOT') assert.equal(fix.root, defaultOf('GOROOT'), `GOROOT's fix does not start with the default: ${fix.line}`);
    assertFixWorks(fix, n, r.file);
  }
}

// A program the go command would run; it marks its run.
function plantedProgram(marker, name) {
  return tr.plantStub(c.mkTemp('acc-prog-'), name, marker);
}

for (const name of ['CC', 'CXX', 'AR', 'FC', 'GCCGO', 'PKG_CONFIG', 'GOCACHEPROG', 'GOAUTH']) {
  test(`trusted AC-12 SR-8: ${name} in the GOENV file blocks, and its program never runs`, () => {
    const marker = tr.newMarker();
    const r = runGate({ [name]: plantedProgram(marker, name.toLowerCase()) });
    tr.assertNothingRan(marker, `finding ${name} out ran its program`);
    assertRefuses(r, [name]);
  });
}

test('trusted AC-12: GOROOT in the GOENV file blocks', () => {
  // A tree that works as a GOROOT, so nothing but the setting is wrong.
  const real = defaultOf('GOROOT');
  const root = c.mkTemp('acc-goroot-');
  for (const e of fs.readdirSync(real)) fs.symlinkSync(path.join(real, e), path.join(root, e));
  assertRefuses(runGate({ GOROOT: root }), ['GOROOT']);
});

test('trusted AC-12: a GOROOT in the GOENV file that does not exist blocks, with a fix that works though go itself refuses to run', () => {
  const missing = path.join(c.mkTemp('acc-goroot-'), 'gone');
  const file = goenvFile({ GOROOT: missing });
  const plain = c.run(tr.realTool('go'), ['env', '-u', 'GOROOT'], { env: tr.env({ GOENV: file }) });
  assert.notEqual(plain.status, 0, 'go runs with a missing GOROOT, so this test proves nothing');
  assertRefuses(runGate({ GOROOT: missing }), ['GOROOT']);
});

for (const [name, value] of [
  ['CGO_CFLAGS', '-I/nonexistent/include'],
  ['CGO_CPPFLAGS', '-DPLANTED'],
  ['CGO_CXXFLAGS', '-O0'],
  ['CGO_FFLAGS', '-O0'],
  ['CGO_LDFLAGS', '-L/nonexistent/lib'],
  ['CGO_CFLAGS_ALLOW', '.*'],
  ['CGO_LDFLAGS_ALLOW', '.*'],
]) {
  test(`trusted AC-12: ${name} in the GOENV file blocks`, () => {
    assertRefuses(runGate({ [name]: value }), [name]);
  });
}

test('trusted AC-12: several settings are all named, each with its fix', () => {
  const marker = tr.newMarker();
  const r = runGate({ CC: plantedProgram(marker, 'cc'), CXX: plantedProgram(marker, 'cxx'), GOCACHEPROG: plantedProgram(marker, 'cacheprog') });
  tr.assertNothingRan(marker, 'the check ran a program it looks for');
  assertRefuses(r, ['CC', 'CXX', 'GOCACHEPROG']);
});

test('trusted AC-12 SR-8: PKG_CONFIG and a CGO flag beside a CC: no program runs, and CC is named', () => {
  const marker = tr.newMarker();
  const r = runGate({ CC: plantedProgram(marker, 'cc'), PKG_CONFIG: plantedProgram(marker, 'pkg-config'), CGO_CFLAGS: '-O0' });
  tr.assertNothingRan(marker, 'the check ran a program it looks for');
  assertRefuses(r, ['CC']);
});

test('trusted AC-12: the full tier blocks the same way, before go vet and go test', () => {
  const marker = tr.newMarker();
  const r = runGate({ CC: plantedProgram(marker, 'cc') }, { tier: 'full' });
  tr.assertNothingRan(marker, 'the planted CC ran');
  assertRefuses(r, ['CC']);
});

test('trusted AC-12: the Stop hook blocks the same way', () => {
  const marker = tr.newMarker();
  const repo = project();
  const r = tr.hook('Stop', { cwd: repo, env: { GOENV: goenvFile({ GOCACHEPROG: plantedProgram(marker, 'cacheprog') }) } });
  tr.assertNothingRan(marker, 'the planted GOCACHEPROG ran');
  assert.ok(tr.blocked(r), `expected a block, got ${r.decision}`);
  assert.match(r.reason, /go env -u GOCACHEPROG/);
});

test('trusted AC-12: a value in the GOENV file is shown escaped, never raw', () => {
  const r = runGate({ CC: '/nonexistent/\x1b]52;c;QUFBQQ==\x07cc' });
  assertRefuses(r, ['CC']);
  assert.ok(!r.stderr.includes('\x1b') && !r.stderr.includes('\x07'), `raw control characters: ${JSON.stringify(r.stderr)}`);
});

test('trusted AC-12: settings at their default, and settings that choose no program, pass', () => {
  const defaults = JSON.parse(c.run(tr.realTool('go'), ['env', '-json', 'CC', 'CXX', 'AR', 'GOAUTH', 'PKG_CONFIG', 'CGO_CFLAGS'], { env: tr.env({ GOENV: 'off' }) }).stdout);
  const r = runGate({ ...defaults, GOPRIVATE: 'example.invalid', GOFLAGS: '-mod=readonly' });
  assert.equal(r.status, 0, r.stderr);
  assert.ok(tools(r.calls).some((l) => l.startsWith('vet')), `go vet did not run: ${r.calls}`);
});

test('trusted AC-12: the same variables in the user\'s environment are the user\'s and pass', () => {
  const env = { CC: '/usr/bin/cc-of-the-user', CXX: '/usr/bin/cxx-of-the-user', AR: '/usr/bin/ar-of-the-user', PKG_CONFIG: '/usr/bin/pkg-of-the-user', GOAUTH: 'off', CGO_CFLAGS: '-O1', CGO_LDFLAGS_ALLOW: '-Wl,.*' };
  const r = runGate({}, { env });
  assert.equal(r.status, 0, r.stderr);
  assert.ok(tools(r.calls).some((l) => l.startsWith('vet')), `go vet did not run: ${r.calls}`);
});

test('trusted AC-12: a variable set both in the environment and in the GOENV file still names the file\'s', () => {
  const marker = tr.newMarker();
  const r = runGate({ CC: plantedProgram(marker, 'cc') }, { env: { CC: '/usr/bin/cc-of-the-user' } });
  tr.assertNothingRan(marker, 'the planted CC ran');
  assertRefuses(r, ['CC']);
});

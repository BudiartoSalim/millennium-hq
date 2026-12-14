// AC-12 (F1a-2), SR-23 to SR-26: before any Go tool runs, the engine reads
// GOFLAGS from the environment and from `go env -json GOFLAGS`, keeps an
// allowlist, and blocks on anything else naming the flag, where it was set
// and the fix. Observed through `millennium-code-qc gate --tier fast` on a
// changed Go module, with a logging `go` first on PATH that runs the real one.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';

const realGo = c.run('sh', ['-c', 'command -v go']).stdout.trim();

function setup(files = {}) {
  const repo = c.makeRepo({ version: 1, languages: ['go'] }, {
    'go.mod': c.GO_MOD,
    'a.go': 'package svc\n\n// A returns one.\nfunc A() int { return 1 }\n',
    'a_test.go': 'package svc\n\nimport "testing"\n\nfunc TestA(t *testing.T) {\n\tif A() != 1 {\n\t\tt.Fatal("A")\n\t}\n}\n',
    ...files,
  });
  fs.appendFileSync(path.join(repo, 'a.go'), '\n// B returns two.\nfunc B() int { return 2 }\n');
  const bin = c.mkTemp('acc-gobin-');
  const log = path.join(bin, 'go.log');
  c.write(path.join(bin, 'go'), `#!/bin/sh\nprintf '%s\\n' "$*" >> '${log}'\nexec '${realGo}' "$@"\n`, 0o755);
  return { repo, bin, log };
}

function gateWith(s, extraEnv, tier = 'fast') {
  const env = c.isolatedEnv({ PATH: `${s.bin}:${process.env.PATH}`, ...extraEnv });
  fs.rmSync(s.log, { force: true });
  const r = c.gate(s.repo, ['--tier', tier], { env, timeout: 300_000 });
  const calls = fs.existsSync(s.log) ? fs.readFileSync(s.log, 'utf8') : '';
  return { ...r, calls };
}

function buildCalls(calls) {
  return calls.split('\n').filter((l) => /^(vet|test|build|run|install|list|tool)\b/.test(l));
}

const ALLOWED = [
  '-mod=readonly',
  '--mod=readonly',
  '-mod=vendor',
  '-tags=integration',
  '--tags=a,b.c_D9',
  '-trimpath',
  '-trimpath=true',
  '--trimpath=false',
  '-buildvcs=false',
  '-buildvcs=auto',
  '-modcacherw',
  '-count=1',
  '-p=2',
  '-a=false',
  '-timeout=10m',
  '-mod=readonly -tags=x -trimpath',
  '-mod=readonly\t-trimpath',
];

for (const flags of ALLOWED) {
  test(`AC-12 SR-23: GOFLAGS=${JSON.stringify(flags)} is allowed and the gate runs as usual`, () => {
    const s = setup();
    const r = gateWith(s, { GOFLAGS: flags });
    assert.equal(r.status, 0, r.stderr);
    assert.ok(buildCalls(r.calls).some((l) => l.startsWith('vet')), `go vet did not run:\n${r.calls}`);
  });
}

const REFUSED = [
  '-race',
  '--race',
  '-v',
  '-run=TestA',
  '-cover',
  '-toolexec=/bin/true',
  '-vettool=/bin/true',
  '-exec=/bin/true',
  '-overlay=/tmp/o.json',
  '-modfile=/tmp/go.mod',
  '-ldflags=-s',
  '-gcflags=-N',
  '-buildvcs',
  '-buildvcs=true',
  '-o=/tmp/out',
  '-frobnicate',
  'notaflag',
  "'-toolexec=x'",
  '"-trimpath"',
  '---trimpath',
  '-=x',
  '-tags=a\v-toolexec=x',
  '-tags=a;b',
  '-mod=mod',
  '-trimpath -race',
];

for (const flags of REFUSED) {
  test(`AC-12 SR-23 SR-24 SR-26: GOFLAGS=${JSON.stringify(flags)} blocks before go vet or go test runs`, () => {
    const s = setup();
    const r = gateWith(s, { GOFLAGS: flags });
    assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
    assert.match(r.stderr, /GOFLAGS/, 'the finding names GOFLAGS');
    assert.match(r.stderr, /environment/i, 'the finding says the value came from the environment');
    // The fix: unset it, or keep only the allowed rest (GOFLAGS='<kept>').
    assert.match(r.stderr, /unset GOFLAGS|GOFLAGS='[^']*'|GOFLAGS=\S/, 'the finding gives the fix');
    assert.deepEqual(buildCalls(r.calls), [], `a Go build tool ran:\n${r.calls}`);
  });
}

test('AC-12 SR-26: the refused flag is printed escaped, never raw', () => {
  const s = setup();
  const r = gateWith(s, { GOFLAGS: '-toolexec=\x1b]52;c;QUFBQQ==\x07' });
  assert.equal(r.status, 2, r.stderr);
  assert.ok(!r.stderr.includes('\x1b') && !r.stderr.includes('\x07'), `raw control characters in the report: ${JSON.stringify(r.stderr)}`);
  assert.match(r.stderr, /\\x1b|\\u001b|\\033/, 'the escape is shown escaped');
  assert.match(r.stderr, /toolexec/);
});

test('AC-12 SR-23 SR-26: a refused flag set in the GOENV file blocks, naming that file and the go env fix', () => {
  const s = setup();
  const goenv = path.join(c.mkTemp('acc-goenv-'), 'env');
  fs.writeFileSync(goenv, 'GOFLAGS=-race\n');
  const r = gateWith(s, { GOENV: goenv });
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /-race/);
  assert.match(r.stderr, /GOENV|go env/, 'the finding says the value came from the go env file');
  assert.match(r.stderr, /go env -u GOFLAGS|go env -w GOFLAGS=/, 'the finding gives the go env fix');
  assert.deepEqual(buildCalls(r.calls), [], `a Go build tool ran:\n${r.calls}`);
});

test('AC-12: an allowed flag in the GOENV file passes', () => {
  const s = setup();
  const goenv = path.join(c.mkTemp('acc-goenv-'), 'env');
  fs.writeFileSync(goenv, 'GOFLAGS=-mod=readonly -trimpath\n');
  const r = gateWith(s, { GOENV: goenv });
  assert.equal(r.status, 0, r.stderr);
});

for (const flags of ['-w', '-u', '-w=true', '--u']) {
  test(`AC-12 SR-25: GOFLAGS=${JSON.stringify(flags)} cannot make go env write, and blocks`, () => {
    const s = setup();
    const goenv = path.join(c.mkTemp('acc-goenv-'), 'env');
    const before = 'GOFLAGS=-trimpath\nGOPRIVATE=example.invalid\n';
    fs.writeFileSync(goenv, before);
    const r = gateWith(s, { GOENV: goenv, GOFLAGS: flags });
    assert.equal(fs.readFileSync(goenv, 'utf8'), before, 'the GOENV file changed');
    assert.equal(r.status, 2, r.stderr);
    for (const l of r.calls.split('\n').filter((x) => x.startsWith('env'))) {
      assert.match(l, /(^|\s)-json(\s|$)/, `a go env call without -json: ${l}`);
    }
  });
}

test('AC-12 SR-25: the engine reads GOFLAGS through go env -json', () => {
  const s = setup();
  const r = gateWith(s, { GOFLAGS: '-trimpath' });
  assert.equal(r.status, 0, r.stderr);
  const envCalls = r.calls.split('\n').filter((x) => x.startsWith('env'));
  assert.ok(envCalls.some((l) => /-json/.test(l) && /GOFLAGS/.test(l)), `no go env -json ... GOFLAGS call:\n${r.calls}`);
  for (const l of envCalls) assert.match(l, /(^|\s)-json(\s|$)/, `a go env call without -json: ${l}`);
});

for (const flags of ['-mod=mod', '--mod=mod']) {
  test(`AC-12 SR-26: integrity-weakened still fires for GOFLAGS=${flags} on a changed Go module`, () => {
    const s = setup({ 'go.sum': '' });
    fs.appendFileSync(path.join(s.repo, 'go.mod'), '\n// touched\n');
    fs.writeFileSync(path.join(s.repo, 'go.sum'), '\n');
    const r = gateWith(s, { GOFLAGS: flags }, 'full');
    assert.equal(r.status, 2, r.stderr);
    assert.match(r.stderr, /integrity-weakened/, r.stderr);
  });
}

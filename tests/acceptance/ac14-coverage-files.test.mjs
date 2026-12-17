// AC-14 (SEC-2), SR-30 and SR-31: each Go coverage profile is written in a
// directory the engine creates for that run under a private base, read only
// when it is a regular file of bounded size, and removed on every return
// path. Observed through `gate --tier full` with a `go` first on PATH that
// logs its arguments, runs the real go, and can then tamper with the profile.
// go test runs from the GOROOT the pick reports (hook-runs-only-trusted-code.md
// SR-11e), so that go has the pick report a copy of the installed GOROOT whose
// bin/go does the same (c.loggingGo).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';

const A_TEST = 'package domain\n\nimport "testing"\n\nfunc TestA(t *testing.T) {\n\tif A() != 1 {\n\t\tt.Fatal("A")\n\t}\n}\n';

function setup({ failing = false } = {}) {
  const repo = c.makeRepo({ version: 1, languages: ['go'], conventions: ['clean-architecture'] }, {
    'go.mod': c.GO_MOD,
    'internal/domain/a.go': 'package domain\n\n// A returns one.\nfunc A() int { return 1 }\n',
    'internal/domain/a_test.go': A_TEST,
  });
  fs.appendFileSync(path.join(repo, 'internal/domain/a.go'), '\n// B returns two.\nfunc B() int { return 2 }\n');
  const want = failing ? 3 : 2;
  fs.appendFileSync(path.join(repo, 'internal/domain/a_test.go'), `\nfunc TestB(t *testing.T) {\n\tif B() != ${want} {\n\t\tt.Fatal("B")\n\t}\n}\n`);
  return repo;
}

// action: '' (run go), 'error' (go test fails without output), 'fifo',
// 'link', 'big' (tamper with the profile after go wrote it).
function fakeGo(action) {
  const log = path.join(c.mkTemp('acc-log-'), 'go.log');
  const outside = c.mkTemp('acc-outside-');
  const body = (realGo) => `printf '%s\\n' "$*" >> '${log}'
prof=
prev=
for a in "$@"; do
  case "$a" in -coverprofile=*|--coverprofile=*) prof="\${a#*=}" ;; esac
  case "$prev" in -coverprofile|--coverprofile) prof="$a" ;; esac
  prev="$a"
done
if [ "$1" = test ] && [ -n "$prof" ]; then
  printf 'profile %s\\n' "$prof" >> '${log}'
  if [ '${action}' = error ]; then exit 3; fi
  '${realGo}' "$@"; st=$?
  case '${action}' in
    fifo) rm -f "$prof"; mkfifo "$prof" ;;
    link) mv "$prof" '${outside}/real.out'; ln -s '${outside}/real.out' "$prof" ;;
    big) truncate -s 268435457 "$prof" ;;
  esac
  exit $st
fi
exec '${realGo}' "$@"
`;
  return { bin: c.loggingGo({ body }).bin, log };
}

function runGate(repo, action, envExtra = {}) {
  const g = fakeGo(action);
  const env = c.isolatedEnv({ PATH: `${g.bin}:${process.env.PATH}`, ...envExtra });
  const t0 = Date.now();
  const r = c.gate(repo, ['--tier', 'full'], { env, timeout: action === '' || action === 'error' ? 300_000 : 60_000 });
  const ms = Date.now() - t0;
  const log = fs.existsSync(g.log) ? fs.readFileSync(g.log, 'utf8') : '';
  const prof = (log.match(/^profile (.+)$/m) ?? [])[1];
  return { ...r, ms, env, log, prof };
}

function within(child, parent) {
  const rel = path.relative(parent, child);
  return rel !== '' && !rel.startsWith('..') && !path.isAbsolute(rel);
}

function assertPrivateRunDir(r, base) {
  assert.ok(r.prof, `go test got no coverage profile:\n${r.log}`);
  const dir = path.dirname(r.prof);
  assert.ok(within(dir, base), `the profile ${r.prof} is not in a directory of its own under ${base}`);
  assert.equal(fs.existsSync(dir), false, `the run's directory ${dir} was left behind`);
}

test('AC-14 SR-30: after a passing run the profile was in a per-run directory under CLAUDE_PLUGIN_DATA, now removed', () => {
  const repo = setup();
  const r = runGate(repo, '');
  assert.equal(r.status, 0, r.stderr);
  assertPrivateRunDir(r, r.env.CLAUDE_PLUGIN_DATA);
});

test('AC-14 SR-30: after a failing test run the per-run directory is removed', () => {
  const repo = setup({ failing: true });
  const r = runGate(repo, '');
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /tests-failed/);
  assertPrivateRunDir(r, r.env.CLAUDE_PLUGIN_DATA);
});

test('AC-14 SR-30: after go test errors out the per-run directory is removed', () => {
  const repo = setup();
  const r = runGate(repo, 'error');
  assert.equal(r.status, 2, r.stderr);
  assertPrivateRunDir(r, r.env.CLAUDE_PLUGIN_DATA);
});

test('AC-14 SR-30: without CLAUDE_PLUGIN_DATA the base is the user cache directory when it is writable', () => {
  const repo = setup();
  const cache = c.mkTemp('acc-usercache-');
  const r = runGate(repo, '', { CLAUDE_PLUGIN_DATA: undefined, XDG_CACHE_HOME: cache });
  assert.equal(r.status, 0, r.stderr);
  assertPrivateRunDir(r, cache);
});

for (const [action, label] of [['fifo', 'a FIFO'], ['link', 'a symlink to a real profile'], ['big', 'a file over 256 MiB']]) {
  test(`AC-14 SR-31: a coverage profile replaced by ${label} blocks the gate without hanging`, () => {
    const repo = setup();
    const r = runGate(repo, action);
    assert.equal(r.timedOut, false, 'the gate hung');
    assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
    assert.ok(r.prof, r.log);
    assert.equal(fs.existsSync(path.dirname(r.prof)), false, 'the run\'s directory was left behind');
  });
}

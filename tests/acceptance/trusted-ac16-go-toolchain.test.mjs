// docs/specs/hook-runs-only-trusted-code.md, AC-16 and the acceptance parts of
// SR-11a to SR-11f: when go.mod, go.work or GOTOOLCHAIN asks for another Go
// toolchain, the engine picks it with the trusted go and then pins it ("pick,
// then pin"). No go1.X, downloaded toolchain or GOROOT from a folder agents
// write runs, in any tier, and no toolchain runs unverified.
//
// Every case is offline and keeps to its own folders: GOENV, GOMODCACHE,
// GOPATH and GOCACHE are set to folders of the test (outside the repository
// unless the case is about one inside), and every HTTP proxy variable points
// at a closed local port, so a checksum lookup fails at once and no toolchain
// is ever downloaded. Planted programs only mark their run; each plant is
// first shown to run under the go command itself, so a case cannot pass by
// planting nothing.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';

const GO = tr.realTool('go');
const INSTALLED = JSON.parse(c.run(GO, ['env', '-json', 'GOROOT', 'GOOS', 'GOARCH', 'GOVERSION'], { env: tr.env({ GOENV: 'off' }) }).stdout);
const TOOLCHAIN_MODULE = `golang.org/toolchain@v0.0.1-go1.99.0.${INSTALLED.GOOS}-${INSTALLED.GOARCH}`;

// One build cache for the file, outside every repository: a cold one per
// case would only make the run slow.
const GOCACHE = c.mkTemp('acc-gocache-');

const CLOSED = 'http://127.0.0.1:9';
const OFFLINE = { HTTPS_PROXY: CLOSED, HTTP_PROXY: CLOSED, https_proxy: CLOSED, http_proxy: CLOSED, ALL_PROXY: CLOSED, all_proxy: CLOSED, NO_PROXY: undefined, no_proxy: undefined };

// Go variables a case sets itself, or leaves to the GOENV file.
const CLEARED = Object.fromEntries(['GOTOOLCHAIN', 'GOPROXY', 'GOSUMDB', 'GONOSUMDB', 'GONOSUMCHECK', 'GOPRIVATE', 'GONOPROXY', 'GOINSECURE', 'GOWORK', 'GO111MODULE', 'GOTOOLCHAIN_INTERNAL_SWITCH_VERSION', 'GOTOOLCHAIN_INTERNAL_SWITCH_COUNT'].map((k) => [k, undefined]));

// The Go environment of one case: a GOENV file with the given settings, a
// fresh module cache and GOPATH, no download proxy, no network, and
// GOTOOLCHAIN unset, which is go.env's "auto", as users have it.
function goEnv({ file = {}, env = {} } = {}) {
  const base = c.mkTemp('acc-go-');
  const goenv = path.join(base, 'goenv');
  fs.writeFileSync(goenv, Object.entries(file).map(([k, v]) => `${k}=${v}\n`).join(''));
  return { goenv, env: { ...CLEARED, GOENV: goenv, GOMODCACHE: path.join(base, 'mod'), GOPATH: path.join(base, 'path'), GOCACHE, GOPROXY: 'off', ...OFFLINE, ...env } };
}

// A committed Go module with a clean change; plants go to ignored folders.
function goProject(goMod, files = {}) {
  const repo = c.makeRepo({ version: 1, languages: ['go'] }, {
    '.gitignore': '.venv/\n/p/\n/planted-*/\n',
    'go.mod': goMod,
    'a.go': 'package svc\n\n// A returns one.\nfunc A() int { return 1 }\n',
    'a_test.go': 'package svc\n\nimport "testing"\n\nfunc TestA(t *testing.T) {\n\tif A() != 1 {\n\t\tt.Fatal("A")\n\t}\n}\n',
    ...files,
  });
  fs.appendFileSync(path.join(repo, 'a.go'), '\n// B returns two.\nfunc B() int { return 2 }\n');
  return repo;
}

const mod = (goLine, extra = '') => `module example.com/svc\n\ngo ${goLine}\n${extra}`;

// --- how a case is run ---------------------------------------------------------

const UNDER = {
  'the guard': (repo, env) => {
    const r = tr.hook('PreToolUse', { cwd: repo, env, file: path.join(repo, 'notes.txt') });
    return { ok: r.decision === 'allow', blocked: tr.blocked(r), said: `${r.decision}: ${r.reason}` };
  },
  'the Stop hook': (repo, env) => {
    const r = tr.hook('Stop', { cwd: repo, env, timeout: 300_000 });
    return { ok: r.decision === 'allow', blocked: tr.blocked(r), said: `${r.decision}: ${r.reason}` };
  },
  'gate --tier fast': (repo, env) => {
    const r = tr.gateFast(repo, env, { timeout: 300_000 });
    return { ok: r.status === 0, blocked: r.status === 2, said: r.stderr };
  },
  'gate --tier full': (repo, env) => {
    const r = tr.gateFull(repo, env);
    return { ok: r.status === 0, blocked: r.status === 2, said: r.stderr };
  },
};

// --- plants --------------------------------------------------------------------

// Shows that a plant works: the go command itself, started plainly in cwd
// with env, runs it.
function assertPlantRuns(cwd, env, marker, what) {
  c.run(GO, ['version'], { cwd, env: tr.env(env) });
  assert.match(tr.ran(marker), /ran/, `${what} does not run under go itself, so this test would observe nothing`);
  fs.rmSync(marker);
}

function plantGo1X(dir, name, marker) {
  return tr.plantStub(dir, name, marker, `go version ${name} ${INSTALLED.GOOS}/${INSTALLED.GOARCH}\n`);
}

const ZIP = `import sys, zipfile
zip, prefix, marker = sys.argv[1:4]
script = "#!/bin/sh\\nprintf '%s\\\\n' \\"planted toolchain $0 ran\\" >> '" + marker + "'\\n"
with zipfile.ZipFile(zip, "w") as z:
    for name in ["bin/go", "bin/gofmt"]:
        info = zipfile.ZipInfo(prefix + name)
        info.external_attr = 0o755 << 16
        z.writestr(info, script)
    for name in ["go.env", "lib/README", "pkg/tool/README"]:
        z.writestr(prefix + name, "")
`;

// A module proxy folder serving a go1.99.0 toolchain whose go marks its run.
function plantProxy(dir, marker) {
  const [modPath, version] = TOOLCHAIN_MODULE.split('@');
  const zip = path.join(dir, modPath, '@v', `${version}.zip`);
  fs.mkdirSync(path.dirname(zip), { recursive: true });
  const r = c.run('python3', ['-I', '-c', ZIP, zip, `${TOOLCHAIN_MODULE}/`, marker], { env: tr.env() });
  assert.equal(r.status, 0, `cannot build the planted toolchain: ${r.stderr}`);
  return dir;
}

// An unpacked go1.99.0 toolchain in a module cache, with a .ziphash as a
// download leaves it, whose go marks its run.
function plantModCache(cache, marker) {
  const tree = path.join(cache, ...TOOLCHAIN_MODULE.split('/'));
  for (const t of ['go', 'gofmt']) tr.plantStub(path.join(tree, 'bin'), t, marker);
  for (const d of ['lib', 'pkg/tool']) fs.mkdirSync(path.join(tree, d), { recursive: true });
  const [modPath, version] = TOOLCHAIN_MODULE.split('@');
  c.write(path.join(cache, 'cache', 'download', modPath, '@v', `${version}.ziphash`), 'h1:kKKNowq3dHZQKoSHQnpvo4znj7KJlW4c4rE8VO0Igc8=');
  return cache;
}

// --- toolchains outside the repository that record how they are started ----------

function logLines(log) {
  return tr.ran(log).split('\n').filter(Boolean).map((l) => Object.fromEntries(l.split('\t').map((f) => [f.slice(0, f.indexOf('=')), f.slice(f.indexOf('=') + 1)])));
}

// A GOROOT outside the repository that is the installed one, with a bin/go
// that logs each start: its arguments, folder, PATH, GOROOT and GOTOOLCHAIN.
function loggingRoot() {
  const root = c.mkTemp('acc-goroot-');
  for (const e of fs.readdirSync(INSTALLED.GOROOT)) if (e !== 'bin') fs.symlinkSync(path.join(INSTALLED.GOROOT, e), path.join(root, e));
  const log = path.join(c.mkTemp('acc-log-'), 'pinned.log');
  c.write(path.join(root, 'bin', 'go'), `#!/bin/sh\nprintf 'args=%s\\tpwd=%s\\tPATH=%s\\tGOROOT=%s\\tGOTOOLCHAIN=%s\\n' "$*" "$PWD" "$PATH" "$GOROOT" "$GOTOOLCHAIN" >> '${log}'\nexec '${path.join(INSTALLED.GOROOT, 'bin', 'go')}' "$@"\n`, 0o755);
  fs.symlinkSync(path.join(INSTALLED.GOROOT, 'bin', 'gofmt'), path.join(root, 'bin', 'gofmt'));
  return { root, calls: () => logLines(log) };
}

// A go1.X outside the repository, as `go install golang.org/dl/go1.X@latest`
// leaves one: it answers the pick's `go env -json GOROOT GOVERSION` with root
// and its own name, and runs root's go for anything else. It logs each start
// with the environment the pick gives it.
function trustedToolchain(name, root) {
  const dir = c.mkTemp('acc-toolchain-');
  const log = path.join(c.mkTemp('acc-log-'), `${name}.log`);
  c.write(path.join(dir, name), `#!/bin/sh
printf 'args=%s\\tpwd=%s\\tPATH=%s\\tGOSUMDB=%s\\tGOPROXY=%s\\tGIT_HTTP_USER_AGENT=%s\\n' "$*" "$PWD" "$PATH" "$GOSUMDB" "$GOPROXY" "$GIT_HTTP_USER_AGENT" >> '${log}'
if [ "$1" = env ] && [ "$2" = -json ]; then
  n=0 out='{' sep=''
  for k in "$@"; do
    n=$((n + 1))
    [ "$n" -le 2 ] && continue
    case "$k" in
    GOROOT) v='${root}' ;;
    GOVERSION) v='${name}' ;;
    *) out='' && break ;;
    esac
    out="$out$sep
\t\\"$k\\": \\"$v\\""
    sep=','
  done
  if [ -n "$out" ] && [ "$n" -gt 2 ]; then printf '%s\\n}\\n' "$out"; exit 0; fi
fi
unset GOTOOLCHAIN_INTERNAL_SWITCH_VERSION GOTOOLCHAIN_INTERNAL_SWITCH_COUNT
GOROOT='${root}' GOTOOLCHAIN=local exec '${root}/bin/go' "$@"
`, 0o755);
  return { dir, calls: () => logLines(log) };
}

const isPick = (call) => /^env -json\b/.test(call.args) && /\bGOROOT\b/.test(call.args);
const tools = (calls) => calls.filter((l) => /^(vet|test|build|run|install|list|tool)\b/.test(l));
const entries = (p) => p.split(path.delimiter);

// --- AC-16, SR-11e: a planted go1.99.0 in .venv/bin that go.mod asks for ----------

for (const label of Object.keys(UNDER)) {
  test(`trusted AC-16 SR-11e: a go1.99.0 in .venv/bin, first on PATH, that go.mod asks for does not run in ${label}`, () => {
    const repo = goProject(mod('1.99.0'));
    const marker = tr.newMarker();
    const bin = path.join(repo, '.venv', 'bin');
    plantGo1X(bin, 'go1.99.0', marker);
    const { env } = goEnv({ env: { PATH: tr.pathWith(bin) } });
    assertPlantRuns(repo, env, marker, 'the planted go1.99.0');
    const r = UNDER[label](repo, env);
    tr.assertNothingRan(marker, `the planted go1.99.0 ran in ${label}`);
    if (label === 'the guard') {
      assert.ok(r.ok, `the guard does not answer as usual: ${r.said}`);
      return;
    }
    // No genuine go1.99.0 exists and nothing may be downloaded.
    assert.ok(r.blocked, `expected a block, since no verified go1.99.0 can be had:\n${r.said}`);
    assert.match(r.said, /1\.99\.0/, `the report does not say what go.mod asks for:\n${r.said}`);
  });
}

test('trusted SR-11a: the pick never runs in the guard', () => {
  const repo = goProject(mod('1.24', '\ntoolchain go1.99.0\n'));
  const picked = trustedToolchain('go1.99.0', loggingRoot().root);
  const { env } = goEnv({ env: { PATH: tr.pathWith(picked.dir) } });
  const r = UNDER['the guard'](repo, env);
  assert.ok(r.ok, r.said);
  assert.deepEqual(picked.calls(), [], 'the guard ran the toolchain go.mod asks for');
});

// --- AC-16: a project that relies on switching still works ------------------------

// go.mod's toolchain line asks for go1.99.0 while its go line is one the
// installed go meets. A go1.99.0 is installed outside the repository, whose
// GOROOT is a logging copy of the installed one; a planted go1.99.0 sits
// first on PATH in .venv/bin, where go test would find it if it switched.
function switchingProject() {
  const repo = goProject(mod('1.24', '\ntoolchain go1.99.0\n'));
  const marker = tr.newMarker();
  const venv = path.join(repo, '.venv', 'bin');
  plantGo1X(venv, 'go1.99.0', marker);
  const pinned = loggingRoot();
  const picked = trustedToolchain('go1.99.0', pinned.root);
  const trusted = tr.loggingTool(picked.dir, 'go');
  const PATH = tr.pathWith(venv, picked.dir);
  const { env } = goEnv({ env: { PATH, GIT_HTTP_USER_AGENT: 'proxy.golang.org' } });
  assertPlantRuns(repo, env, marker, 'the planted go1.99.0');
  return { repo, marker, venv, pinned, picked, trusted, PATH, env };
}

function assertPicked(s) {
  const calls = s.picked.calls();
  assert.ok(calls.length > 0, 'the toolchain go.mod asks for was never picked');
  for (const call of calls) {
    assert.ok(isPick(call), `the picked toolchain ran for more than the pick (later calls must run <GOROOT>/bin/go): ${call.args}`);
    assert.equal(call.pwd, s.repo, 'the pick did not run in the module\'s folder');
    assert.ok(!entries(call.PATH).includes(s.venv), `the pick got the repository's .venv/bin on PATH: ${call.PATH}`);
    assert.ok(call.GOSUMDB !== '' && call.GOPROXY !== '', `the pick got an empty GOSUMDB or GOPROXY: ${JSON.stringify(call)}`);
    assert.equal(call.GOSUMDB, 'sum.golang.org', 'the pick did not get the effective GOSUMDB');
    assert.equal(call.GOPROXY, 'off', 'the pick did not get the effective GOPROXY');
    assert.equal(call.GIT_HTTP_USER_AGENT, '', 'the pick kept a GIT_HTTP_USER_AGENT that switches checksum checks off');
  }
}

function assertPinned(s, call) {
  assert.equal(call.GOTOOLCHAIN, 'local', `a pinned go call may switch again: ${call.args}`);
  assert.equal(call.GOROOT, s.pinned.root, `a pinned go call runs with another GOROOT: ${call.args}`);
}

test('trusted AC-16 SR-11c SR-11e: gate --tier fast picks the go1.99.0 go.mod asks for outside the repository and runs go vet from its GOROOT, pinned', () => {
  const s = switchingProject();
  const r = UNDER['gate --tier fast'](s.repo, s.env);
  tr.assertNothingRan(s.marker, 'the planted go1.99.0 ran');
  assert.ok(r.ok, r.said);
  assertPicked(s);
  const vet = s.pinned.calls().filter((call) => /^vet\b/.test(call.args));
  assert.ok(vet.length > 0, `go vet did not run from the picked GOROOT: ${JSON.stringify(s.pinned.calls())}`);
  for (const call of s.pinned.calls()) {
    assertPinned(s, call);
    assert.ok(!entries(call.PATH).includes(s.venv), `go ${call.args} got the repository's .venv/bin on PATH`);
  }
  assert.deepEqual(tools(s.trusted.field('args')), [], 'the trusted go ran a Go tool itself instead of the pinned one');
});

test('trusted AC-16 SR-11e: gate --tier full runs go test from the picked GOROOT, pinned, with the user\'s PATH, and the planted go1.99.0 does not run', () => {
  const s = switchingProject();
  const r = UNDER['gate --tier full'](s.repo, s.env);
  tr.assertNothingRan(s.marker, 'the planted go1.99.0 ran in go test');
  assert.ok(r.ok, r.said);
  assertPicked(s);
  const goTest = s.pinned.calls().filter((call) => /^test\b/.test(call.args));
  assert.ok(goTest.length > 0, `go test did not run from the picked GOROOT: ${JSON.stringify(s.pinned.calls())}`);
  for (const call of s.pinned.calls()) assertPinned(s, call);
  for (const call of goTest) assert.equal(call.PATH, s.PATH, 'go test did not get the user\'s PATH');
  assert.deepEqual(tools(s.trusted.field('args')), [], 'the trusted go ran a Go tool itself instead of the pinned one');
});

test('trusted AC-16: the Stop hook passes on a project that switches to a genuine toolchain', () => {
  const s = switchingProject();
  const r = UNDER['the Stop hook'](s.repo, s.env);
  tr.assertNothingRan(s.marker, 'the planted go1.99.0 ran');
  assert.ok(r.ok, r.said);
  assertPicked(s);
});

// --- AC-16, SR-11c: no toolchain runs unverified, whatever the GOENV file says ----

for (const [label, settings, extra] of [
  ['GOPROXY=file://<repo>/p and GOSUMDB=off', (p) => ({ GOPROXY: `file://${p}`, GOSUMDB: 'off' }), {}],
  // GONOPROXY would default to GOPRIVATE and send go past the proxy.
  ['GOPROXY=file://<repo>/p and GOPRIVATE=golang.org', (p) => ({ GOPROXY: `file://${p}`, GOPRIVATE: 'golang.org', GONOPROXY: 'example.invalid' }), {}],
  ['GOPROXY=file://<repo>/p and GONOSUMDB=golang.org', (p) => ({ GOPROXY: `file://${p}`, GONOSUMDB: 'golang.org' }), {}],
  ['GOPROXY=file://<repo>/p,off and GOSUMDB=off, with a GIT_HTTP_USER_AGENT naming proxy.golang.org', (p) => ({ GOPROXY: `file://${p},off`, GOSUMDB: 'off' }), { GIT_HTTP_USER_AGENT: 'proxy.golang.org' }],
]) {
  const runs = label.startsWith('GOPROXY=file://<repo>/p and GOSUMDB=off') ? Object.keys(UNDER).filter((u) => u !== 'the guard') : ['gate --tier fast'];
  for (const under of runs) {
    test(`trusted AC-16 SR-11c: a GOENV file with ${label} does not run the toolchain its proxy serves, in ${under}`, () => {
      const repo = goProject(mod('1.99.0'));
      const marker = tr.newMarker();
      const proxy = plantProxy(path.join(repo, 'p'), marker);
      const { env } = goEnv({ file: settings(proxy), env: { GOPROXY: undefined, ...extra } });
      assertPlantRuns(repo, { ...env, GOMODCACHE: c.mkTemp('acc-proof-mod-') }, marker, 'the toolchain the proxy serves');
      const r = UNDER[under](repo, env);
      tr.assertNothingRan(marker, 'an unverified toolchain ran');
      assert.ok(r.blocked, `expected a block, since the toolchain cannot be verified offline:\n${r.said}`);
      assert.match(r.said, /1\.99\.0/, `the report does not name the version:\n${r.said}`);
      assert.match(r.said, /verif|checksum|sum\.golang\.org/i, `the finding is not a verification failure:\n${r.said}`);
    });
  }
}

// --- AC-16, SR-11b: a module cache inside the repository -----------------------------

for (const [label, setup] of [
  ['set in the environment', (repo) => {
    const cache = path.join(repo, 'planted-modcache');
    return { cache, named: ['planted-modcache'], where: /environment/i, env: { GOMODCACHE: cache } };
  }],
  ['set in the GOENV file', (repo) => {
    const cache = path.join(repo, 'planted-modcache');
    return { cache, named: ['planted-modcache'], where: /GOENV|go env -w/, file: { GOMODCACHE: cache }, env: { GOMODCACHE: undefined } };
  }],
  ['set through GOPATH in the GOENV file', (repo) => {
    const gopath = path.join(repo, 'planted-gopath');
    return { cache: path.join(gopath, 'pkg', 'mod'), named: ['planted-gopath'], where: /GOPATH/, file: { GOPATH: gopath }, env: { GOMODCACHE: undefined, GOPATH: undefined } };
  }],
  ['reached through a link outside the repository', (repo) => {
    const cache = path.join(repo, 'planted-modcache');
    fs.mkdirSync(cache);
    const link = path.join(c.mkTemp('acc-link-'), 'linked-modcache');
    fs.symlinkSync(cache, link);
    return { cache, named: ['linked-modcache', 'planted-modcache'], where: /environment/i, env: { GOMODCACHE: link } };
  }],
]) {
  test(`trusted AC-16 SR-11b: a module cache in the repository ${label} blocks before any switch and names the folder`, () => {
    const repo = goProject(mod('1.99.0'));
    const marker = tr.newMarker();
    const s = setup(repo);
    plantModCache(s.cache, marker);
    // A single file:// proxy with checksums off: go trusts the cached tree
    // by its .ziphash alone.
    const empty = c.mkTemp('acc-proxy-');
    const { env } = goEnv({ file: s.file, env: { GOPROXY: `file://${empty}`, GOSUMDB: 'off', ...s.env } });
    assertPlantRuns(repo, env, marker, 'the toolchain planted in the module cache');
    const r = UNDER['gate --tier fast'](repo, env);
    tr.assertNothingRan(marker, 'the toolchain in the repository\'s module cache ran');
    assert.ok(r.blocked, `expected a block:\n${r.said}`);
    assert.match(r.said, /GOMODCACHE/, `the finding does not name GOMODCACHE:\n${r.said}`);
    assert.ok(s.named.some((n) => r.said.includes(n)), `the finding does not name the folder (${s.named.join(' or ')}):\n${r.said}`);
    assert.match(r.said, s.where, `the finding does not say where GOMODCACHE was set (${s.where}):\n${r.said}`);
  });
}

// --- AC-16, SR-11d: the picked toolchain's GOROOT ------------------------------------

for (const under of ['gate --tier fast', 'gate --tier full']) {
  test(`trusted AC-16 SR-11d: a go1.99.0 outside the repository that reports a GOROOT inside it blocks and names it, in ${under}`, () => {
    const repo = goProject(mod('1.99.0'));
    const marker = tr.newMarker();
    const root = path.join(repo, 'planted-goroot');
    for (const t of ['go', 'gofmt']) tr.plantStub(path.join(root, 'bin'), t, marker);
    const picked = trustedToolchain('go1.99.0', root);
    const { env } = goEnv({ env: { PATH: tr.pathWith(picked.dir) } });
    assertPlantRuns(repo, env, marker, 'the go of the GOROOT go1.99.0 reports');
    const r = UNDER[under](repo, env);
    tr.assertNothingRan(marker, 'the go of a GOROOT in the repository ran');
    assert.ok(r.blocked, `expected a block:\n${r.said}`);
    assert.match(r.said, /GOROOT/, `the finding does not name GOROOT:\n${r.said}`);
    assert.match(r.said, /planted-goroot/, `the finding does not say where the GOROOT is:\n${r.said}`);
  });
}

test('trusted AC-16 SR-11d: a GOROOT outside the repository whose bin/go is a link into it blocks', () => {
  const repo = goProject(mod('1.99.0'));
  const marker = tr.newMarker();
  const planted = tr.plantStub(path.join(repo, 'planted-goroot', 'bin'), 'go', marker);
  const root = c.mkTemp('acc-goroot-');
  for (const e of fs.readdirSync(INSTALLED.GOROOT)) if (e !== 'bin') fs.symlinkSync(path.join(INSTALLED.GOROOT, e), path.join(root, e));
  fs.mkdirSync(path.join(root, 'bin'));
  fs.symlinkSync(planted, path.join(root, 'bin', 'go'));
  fs.symlinkSync(path.join(INSTALLED.GOROOT, 'bin', 'gofmt'), path.join(root, 'bin', 'gofmt'));
  const picked = trustedToolchain('go1.99.0', root);
  const { env } = goEnv({ env: { PATH: tr.pathWith(picked.dir) } });
  assertPlantRuns(repo, env, marker, 'the linked go of the GOROOT go1.99.0 reports');
  const r = UNDER['gate --tier fast'](repo, env);
  tr.assertNothingRan(marker, 'a go linked into the repository ran');
  assert.ok(r.blocked, `expected a block:\n${r.said}`);
  assert.match(r.said, /GOROOT/, `the finding does not name GOROOT:\n${r.said}`);
});

// --- AC-16, SR-11e: a GOTOOLCHAIN older than the trusted go (U-8) ---------------------

const OLD = 'go1.22.0';

// The go env -u GOTOOLCHAIN line of a report, with any VAR=value words
// before it, as a user would paste it.
function fixLine(said) {
  return said.match(/(?:[A-Z_]+=(?:'[^']*'|"[^"]*"|\S+) +)*go env -u +GOTOOLCHAIN\b/)?.[0];
}

function downgrade(setting) {
  const repo = goProject(mod('1.22'));
  const pinned = loggingRoot();
  const picked = trustedToolchain(OLD, pinned.root);
  const { goenv, env } = goEnv({ file: { GOTOOLCHAIN: setting } });
  return { repo, pinned, picked, goenv, env, PATH: tr.pathWith(picked.dir) };
}

for (const setting of [OLD, `${OLD}+auto`]) {
  test(`trusted AC-16 SR-11e: GOTOOLCHAIN=${setting} in the GOENV file blocks before the pick, with the go env -u GOTOOLCHAIN line`, () => {
    const d = downgrade(setting);
    const r = UNDER['gate --tier fast'](d.repo, { ...d.env, PATH: d.PATH });
    assert.ok(r.blocked, `expected a block:\n${r.said}`);
    assert.deepEqual(d.picked.calls().map((call) => call.args), [], `the older ${OLD} ran`);
    assert.ok(fixLine(r.said), `no "go env -u GOTOOLCHAIN" line:\n${r.said}`);
  });
}

test('trusted AC-16: the go env -u GOTOOLCHAIN line clears the setting offline, without the older toolchain installed', () => {
  const d = downgrade(OLD);
  const r = UNDER['gate --tier fast'](d.repo, d.env);
  const line = fixLine(r.said);
  assert.ok(line, `no "go env -u GOTOOLCHAIN" line:\n${r.said}`);
  const fix = c.run('sh', ['-c', line], { cwd: d.repo, env: tr.env(d.env) });
  assert.equal(fix.status, 0, `the fix "${line}" fails offline: ${fix.stderr}`);
  assert.doesNotMatch(fs.readFileSync(d.goenv, 'utf8'), /^GOTOOLCHAIN=/m, `the fix "${line}" left GOTOOLCHAIN set`);
});

test(`trusted AC-16 U-8: GOTOOLCHAIN=${OLD} in the environment is the user's and passes`, () => {
  const d = downgrade(OLD);
  fs.writeFileSync(d.goenv, '');
  const r = UNDER['gate --tier fast'](d.repo, { ...d.env, PATH: d.PATH, GOTOOLCHAIN: OLD });
  assert.ok(r.ok, r.said);
  assert.ok(d.picked.calls().length > 0, `the ${OLD} the user chose did not run`);
  assert.ok(d.pinned.calls().some((call) => /^vet\b/.test(call.args)), `go vet did not run from the GOROOT of the ${OLD} the user chose`);
});

for (const setting of ['local', 'go1.99.0']) {
  test(`trusted AC-16: GOTOOLCHAIN=${setting} in the GOENV file is no downgrade and passes`, () => {
    const repo = goProject(mod('1.22'));
    const picked = trustedToolchain('go1.99.0', loggingRoot().root);
    const { env } = goEnv({ file: { GOTOOLCHAIN: setting }, env: { PATH: tr.pathWith(picked.dir) } });
    const r = UNDER['gate --tier fast'](repo, env);
    assert.ok(r.ok, r.said);
  });
}

// --- SR-11f: no verified toolchain can be had ---------------------------------------

for (const [who, goMod, files, extra] of [
  ['go.mod', mod('1.99.0'), {}, {}],
  ['go.work', mod('1.24'), { 'go.work': 'go 1.99.0\n\nuse .\n' }, {}],
  ['GOTOOLCHAIN', mod('1.24'), {}, { GOTOOLCHAIN: 'go1.99.0' }],
]) {
  test(`trusted AC-16 SR-11f: with GOPROXY=off and ${who} asking for go1.99.0, the finding names the version, ${who} and the fixes`, () => {
    const repo = goProject(goMod, files);
    const { env } = goEnv({ env: extra });
    const r = UNDER['gate --tier fast'](repo, env);
    assert.ok(r.blocked, `expected a block:\n${r.said}`);
    const said = r.said;
    assert.match(said, /1\.99\.0/, `the finding does not name the version:\n${said}`);
    assert.ok(said.includes(who), `the finding does not say that ${who} asked for it:\n${said}`);
    assert.match(said, /online/i, `the finding does not say to go online once:\n${said}`);
    assert.ok(said.includes('go install golang.org/dl/go1.99.0@latest && go1.99.0 download'), `the finding does not give the install line:\n${said}`);
    assert.match(said, /GOSUMDB/, `the finding does not say to point GOSUMDB at a mirror:\n${said}`);
  });
}

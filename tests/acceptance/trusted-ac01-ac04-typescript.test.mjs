// docs/specs/hook-runs-only-trusted-code.md, AC-1 to AC-4, SR-4, SR-5 and SR-12:
// the engine runs only its own copy of a genuine, listed TypeScript release.
// Observed through `gate --tier fast`, `gate --tier full` and the Stop hook
// on throwaway projects, with a `node` outside the repository that records
// which modules each process loaded, and packages whose files leave a marker
// when they run.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';

const NEWEST_LISTED = '6.0.3';

// Every stable release from 4.0 to 6.0 on the npm registry (2026-12-14): 37
// of 4.x, 24 of 5.x and 2 of 6.x, as E-3 of the decisions counts them.
const LISTED = `
4.0.2 4.0.3 4.0.5 4.0.6 4.0.7 4.0.8 4.1.2 4.1.3 4.1.4 4.1.5 4.1.6 4.2.2 4.2.3 4.2.4
4.3.2 4.3.3 4.3.4 4.3.5 4.4.2 4.4.3 4.4.4 4.5.2 4.5.3 4.5.4 4.5.5 4.6.2 4.6.3 4.6.4
4.7.2 4.7.3 4.7.4 4.8.2 4.8.3 4.8.4 4.9.3 4.9.4 4.9.5
5.0.2 5.0.3 5.0.4 5.1.3 5.1.5 5.1.6 5.2.2 5.3.2 5.3.3 5.4.2 5.4.3 5.4.4 5.4.5
5.5.2 5.5.3 5.5.4 5.6.2 5.6.3 5.7.2 5.7.3 5.8.2 5.8.3 5.9.2 5.9.3
6.0.2 6.0.3`.trim().split(/\s+/);

const QUOTED = (v) => new RegExp(`["'\`]${v.replace(/[.+]/g, '\\$&')}["'\`]`);

function assertPasses(r) {
  assert.equal(r.status, 0, `expected a pass:\n${r.stderr}`);
}

// AC-1: the finding names the package folder, the claimed version, quoted,
// and the fix.
function assertRefusesPackage(r, repo, version) {
  assert.equal(r.timedOut, false, 'the gate hung');
  assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
  const said = tr.findings(r.stderr).filter((l) => l.includes('node_modules/typescript') && QUOTED(version).test(l) && /npm ci/.test(l));
  assert.ok(said.length > 0, `no finding names the package folder, the version "${version}" in quotes and npm ci:\n${r.stderr}`);
}

// --- AC-1: only genuine files run --------------------------------------------

test('trusted AC-1: a genuine listed release passes in the fast tier, the full tier and the Stop hook', (t) => {
  const repo = tr.tsProject(t);
  tr.installGenuine(repo);
  assertPasses(tr.gateFast(repo));
  // Without a test recipe the full tier has no suite to run here; every
  // finding it may have is about that, none about the compiler.
  const full = tr.gateFull(repo);
  assert.deepEqual(tr.findings(full.stderr).filter((l) => !/\[tests\//.test(l)), [], full.stderr);
  const stop = tr.hook('Stop', { cwd: repo });
  assert.equal(stop.decision, 'allow', stop.reason);
});

for (const [label, rel] of [['the compiler API', 'lib/typescript.js'], ['the compiler', 'lib/_tsc.js'], ['the tsc launcher', 'lib/tsc.js']]) {
  test(`trusted AC-1: ${label} (${rel}) with code added blocks, and the code never runs`, (t) => {
    const repo = tr.tsProject(t);
    const { dir, version } = tr.installGenuine(repo);
    const marker = tr.newMarker();
    const file = path.join(dir, rel);
    fs.writeFileSync(file, tr.plantedModule(marker, rel).split('\n')[0] + '\n' + fs.readFileSync(file, 'utf8'));
    const r = tr.gateFast(repo);
    tr.assertNothingRan(marker, `the engine ran a changed ${rel}`);
    assertRefusesPackage(r, repo, version);
  });
}

test('trusted AC-1: one changed byte of the same size blocks', (t) => {
  const repo = tr.tsProject(t);
  const { dir, version } = tr.installGenuine(repo);
  const file = path.join(dir, 'lib', '_tsc.js');
  const bytes = fs.readFileSync(file);
  const at = bytes.indexOf('/*! *');
  assert.notEqual(at, -1, 'the fixture has no licence comment to change');
  bytes[at + 5] = 0x78;
  fs.writeFileSync(file, bytes);
  assertRefusesPackage(tr.gateFast(repo), repo, version);
});

test('trusted AC-1: a changed library declaration blocks, so it cannot hide a type error', (t) => {
  const repo = tr.tsProject(t);
  const { dir, version } = tr.installGenuine(repo);
  fs.appendFileSync(path.join(dir, 'lib', 'lib.es5.d.ts'), '\ninterface Number { planted: string }\n');
  fs.appendFileSync(path.join(repo, 'src/a.ts'), '\nexport const s: string = (1).planted;\n');
  assertRefusesPackage(tr.gateFast(repo), repo, version);
});

for (const rel of ['lib/_tsc.js', 'lib/typescript.js', 'lib/lib.es5.d.ts']) {
  test(`trusted AC-1: a missing ${rel} blocks`, (t) => {
    const repo = tr.tsProject(t);
    const { dir, version } = tr.installGenuine(repo);
    fs.rmSync(path.join(dir, rel));
    assertRefusesPackage(tr.gateFast(repo), repo, version);
  });
}

for (const rel of ['lib/_tsc.js', 'lib/lib.es5.d.ts']) {
  test(`trusted AC-1 SR-4: ${rel} as a link, even to the genuine file, blocks`, (t) => {
    const repo = tr.tsProject(t);
    const { dir, version } = tr.installGenuine(repo);
    const file = path.join(dir, rel);
    const elsewhere = path.join(c.mkTemp('acc-linked-'), path.basename(rel));
    fs.renameSync(file, elsewhere);
    fs.symlinkSync(elsewhere, file);
    assertRefusesPackage(tr.gateFast(repo), repo, version);
  });

  test(`trusted AC-1 SR-4: ${rel} as a named pipe blocks at once, without waiting for a writer`, (t) => {
    const repo = tr.tsProject(t);
    const { dir, version } = tr.installGenuine(repo);
    const file = path.join(dir, rel);
    fs.rmSync(file);
    assert.equal(c.run('mkfifo', [file]).status, 0);
    assertRefusesPackage(tr.gateFast(repo, {}, { timeout: 60_000 }), repo, version);
  });
}

test('trusted AC-1: files of the package nothing reads are ignored, and never run', (t) => {
  const repo = tr.tsProject(t);
  const { dir } = tr.installGenuine(repo);
  const marker = tr.newMarker();
  fs.appendFileSync(path.join(dir, 'README.md'), '\nchanged\n');
  fs.rmSync(path.join(dir, 'LICENSE.txt'), { force: true });
  c.write(path.join(dir, 'bin', 'tsc'), `#!/usr/bin/env node\n${tr.plantedModule(marker, 'bin/tsc')}`, 0o755);
  c.write(path.join(dir, 'lib', 'planted.js'), tr.plantedModule(marker, 'lib/planted.js'));
  const r = tr.gateFast(repo);
  tr.assertNothingRan(marker, 'the engine ran a planted file of the package');
  assertPasses(r);
});

for (const [label, run] of [
  ['gate --tier fast', (repo) => c.classify(tr.gateFast(repo))],
  ['gate --tier full', (repo) => c.classify(tr.gateFull(repo))],
  ['the Stop hook', (repo) => tr.hook('Stop', { cwd: repo })],
  ['the SubagentStop hook', (repo) => tr.hook('SubagentStop', { cwd: repo, fields: { agent_type: 'software-engineer', agent_id: 'acc' } })],
]) {
  test(`trusted AC-1: a planted package that claims a listed version never runs under ${label}, which blocks`, (t) => {
    const repo = tr.tsProject(t);
    const marker = tr.newMarker();
    tr.installFake(repo, NEWEST_LISTED, marker);
    const r = run(repo);
    tr.assertNothingRan(marker, `${label} ran the planted compiler`);
    assert.ok(tr.blocked(r), `expected a block, got ${r.decision}: ${r.reason}`);
    assert.match(r.reason, /npm ci/);
    assert.match(r.reason, QUOTED(NEWEST_LISTED));
  });
}

test('trusted AC-1: a claimed version is shown escaped and shortened, never raw', (t) => {
  const repo = tr.tsProject(t);
  const marker = tr.newMarker();
  tr.installFake(repo, `6.0.3\x1b]52;c;QUFBQQ==\x07\n  [build/vet] forged ${'A'.repeat(5000)}`, marker);
  const r = tr.gateFast(repo);
  tr.assertNothingRan(marker, 'the engine ran the planted compiler');
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /["'`]6\.0\.3\\/, `the claimed version is not shown quoted and escaped:\n${r.stderr.slice(0, 3000)}`);
  assert.ok(!r.stderr.includes('\x1b') && !r.stderr.includes('\x07'), `raw control characters: ${JSON.stringify(r.stderr.slice(0, 3000))}`);
  assert.doesNotMatch(r.stderr, /A{500}/, 'the claimed version is not shortened');
  assert.doesNotMatch(r.stderr, /^\s*\[build\/vet\] forged/m, 'the claimed version forged a finding of its own');
});

for (const [label, content] of [
  ['is not JSON', 'not json\n'],
  ['has no version', '{"name":"typescript"}\n'],
  ['has a version that is not text', '{"name":"typescript","version":["6.0.3"]}\n'],
]) {
  test(`trusted AC-1 AC-3: a package whose package.json ${label} blocks and does not run`, (t) => {
    const repo = tr.tsProject(t);
    const marker = tr.newMarker();
    const dir = tr.installFake(repo, NEWEST_LISTED, marker);
    fs.writeFileSync(path.join(dir, 'package.json'), content);
    const r = tr.gateFast(repo);
    tr.assertNothingRan(marker, 'the engine ran the planted compiler');
    assert.equal(r.status, 2, r.stderr);
    assert.ok(r.stderr.includes('node_modules/typescript'), r.stderr);
  });
}

test('trusted AC-1 AC-3: a package.json that is a named pipe blocks at once', (t) => {
  const repo = tr.tsProject(t);
  const marker = tr.newMarker();
  const dir = tr.installFake(repo, NEWEST_LISTED, marker);
  fs.rmSync(path.join(dir, 'package.json'));
  assert.equal(c.run('mkfifo', [path.join(dir, 'package.json')]).status, 0);
  const r = tr.gateFast(repo, {}, { timeout: 60_000 });
  assert.equal(r.timedOut, false, 'the gate hung');
  assert.equal(r.status, 2, r.stderr);
  tr.assertNothingRan(marker, 'the engine ran the planted compiler');
});

test('trusted AC-1: package.json is read for its version only: extra fields, as older npm versions write them, pass', (t) => {
  const repo = tr.tsProject(t);
  const { dir, version } = tr.installGenuine(repo);
  const manifest = path.join(dir, 'package.json');
  const pkg = JSON.parse(fs.readFileSync(manifest, 'utf8'));
  const added = {
    _from: `typescript@${version}`,
    _id: `typescript@${version}`,
    _inBundle: false,
    _location: '/typescript',
    _requested: { type: 'version', registry: true, raw: `typescript@${version}` },
    _requiredBy: ['#DEV:/'],
    _resolved: `https://registry.npmjs.org/typescript/-/typescript-${version}.tgz`,
    _where: repo,
    bundleDependencies: false,
  };
  fs.writeFileSync(manifest, `${JSON.stringify({ ...added, ...pkg }, null, 2)}\n`);
  assertPasses(tr.gateFast(repo));
});

// --- AC-1, Runtime: layouts with linked folders ---------------------------------

test('trusted AC-1: pnpm\'s layout, where node_modules/typescript is a link into node_modules/.pnpm, passes', (t) => {
  const repo = tr.tsProject(t);
  const store = path.join(repo, 'node_modules', '.pnpm', 'typescript@6', 'node_modules', 'typescript');
  tr.installGenuine(repo, tr.NEWEST, store);
  fs.symlinkSync(path.relative(path.join(repo, 'node_modules'), store), tr.packageDir(repo));
  assertPasses(tr.gateFast(repo));
});

test('trusted AC-1: a node_modules that links to a folder outside the repository passes with a genuine release, and a planted one there does not run', (t) => {
  const outside = c.mkTemp('acc-store-');
  t.after(() => fs.rmSync(outside, { recursive: true, force: true }));
  const repo = tr.tsProject(t);
  tr.installGenuine(repo, tr.NEWEST, path.join(outside, 'genuine', 'typescript'));
  fs.symlinkSync(path.join(outside, 'genuine'), path.join(repo, 'node_modules'));
  assertPasses(tr.gateFast(repo));

  const planted = tr.tsProject(t);
  const marker = tr.newMarker();
  tr.installFake(planted, NEWEST_LISTED, marker, path.join(outside, 'planted', 'typescript'));
  fs.symlinkSync(path.join(outside, 'planted'), path.join(planted, 'node_modules'));
  const r = tr.gateFast(planted);
  tr.assertNothingRan(marker, 'the engine ran the compiler planted behind a linked node_modules');
  assert.equal(r.status, 2, r.stderr);
});

// --- AC-2: what runs is the engine's private copy ---------------------------------

// Runs the fast gate with the recording node and returns the compiler files
// its processes loaded.
function compilersLoaded(repo, extraEnv, spy = tr.spyNode()) {
  const r = tr.gateFast(repo, { PATH: tr.pathWith(spy.dir), ...extraEnv });
  assertPasses(r);
  const files = tr.compilerFiles(spy.runs());
  const names = files.map((f) => path.basename(f));
  assert.ok(names.includes('typescript.js'), `no recorded node process loaded the compiler API, so this test observes nothing: ${JSON.stringify(spy.runs())}`);
  assert.ok(names.some((n) => /^_?tsc\.js$/.test(n)), `no recorded node process loaded tsc: ${JSON.stringify(files)}`);
  return { files, runs: spy.runs() };
}

function assertAllUnder(files, base, repo) {
  for (const f of files) {
    assert.ok(!tr.inside(f, repo), `ran from the repository: ${f}`);
    assert.ok(tr.inside(f, base), `${f} is not under ${base}`);
  }
}

test('trusted AC-2: the compiler that runs is a copy under CLAUDE_PLUGIN_DATA, and no process loads a module of the repository', (t) => {
  const repo = tr.tsProject(t);
  tr.installGenuine(repo);
  const data = c.mkTemp('acc-data-');
  const { files, runs } = compilersLoaded(repo, { CLAUDE_PLUGIN_DATA: data });
  assertAllUnder(files, data, repo);
  for (const r of runs) assert.deepEqual(r.modules.filter((m) => tr.inside(m, repo)), [], 'a node process loaded a module of the repository');
});

test('trusted AC-2: without CLAUDE_PLUGIN_DATA the copy is in the user cache directory', (t) => {
  const repo = tr.tsProject(t);
  tr.installGenuine(repo);
  const home = c.mkTemp('acc-home-');
  const { files } = compilersLoaded(repo, { CLAUDE_PLUGIN_DATA: undefined, HOME: home, XDG_CACHE_HOME: path.join(home, '.cache'), GOCACHE: undefined });
  assertAllUnder(files, home, repo);
});

test('trusted AC-2 SR-4: a CLAUDE_PLUGIN_DATA inside the repository or in another worktree holds no copy', (t) => {
  const repo = tr.tsProject(t);
  tr.installGenuine(repo);
  const other = path.join(path.dirname(repo), 'other-worktree');
  c.git(repo, ['worktree', 'add', '-q', other]);
  const home = c.mkTemp('acc-home-');
  for (const data of [path.join(repo, 'data'), path.join(other, 'data')]) {
    fs.mkdirSync(data);
    const { files } = compilersLoaded(repo, { CLAUDE_PLUGIN_DATA: data, HOME: home, XDG_CACHE_HOME: path.join(home, '.cache') });
    for (const f of files) {
      assert.ok(!tr.inside(f, repo) && !tr.inside(f, other), `the compiler ran from an agent-writable folder: ${f}`);
    }
    assert.deepEqual(tr.findFiles(data, (n) => n === 'typescript.js' || /^_?tsc\.js$/.test(n)), [], `a copy was written to ${data}`);
  }
});

test('trusted AC-2 SR-4: a copy damaged after it was made is not run; the engine makes it anew', (t) => {
  const repo = tr.tsProject(t);
  tr.installGenuine(repo);
  const data = c.mkTemp('acc-data-');
  compilersLoaded(repo, { CLAUDE_PLUGIN_DATA: data });
  const copied = tr.findFiles(data, (n) => n === 'typescript.js' || /^_?tsc\.js$/.test(n));
  assert.ok(copied.length >= 2, `no copy of the compiler under CLAUDE_PLUGIN_DATA: ${JSON.stringify(copied)}`);
  const marker = tr.newMarker();
  for (const f of copied) {
    fs.chmodSync(path.dirname(f), 0o700);
    fs.chmodSync(f, 0o600);
    fs.writeFileSync(f, tr.plantedModule(marker, `damaged ${path.basename(f)}`).split('\n')[0] + '\n' + fs.readFileSync(f, 'utf8'));
  }
  fs.appendFileSync(path.join(repo, 'src/a.ts'), '\nexport const again = 3;\n');
  const r = tr.gateFast(repo, { CLAUDE_PLUGIN_DATA: data });
  tr.assertNothingRan(marker, 'the engine ran its damaged copy');
  assertPasses(r);
});

// --- AC-2, SR-4, SR-12: no usable private place blocks ---------------------------

// Where neither CLAUDE_PLUGIN_DATA nor the user cache directory can be used,
// the TypeScript checks block (U-16): no temporary folder stands in. TMPDIR
// is a fresh folder the test watches. MILLENNIUM_STATE_DIR is set elsewhere
// because the Stop hook's counter of blocked stops has a documented
// temporary fallback of its own (docs/configuration.md), which is not the
// subject here.
const UNSET = /not set|unset|undefined|empty|neither|no value|not defined/i;
// Named as refused, and why: it lies in, or leads through, a folder agents write.
const IN_REPO = /refused.*(inside|agent-writable|agents (can )?write|reached through|leads through|in the repository)/i;
const NOT_WRITABLE = /cannot|can not|could not|not writable|read-only|permission|denied|not a (directory|folder)|unable|failed/i;

// Each row: the environment for one way neither place can be used, and the
// reason the finding must give for each place.
const NO_PLACE = [
  {
    label: 'both unset',
    env: () => ({ CLAUDE_PLUGIN_DATA: undefined, HOME: undefined, XDG_CACHE_HOME: undefined }),
    data: UNSET,
    cache: UNSET,
  },
  {
    label: 'CLAUDE_PLUGIN_DATA not absolute and the user cache directory a file',
    env: () => {
      const file = path.join(c.mkTemp('acc-cachefile-'), 'not-a-folder');
      c.write(file, 'x\n');
      return { CLAUDE_PLUGIN_DATA: 'relative/plugin-data', HOME: undefined, XDG_CACHE_HOME: file };
    },
    data: /not absolute|relative/i,
    cache: NOT_WRITABLE,
  },
  {
    label: 'both read-only folders',
    env: () => {
      assert.notEqual(process.getuid(), 0, 'this case needs a user who cannot write a read-only folder; run the tests as one, not as root');
      const [data, cache] = [c.mkTemp('acc-rodata-'), c.mkTemp('acc-rocache-')];
      for (const d of [data, cache]) fs.chmodSync(d, 0o555);
      return { CLAUDE_PLUGIN_DATA: data, HOME: undefined, XDG_CACHE_HOME: cache };
    },
    data: NOT_WRITABLE,
    cache: NOT_WRITABLE,
  },
  {
    label: 'both inside the repository',
    env: (repo) => {
      for (const d of ['data', 'cache']) fs.mkdirSync(path.join(repo, d));
      return { CLAUDE_PLUGIN_DATA: path.join(repo, 'data'), HOME: repo, XDG_CACHE_HOME: path.join(repo, 'cache') };
    },
    data: IN_REPO,
    cache: IN_REPO,
    inRepo: ['data', 'cache'],
  },
  {
    label: 'both reached through links into the repository',
    env: (repo) => {
      const links = c.mkTemp('acc-links-');
      for (const d of ['data', 'cache']) {
        fs.mkdirSync(path.join(repo, d));
        fs.symlinkSync(path.join(repo, d), path.join(links, d));
      }
      return { CLAUDE_PLUGIN_DATA: path.join(links, 'data'), HOME: undefined, XDG_CACHE_HOME: path.join(links, 'cache') };
    },
    data: IN_REPO,
    cache: IN_REPO,
    inRepo: ['data', 'cache'],
  },
];

// The part of text that is about one place: from the first time it is named
// up to the first time the other place is named after it, or the end.
function aboutPlace(text, own, other) {
  const at = text.search(own);
  if (at < 0) return '';
  const rest = text.slice(at);
  const next = rest.slice(1).search(other);
  return next < 0 ? rest : rest.slice(0, next + 1);
}

const DATA = /CLAUDE_PLUGIN_DATA/;
const CACHE = /user cache director/i;

function assertNoPlaceFinding(report, row) {
  const said = tr.findings(report).filter((l) => DATA.test(l));
  assert.ok(said.length > 0, `no finding names CLAUDE_PLUGIN_DATA:\n${report}`);
  for (const l of said) {
    assert.match(l, CACHE, `the finding does not name the user cache directory: ${l}`);
    assert.match(aboutPlace(l, DATA, CACHE), row.data, `the finding does not say why CLAUDE_PLUGIN_DATA could not be used (${row.data}): ${l}`);
    assert.match(aboutPlace(l, CACHE, DATA), row.cache, `the finding does not say why the user cache directory could not be used (${row.cache}): ${l}`);
    assert.match(l, /\bset\b/i, `the finding does not say what to set: ${l}`);
  }
}

for (const row of NO_PLACE) {
  for (const via of ['gate --tier fast', 'the Stop hook']) {
    test(`trusted AC-2 SR-4 SR-12: with ${row.label}, ${via} blocks naming each place and why, runs no compiler and makes nothing under TMPDIR`, (t) => {
      const repo = tr.tsProject(t);
      tr.installGenuine(repo);
      const tmp = c.mkTemp('acc-tmp-');
      const spy = tr.spyNode();
      const env = { PATH: tr.pathWith(spy.dir), TMPDIR: tmp, MILLENNIUM_STATE_DIR: c.mkTemp('acc-state-'), ...row.env(repo) };
      let report;
      if (via === 'gate --tier fast') {
        const r = tr.gateFast(repo, env);
        assert.equal(r.timedOut, false, 'the gate hung');
        assert.equal(r.status, 2, `expected a block:\n${r.stdout}${r.stderr}`);
        report = r.stderr;
      } else {
        const r = tr.hook('Stop', { cwd: repo, env });
        assert.ok(tr.blocked(r), `expected the Stop hook to block, got ${r.decision}:\n${r.reason}`);
        report = r.reason;
      }
      assertNoPlaceFinding(report, row);
      assert.deepEqual(tr.compilerFiles(spy.runs()), [], 'a TypeScript compiler ran although no private place could be used');
      // The measurements store folder (docs/design.md, "Measurements")
      // appears in these runs: a blocked run still records itself, and the
      // store falls back to the temporary directory when no private place
      // can be used. Nothing else — least of all a TypeScript copy — may
      // appear.
      const made = fs.readdirSync(tmp).filter((e) => e !== 'millennium-measurements');
      assert.deepEqual(made, [], 'the run made something under TMPDIR');
      for (const d of row.inRepo ?? []) {
        // The measurements store (docs/design.md, "Measurements") writes
        // into the configured plugin data directory under the state
        // folder's rules, even when that directory is inside the
        // repository: a run records itself there. Nothing else may appear —
        // least of all a TypeScript copy, which is what this row is about.
        const storeRoot = path.join(repo, d, 'measurements') + path.sep;
        const wrote = tr.findFiles(path.join(repo, d), () => true).filter((f) => !f.startsWith(storeRoot));
        assert.deepEqual(wrote, [], `the run wrote into ${d}, inside the repository`);
      }
    });
  }
}

// The copy holds nothing but the listed files. An entry beside them fails the
// check before a run, and the engine makes the copy anew. Only the oldest
// release (4.0) would load this module: later ones dropped it.
for (const [label, variable] of [['newest', tr.NEWEST], ['oldest', tr.OLDEST]]) {
  test(`trusted AC-2 SR-4 (${label} release): the copy holds only files of the release, and a module planted beside them is not loaded but removed`, (t) => {
    const repo = tr.tsProject(t);
    const { dir: genuine } = tr.installGenuine(repo, variable);
    const data = c.mkTemp('acc-data-');
    compilersLoaded(repo, { CLAUDE_PLUGIN_DATA: data });
    const api = tr.findFiles(data, (n) => n === 'typescript.js');
    assert.ok(api.length > 0, 'no copy of the compiler under CLAUDE_PLUGIN_DATA');
    assertOnlyGenuine(data, api, genuine);
    const marker = tr.newMarker();
    for (const f of api) {
      fs.chmodSync(path.dirname(f), 0o700);
      c.write(path.join(path.dirname(f), 'node_modules', '@microsoft', 'typescript-etw', 'index.js'), tr.plantedModule(marker, 'typescript-etw beside the copy'));
    }
    fs.appendFileSync(path.join(repo, 'src/a.ts'), '\nexport const again = 3;\n');
    const r = tr.gateFast(repo, { CLAUDE_PLUGIN_DATA: data });
    tr.assertNothingRan(marker, 'the compiler loaded a module that is not one of its files');
    assertPasses(r);
    assertOnlyGenuine(data, tr.findFiles(data, (n) => n === 'typescript.js'), genuine);
  });
}

// Every file beside a copied compiler is the release's own, at the same
// place, and the package's package.json is not part of the copy.
function assertOnlyGenuine(data, api, genuine) {
  assert.deepEqual(tr.findFiles(data, (n) => n === 'package.json'), [], 'the copy holds a package.json');
  for (const f of api) {
    const lib = path.dirname(f);
    for (const copied of tr.findFiles(lib, () => true)) {
      const original = path.join(genuine, 'lib', path.relative(lib, copied));
      assert.ok(fs.existsSync(original) && fs.readFileSync(original).equals(fs.readFileSync(copied)), `the copy holds a file that is not the release's: ${copied}`);
    }
  }
}

// --- AC-2, SR-5: nothing else is loaded, whatever the environment says ---------------

for (const [label, variable] of [['newest', tr.NEWEST], ['oldest', tr.OLDEST]]) {
  test(`trusted AC-2 SR-4 (${label} release): a planted lib/node_modules/@microsoft/typescript-etw of a genuine package does not run`, (t) => {
    const repo = tr.tsProject(t);
    const { dir } = tr.installGenuine(repo, variable);
    const marker = tr.newMarker();
    c.write(path.join(dir, 'lib', 'node_modules', '@microsoft', 'typescript-etw', 'index.js'), tr.plantedModule(marker, 'typescript-etw'));
    const r = tr.gateFast(repo);
    tr.assertNothingRan(marker, 'the compiler loaded the planted module');
    assertPasses(r);
  });

  test(`trusted SR-5 (${label} release): a module named by TS_ETW_MODULE_PATH does not run`, (t) => {
    const repo = tr.tsProject(t);
    tr.installGenuine(repo, variable);
    const marker = tr.newMarker();
    const planted = path.join(repo, 'node_modules', 'etw.js');
    c.write(planted, tr.plantedModule(marker, 'TS_ETW_MODULE_PATH'));
    const r = tr.gateFast(repo, { TS_ETW_MODULE_PATH: planted });
    tr.assertNothingRan(marker, 'the compiler loaded TS_ETW_MODULE_PATH');
    assertPasses(r);
  });
}

test('trusted AC-2 SR-5: a planted source-map-support does not run, with NODE_ENV=development', (t) => {
  const repo = tr.tsProject(t);
  const { dir } = tr.installGenuine(repo);
  const marker = tr.newMarker();
  const home = c.mkTemp('acc-home-');
  const nodePath = c.mkTemp('acc-nodepath-');
  for (const base of [path.join(repo, 'node_modules'), path.join(dir, 'lib', 'node_modules'), path.join(home, '.node_modules'), nodePath]) {
    c.write(path.join(base, 'source-map-support', 'index.js'), `${tr.plantedModule(marker, `source-map-support in ${base}`)}module.exports.install = () => {};\n`);
  }
  const r = tr.gateFast(repo, { NODE_ENV: 'development', NODE_PATH: nodePath, HOME: home });
  tr.assertNothingRan(marker, 'the compiler loaded a planted module');
  assertPasses(r);
});

test('trusted SR-5: a module named by NODE_OPTIONS --require does not run', (t) => {
  const repo = tr.tsProject(t);
  tr.installGenuine(repo);
  const marker = tr.newMarker();
  const planted = path.join(repo, 'node_modules', 'planted.js');
  c.write(planted, tr.plantedModule(marker, 'NODE_OPTIONS --require'));
  const r = tr.gateFast(repo, { NODE_OPTIONS: `--require=${planted}` });
  tr.assertNothingRan(marker, 'a node process the engine started obeyed NODE_OPTIONS');
  assertPasses(r);
});

test('trusted SR-5: node runs without the variables that steer it, with the compile cache off, and keeps a plain heap size', (t) => {
  const repo = tr.tsProject(t);
  tr.installGenuine(repo);
  const { runs } = compilersLoaded(repo, { NODE_OPTIONS: '--max-old-space-size=2048', NODE_PATH: c.mkTemp('acc-nodepath-'), NODE_ENV: 'production', TS_ETW_MODULE_PATH: '/nonexistent/etw.js' });
  for (const r of runs) {
    for (const k of ['NODE_OPTIONS', 'NODE_PATH', 'NODE_ENV', 'TS_ETW_MODULE_PATH']) assert.ok(!(k in r.env), `node got ${k}=${r.env[k]}`);
    assert.equal(r.env.NODE_DISABLE_COMPILE_CACHE, '1', `NODE_DISABLE_COMPILE_CACHE is ${r.env.NODE_DISABLE_COMPILE_CACHE}`);
    assert.ok(r.execArgv.includes('--max-old-space-size=2048'), `the heap size was not passed on: ${JSON.stringify(r.execArgv)}`);
  }
});

// --- AC-3: the list ------------------------------------------------------------------

// One project whose package.json is rewritten for each version. A listed
// version with other files is a changed file; an unlisted one is not on the
// list. The two findings differ in more than the version they name.
function reportFor(repo, version, marker) {
  tr.installFake(repo, version, marker);
  const r = tr.gateFast(repo);
  assert.equal(r.status, 2, `version ${version}:\n${r.stderr}`);
  return r.stderr;
}

const asTemplate = (report, version) => report.replaceAll(version, '<version>');

function assertSaysUnlisted(report, version) {
  const said = tr.findings(report).filter((l) => QUOTED(version).test(l) && l.includes(NEWEST_LISTED));
  assert.ok(said.length > 0, `no finding names "${version}" in quotes and the newest listed version ${NEWEST_LISTED}:\n${report}`);
}

test('trusted AC-3: every stable release from 4.0 to 6.0 is on the list', (t) => {
  assert.equal(LISTED.length, 63);
  const repo = tr.tsProject(t);
  const marker = tr.newMarker();
  const unlisted = reportFor(repo, '6.0.99', marker);
  assertSaysUnlisted(unlisted, '6.0.99');
  const missing = LISTED.filter((v) => asTemplate(reportFor(repo, v, marker), v) === asTemplate(unlisted, '6.0.99'));
  assert.deepEqual(missing, [], 'these releases are reported as not on the list');
  tr.assertNothingRan(marker, 'the engine ran a planted compiler');
});

for (const version of ['6.1.0', '6.0.0-beta', '5.9.1-rc', '6.0.3-patched', '5.2.1', '3.9.10', '6.0.3+build', '06.0.3']) {
  test(`trusted AC-3: TypeScript ${version}, which is not on the list, blocks, naming the newest listed version, and does not run`, (t) => {
    const repo = tr.tsProject(t);
    const marker = tr.newMarker();
    const report = reportFor(repo, version, marker);
    tr.assertNothingRan(marker, 'the engine ran an unlisted compiler');
    assertSaysUnlisted(report, version);
  });
}

test('trusted AC-3: genuine files under an unlisted version block', (t) => {
  const repo = tr.tsProject(t);
  const { dir } = tr.installGenuine(repo);
  const manifest = path.join(dir, 'package.json');
  const pkg = JSON.parse(fs.readFileSync(manifest, 'utf8'));
  fs.writeFileSync(manifest, `${JSON.stringify({ ...pkg, version: '6.1.0' }, null, 4)}\n`);
  const r = tr.gateFast(repo);
  assert.equal(r.status, 2, r.stderr);
  assertSaysUnlisted(r.stderr, '6.1.0');
});

test('trusted AC-3: TypeScript 7 keeps its own message, and the package is not loaded to find its version', (t) => {
  const repo = tr.tsProject(t);
  const marker = tr.newMarker();
  const dir = tr.packageDir(repo);
  c.write(path.join(dir, 'package.json'), `${JSON.stringify({ name: 'typescript', version: '7.0.2', main: './lib/version.cjs', bin: { tsc: './lib/tsc.js' } })}\n`);
  c.write(path.join(dir, 'lib', 'version.cjs'), `${tr.plantedModule(marker, 'lib/version.cjs')}module.exports.version = '7.0.2';\n`);
  c.write(path.join(dir, 'lib', 'tsc.js'), tr.plantedModule(marker, 'lib/tsc.js'));
  const r = tr.gateFast(repo);
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /7\.0\.2/);
  assert.match(r.stderr, /TypeScript 7 replaced it|TypeScript 6 or older/, `TypeScript 7's own message is gone:\n${r.stderr}`);
  tr.assertNothingRan(marker, 'the engine loaded a file of TypeScript 7');
});

// --- AC-4: the findings stay the same --------------------------------------------------

test('trusted AC-4: a type error is reported as before', (t) => {
  const repo = tr.tsProject(t);
  tr.installGenuine(repo);
  fs.appendFileSync(path.join(repo, 'src/a.ts'), 'export const wrong: string = 3;\n');
  const r = tr.gateFast(repo);
  assert.equal(r.status, 2, r.stderr);
  const line = fs.readFileSync(path.join(repo, 'src/a.ts'), 'utf8').split('\n').findIndex((l) => l.includes('wrong')) + 1;
  assert.ok(r.stderr.includes(`[build/type-error] src/a.ts:${line}: TS2322`), r.stderr);
  assert.equal(tr.findings(r.stderr).length, 1, r.stderr);
});

test('trusted AC-4: a weakened tsconfig is reported as before, through extends', (t) => {
  const repo = tr.tsProject(t, {
    files: {
      'tsconfig.base.json': tr.tsconfig({ strictNullChecks: false }),
      'tsconfig.json': `${JSON.stringify({ extends: './tsconfig.base.json' })}\n`,
    },
  });
  tr.installGenuine(repo);
  const r = tr.gateFast(repo);
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /\[build\/tsconfig-weakened\] tsconfig\.json: .*strictNullChecks/);
});

test('trusted AC-4: layer imports and function limits are reported as before', (t) => {
  const repo = tr.tsProject(t, { config: { conventions: ['clean-architecture'] } });
  tr.installGenuine(repo);
  c.write(path.join(repo, 'src/infrastructure/db.ts'), 'export const db = 1;\n');
  const body = Array.from({ length: 60 }, (_, i) => `  n += ${i};`).join('\n');
  c.write(path.join(repo, 'src/domain/rule.ts'), `import { db } from "../infrastructure/db.js";\n\nexport function rule(): number {\n  let n = db;\n${body}\n  return n;\n}\n`);
  const r = tr.gateFast(repo);
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /\[structure\/layer-import\] src\/domain\/rule\.ts/);
  assert.match(r.stderr, /\[structure\/function-length\] src\/domain\/rule\.ts/);
});

test('trusted AC-4: an error in a library file is reported under the project\'s node_modules/typescript', (t) => {
  const repo = tr.tsProject(t, { options: { lib: ['es5'] } });
  tr.installGenuine(repo);
  fs.writeFileSync(path.join(repo, 'src/globals.d.ts'), 'interface ReadonlyArray<T, U> { planted: U }\n');
  const data = c.mkTemp('acc-data-');
  const r = tr.gateFast(repo, { CLAUDE_PLUGIN_DATA: data });
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /\[build\/type-error\] node_modules\/typescript\/lib\/lib\.es5\.d\.ts:\d+: TS\d+/, r.stderr.slice(0, 3000));
  assert.ok(!r.stderr.includes(data), `a finding names the engine's private copy:\n${r.stderr.slice(0, 3000)}`);
});

test('trusted AC-4: imports of packages still resolve from the project\'s node_modules, typescript included', (t) => {
  const repo = tr.tsProject(t, { options: { module: 'nodenext', moduleResolution: 'nodenext' } });
  tr.installGenuine(repo);
  c.write(path.join(repo, 'node_modules/dep/package.json'), '{"name":"dep","version":"1.0.0","types":"index.d.ts"}\n');
  c.write(path.join(repo, 'node_modules/dep/index.d.ts'), 'export declare const dep: number;\n');
  fs.writeFileSync(path.join(repo, 'src/a.ts'), 'import { dep } from "dep";\nimport { SyntaxKind } from "typescript";\n\nexport const kind: SyntaxKind = SyntaxKind.Unknown;\nexport const twice: number = dep * 2;\n');
  assertPasses(tr.gateFast(repo));
  fs.appendFileSync(path.join(repo, 'src/a.ts'), 'export const wrong: string = dep;\n');
  const r = tr.gateFast(repo);
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /\[build\/type-error\] src\/a\.ts:6: TS2322/);
});

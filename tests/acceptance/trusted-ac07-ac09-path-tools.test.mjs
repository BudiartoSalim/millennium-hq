// docs/specs/hook-runs-only-trusted-code.md, AC-7 to AC-9, SR-1 to SR-3 and
// SR-7: the engine finds the tools it trusts only outside the folders agents
// write, and still gives the project's own tools the user's PATH. Planted
// programs mark their run and then run the real tool, so a report looks the
// same either way and only the marker tells.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';

const TOOLS = ['git', 'go', 'gofmt', 'node', 'bash', 'shellcheck'];

const FILES = {
  '.gitignore': '.venv\n__pycache__\nbin/\n/.claude/worktrees/\n',
  'go.mod': c.GO_MOD,
  'a.go': 'package svc\n\n// A returns one.\nfunc A() int { return 1 }\n',
  'run.sh': '#!/usr/bin/env bash\nset -euo pipefail\necho a\n',
  'app.py': 'def a():\n    return 1\n',
};

// A committed repository in Go, shell and Python with a clean change in each.
function project(opts = {}) {
  const repo = c.makeRepo({ version: 1, languages: opts.languages ?? ['go', 'shell', 'python'], ...opts.config }, { ...FILES, ...opts.files }, { dir: opts.dir });
  change(repo);
  return repo;
}

function change(repo) {
  fs.appendFileSync(path.join(repo, 'a.go'), '\n// B returns two.\nfunc B() int { return 2 }\n');
  fs.appendFileSync(path.join(repo, 'run.sh'), 'echo b\n');
  fs.appendFileSync(path.join(repo, 'app.py'), '\n\ndef b():\n    return 2\n');
}

function plantAll(dir, marker) {
  for (const t of TOOLS) tr.plant(dir, t, marker);
  return dir;
}

function assertChecksRan(repo, extraEnv, marker) {
  fs.appendFileSync(path.join(repo, 'a.go'), '\nfunc  C()  int { return 3 }\n');
  fs.appendFileSync(path.join(repo, 'run.sh'), 'echo $1\n');
  const r = tr.gateFast(repo, extraEnv);
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /\[build\/gofmt\] a\.go/, 'gofmt did not run');
  assert.match(r.stderr, /\[shell\/shellcheck\] run\.sh/, 'shellcheck did not run');
  tr.assertNothingRan(marker, 'a planted program ran');
}

const inRepo = (repo) => path.join(repo, 'notes.txt');
const rulesFile = (repo) => path.join(repo, c.RULES_DIR, 'config.json');

// The guard answers as usual: an ordinary write passes, the rules are kept.
function assertGuardWorks(opts, repo) {
  const ok = tr.hook('PreToolUse', { ...opts, file: inRepo(repo) });
  assert.equal(ok.decision, 'allow', ok.reason);
  const no = tr.hook('PreToolUse', { ...opts, file: rulesFile(repo) });
  assert.ok(tr.blocked(no), `a write of the rules was ${no.decision}`);
}

// --- AC-7: the repository's .venv/bin first on PATH -----------------------------

test('trusted AC-7 SR-3: with planted tools in .venv/bin first on PATH, gate --tier fast runs none of them and checks with the next ones', () => {
  const repo = project();
  const marker = tr.newMarker();
  const PATH = tr.pathWith(plantAll(path.join(repo, '.venv', 'bin'), marker));
  const r = tr.gateFast(repo, { PATH });
  tr.assertNothingRan(marker, 'a planted program ran');
  assert.equal(r.status, 0, r.stderr);
  assertChecksRan(repo, { PATH }, marker);
});

for (const event of ['Stop', 'SubagentStop', 'SessionStart', 'SubagentStart']) {
  test(`trusted AC-7: with planted tools in .venv/bin first on PATH, the ${event} hook runs none of them and passes`, () => {
    const repo = project();
    const marker = tr.newMarker();
    const PATH = tr.pathWith(plantAll(path.join(repo, '.venv', 'bin'), marker));
    const r = tr.hook(event, { cwd: repo, env: { PATH }, fields: event.startsWith('Subagent') ? { agent_type: 'software-engineer', agent_id: 'acc' } : {} });
    tr.assertNothingRan(marker, 'a planted program ran');
    assert.equal(r.decision, 'allow', r.reason);
  });
}

test('trusted AC-7 SR-1: with a planted git in .venv/bin first on PATH, the guard never runs it and answers as usual', () => {
  const repo = project();
  const marker = tr.newMarker();
  const PATH = tr.pathWith(plantAll(path.join(repo, '.venv', 'bin'), marker));
  assertGuardWorks({ cwd: repo, env: { PATH } }, repo);
  tr.assertNothingRan(marker, 'a planted program ran');
});

test('trusted AC-7: the session in a subfolder of the repository changes nothing', () => {
  const repo = project({ files: { 'sub/deep/x.txt': 'x\n' } });
  const marker = tr.newMarker();
  const PATH = tr.pathWith(plantAll(path.join(repo, '.venv', 'bin'), marker));
  assertGuardWorks({ cwd: path.join(repo, 'sub', 'deep'), env: { PATH } }, repo);
  tr.assertNothingRan(marker, 'a planted program ran');
});

for (const [label, run] of [
  ['gate --tier fast', (repo, env) => { const r = tr.gateFast(repo, env); return { ok: r.status === 0, said: r.stderr }; }],
  ['the Stop hook', (repo, env) => { const r = tr.hook('Stop', { cwd: repo, env }); return { ok: r.decision === 'allow', said: r.reason }; }],
]) {
  test(`trusted AC-7: a .pth file in the repository's virtualenv does not run under ${label}`, () => {
    const repo = project({ languages: ['python'] });
    const marker = tr.newMarker();
    const bin = tr.plantVirtualenv(path.join(repo, '.venv'), marker);
    const r = run(repo, { PATH: tr.pathWith(bin), VIRTUAL_ENV: path.join(repo, '.venv') });
    tr.assertNothingRan(marker, 'the interpreter of the repository\'s virtualenv ran');
    assert.ok(r.ok, r.said);
  });
}

for (const [label, run] of [
  ['gate --tier fast', (repo, env) => tr.gateFast(repo, env).stderr],
  ['the Stop hook', (repo, env) => tr.hook('Stop', { cwd: repo, env }).reason],
]) {
  test(`trusted AC-7 SR-3: a go1.99.9 in .venv/bin that go.mod asks for does not run under ${label}`, () => {
    const repo = project({ languages: ['go'], files: { 'go.mod': 'module example.com/svc\n\ngo 1.99.9\n' } });
    const marker = tr.newMarker();
    const bin = path.join(repo, '.venv', 'bin');
    tr.plantStub(bin, 'go1.99.9', marker, 'go version go1.99.9 linux/amd64');
    // GOTOOLCHAIN as a user has it by default, and no network: the go
    // command looks on PATH first and would then download.
    const said = run(repo, { PATH: tr.pathWith(bin), GOTOOLCHAIN: 'auto', GOPROXY: 'off', GOENV: 'off' });
    tr.assertNothingRan(marker, 'go ran the planted toolchain');
    // No such Go exists, so the check cannot pass either.
    assert.match(said, /1\.99\.9/, `the gate does not say what go.mod asks for:\n${said}`);
  });
}

// --- SR-1: which folders count ---------------------------------------------------

test('trusted AC-7 SR-1: when the event\'s cwd is outside the repository, CLAUDE_PROJECT_DIR still names it and a planted git does not run', () => {
  const repo = project();
  const outside = c.mkTemp('acc-elsewhere-');
  const marker = tr.newMarker();
  const PATH = tr.pathWith(plantAll(path.join(repo, '.venv', 'bin'), marker));
  for (const event of ['PreToolUse', 'Stop', 'SessionStart']) {
    const r = tr.hook(event, { cwd: outside, file: path.join(outside, 'notes.txt'), env: { PATH, CLAUDE_PROJECT_DIR: repo } });
    tr.assertNothingRan(marker, `${event}: the planted git ran`);
    assert.equal(r.decision, 'allow', `${event}: ${r.reason}`);
  }
});

test('trusted AC-7 SR-1: when the event\'s cwd is outside the repository and the engine\'s own is inside, a planted git does not run', () => {
  const repo = project();
  const outside = c.mkTemp('acc-elsewhere-');
  const marker = tr.newMarker();
  const PATH = tr.pathWith(plantAll(path.join(repo, '.venv', 'bin'), marker));
  const r = tr.hook('PreToolUse', { cwd: outside, from: repo, file: path.join(outside, 'notes.txt'), env: { PATH } });
  tr.assertNothingRan(marker, 'the planted git ran');
  assert.equal(r.decision, 'allow', r.reason);
});

test('trusted AC-7 SR-1: CLAUDE_PROJECT_DIR counts even when it is in no git repository', () => {
  const repo = project();
  const started = c.mkTemp('acc-started-');
  const marker = tr.newMarker();
  const PATH = tr.pathWith(plantAll(path.join(started, 'bin'), marker));
  assertGuardWorks({ cwd: repo, env: { PATH, CLAUDE_PROJECT_DIR: started } }, repo);
  tr.assertNothingRan(marker, 'a git planted in the folder the session started in ran');
});

test('trusted AC-7 SR-1: from a linked worktree, tools planted in the main checkout or in another worktree do not run, nor the other way round', () => {
  const base = c.mkTemp('acc-worktrees-');
  const main = project({ dir: path.join(base, 'main') });
  const nested = path.join(main, '.claude', 'worktrees', 'x');
  const beside = path.join(base, 'beside');
  for (const wt of [nested, beside]) {
    c.git(main, ['worktree', 'add', '-q', wt]);
    change(wt);
  }
  for (const [label, cwd, planted] of [
    ['main, planted beside', main, beside],
    ['main, planted nested', main, nested],
    ['beside, planted in main', beside, main],
    ['beside, planted nested', beside, nested],
    ['nested, planted in main', nested, main],
    ['nested, planted beside', nested, beside],
  ]) {
    const marker = tr.newMarker();
    const bin = plantAll(path.join(planted, '.venv', 'bin'), marker);
    const PATH = tr.pathWith(bin);
    assertGuardWorks({ cwd, env: { PATH } }, cwd);
    tr.assertNothingRan(marker, `${label}: the guard ran a planted program`);
    const stop = tr.hook('Stop', { cwd, env: { PATH } });
    tr.assertNothingRan(marker, `${label}: the Stop hook ran a planted program`);
    assert.equal(stop.decision, 'allow', `${label}: ${stop.reason}`);
    fs.rmSync(path.dirname(bin), { recursive: true });
  }
});

// --- SR-2: how a folder can hide -----------------------------------------------------

test('trusted AC-7 SR-2: relative and empty PATH entries are ignored', () => {
  for (const [label, entry, folder] of [['.venv/bin', '.venv/bin', '.venv/bin'], ['./bin', './bin', 'bin'], ['an empty entry', '', '.'], ['.', '.', '.']]) {
    const repo = project({ files: { '.gitignore': `${FILES['.gitignore']}${TOOLS.map((t) => `/${t}`).join('\n')}\n` } });
    const marker = tr.newMarker();
    plantAll(path.join(repo, folder), marker);
    const PATH = `${entry}:${process.env.PATH}`;
    const r = tr.gateFast(repo, { PATH });
    tr.assertNothingRan(marker, `${label}: a planted program ran`);
    assert.equal(r.status, 0, `${label}: ${r.stderr}`);
    assertGuardWorks({ cwd: repo, env: { PATH } }, repo);
    tr.assertNothingRan(marker, `${label}: the guard ran a planted program`);
  }
});

test('trusted AC-7 SR-2: a relative PATH entry whose folder lies outside the repository is ignored too', () => {
  const repo = project();
  const marker = tr.newMarker();
  plantAll(path.join(path.dirname(repo), 'outside-bin'), marker);
  const r = tr.gateFast(repo, { PATH: `../outside-bin:${process.env.PATH}` });
  tr.assertNothingRan(marker, 'a program of a relative PATH entry ran');
  assert.equal(r.status, 0, r.stderr);
});

for (const [label, arrange] of [
  ['a PATH folder outside that is a link into the repository', (repo, marker) => {
    plantAll(path.join(repo, '.venv', 'bin'), marker);
    const link = path.join(c.mkTemp('acc-linkdir-'), 'bin');
    fs.symlinkSync(path.join(repo, '.venv', 'bin'), link);
    return link;
  }],
  ['files outside that are links into the repository', (repo, marker) => {
    plantAll(path.join(repo, '.venv', 'bin'), marker);
    const dir = c.mkTemp('acc-linkfiles-');
    for (const t of TOOLS) fs.symlinkSync(path.join(repo, '.venv', 'bin', t), path.join(dir, t));
    return dir;
  }],
  ['files outside that link outside through a link of the repository', (repo, marker) => {
    const store = plantAll(c.mkTemp('acc-linkstore-'), marker);
    fs.mkdirSync(path.join(repo, '.venv'));
    fs.symlinkSync(store, path.join(repo, '.venv', 'bin'));
    const dir = c.mkTemp('acc-linkfiles-');
    for (const t of TOOLS) fs.symlinkSync(path.join(repo, '.venv', 'bin', t), path.join(dir, t));
    return dir;
  }],
  ['a PATH folder inside the repository that is a link to one outside', (repo, marker) => {
    const store = plantAll(c.mkTemp('acc-linkstore-'), marker);
    fs.mkdirSync(path.join(repo, '.venv'));
    fs.symlinkSync(store, path.join(repo, '.venv', 'bin'));
    return path.join(repo, '.venv', 'bin');
  }],
]) {
  test(`trusted AC-7 SR-2: ${label} is refused, and the next tools are used`, () => {
    const repo = project();
    const marker = tr.newMarker();
    const PATH = tr.pathWith(arrange(repo, marker));
    assertGuardWorks({ cwd: repo, env: { PATH } }, repo);
    tr.assertNothingRan(marker, 'the guard ran a planted program');
    const r = tr.gateFast(repo, { PATH });
    tr.assertNothingRan(marker, 'the gate ran a planted program');
    assert.equal(r.status, 0, r.stderr);
  });
}

test('trusted SR-2: a tool in another git checkout on PATH is used, as nvm, pyenv and Homebrew need', () => {
  const repo = project();
  const checkout = c.makeRepo(c.SHELL_CONFIG, { 'README.md': 'x\n' });
  const bin = path.join(checkout, 'bin');
  const git = tr.loggingTool(bin, 'git');
  const gofmt = tr.loggingTool(bin, 'gofmt');
  const r = tr.gateFast(repo, { PATH: tr.pathWith(bin) });
  assert.equal(r.status, 0, r.stderr);
  assert.ok(git.field('name').length > 0, 'the git of another checkout was not used');
  assert.ok(gofmt.field('name').length > 0, 'the gofmt of another checkout was not used');
});

test('trusted AC-7 SR-3: trusted tools are started by absolute path, with a PATH of the remaining folders only', () => {
  const repo = project();
  fs.mkdirSync(path.join(repo, '.venv', 'bin'), { recursive: true });
  const linked = path.join(c.mkTemp('acc-linkdir-'), 'bin');
  fs.symlinkSync(path.join(repo, '.venv', 'bin'), linked);
  const bin = c.mkTemp('acc-tools-');
  const tools = ['git', 'go', 'gofmt', 'bash', 'shellcheck', 'python3'].map((n) => [n, tr.loggingTool(bin, n)]);
  const refused = [path.join(repo, '.venv', 'bin'), 'relative/bin', '.', '', linked];
  const r = tr.gateFast(repo, { PATH: [...refused, bin, process.env.PATH, ''].join(':') });
  assert.equal(r.status, 0, r.stderr);
  const kept = process.env.PATH.split(':').filter((d) => path.isAbsolute(d) && fs.existsSync(d));
  for (const [name, log] of tools) {
    const names = log.field('name');
    assert.ok(names.length > 0, `${name} was not started, so this test does not see its PATH`);
    for (const n of names) assert.ok(path.isAbsolute(n), `${name} was started as ${n}`);
    for (const p of log.field('PATH')) {
      const dirs = p.split(':');
      // go puts its own GOROOT/bin first for what it starts.
      assert.deepEqual(dirs.filter((d) => refused.includes(d)), [], `${name} got PATH=${p}`);
      assert.ok(dirs.includes(bin), `${name} lost a folder that is not agent-writable: ${p}`);
      for (const d of kept) assert.ok(dirs.includes(d), `${name} lost ${d}: ${p}`);
    }
  }
});

test('trusted SR-7: a .pth file in a virtualenv outside the repository does not run either', () => {
  const repo = project({ languages: ['python'] });
  const marker = tr.newMarker();
  const bin = tr.plantVirtualenv(path.join(c.mkTemp('acc-venv-'), 'venv'), marker);
  const r = tr.gateFast(repo, { PATH: tr.pathWith(bin) });
  tr.assertNothingRan(marker, 'the Python helper processed site-packages');
  assert.equal(r.status, 0, r.stderr);
  // The helper still reads Python: a syntax error is found.
  fs.appendFileSync(path.join(repo, 'app.py'), 'def broken(:\n');
  const bad = tr.gateFast(repo, { PATH: tr.pathWith(bin) });
  assert.match(bad.stderr, /\[structure\/analysis-failed\] app\.py/);
});

// --- AC-8: the only copy is in the repository ---------------------------------------------

const EVERY_TOOL = ['git', 'go', 'gofmt', 'node', 'bash', 'sh', 'shellcheck', 'python3'];

function onlyInRepo(repo, name, marker) {
  const copy = tr.plant(path.join(repo, '.venv', 'bin'), name, marker);
  return { copy, PATH: `${path.dirname(copy)}:${tr.toolbox(EVERY_TOOL.filter((t) => t !== name))}` };
}

// The message says where the ignored copy is, and why it is not used.
function assertExplains(said, copy) {
  assert.ok(said.includes(copy), `the message does not say where the ignored copy is (${copy}):\n${said}`);
  assert.match(said.replaceAll(copy, ''), /repositor|worktree|agent/i, `the message does not say why it is not used:\n${said}`);
}

for (const [name, languages] of [['shellcheck', ['shell']], ['bash', ['shell']], ['go', ['go']], ['gofmt', ['go']], ['node', ['typescript']], ['python3', ['python']]]) {
  test(`trusted AC-8: a ${name} found only in the repository's .venv/bin blocks with tool-missing, saying where it is and why it is not used`, () => {
    const repo = project({ languages, files: { 'tsconfig.json': tr.tsconfig(), 'src/a.ts': tr.CLEAN_TS } });
    fs.appendFileSync(path.join(repo, 'src/a.ts'), 'export const b = 2;\n');
    const marker = tr.newMarker();
    const { copy, PATH } = onlyInRepo(repo, name, marker);
    const r = tr.gateFast(repo, { PATH });
    tr.assertNothingRan(marker, `the planted ${name} ran`);
    assert.equal(r.status, 2, r.stderr);
    const missing = tr.findings(r.stderr).filter((l) => l.includes('[toolchain/tool-missing]') && l.includes(name));
    assert.ok(missing.length > 0, `no tool-missing finding for ${name}:\n${r.stderr}`);
    assertExplains(missing.join('\n'), copy);
    if (name === 'python3') {
      assert.match(missing.join('\n'), /3\.10/, 'the message does not name the Python version to install');
      assert.match(missing.join('\n'), /outside the repository/i, 'the message does not say to install Python outside the repository');
    }
  });
}

for (const event of ['PreToolUse', 'Stop', 'SubagentStop', 'SessionStart', 'SubagentStart']) {
  test(`trusted AC-8: with git only in the repository's .venv/bin, the ${event} hook blocks with the same explanation`, () => {
    const repo = project();
    const marker = tr.newMarker();
    const { copy, PATH } = onlyInRepo(repo, 'git', marker);
    const r = tr.hook(event, { cwd: repo, file: inRepo(repo), env: { PATH } });
    tr.assertNothingRan(marker, 'the planted git ran');
    assert.ok(tr.blocked(r), `expected a block, got ${r.decision}: ${r.reason}`);
    assertExplains(r.reason, copy);
  });
}

// --- AC-9: the project's own tools ------------------------------------------------------------

test('trusted AC-9: a full-tier run in an active repository virtualenv runs the Python suite with that interpreter', () => {
  const out = path.join(c.mkTemp('acc-out-'), 'prefix');
  const repo = project({
    languages: ['python'],
    files: { 'tests/test_app.py': `import sys\nimport unittest\n\nimport app\n\n\nclass AppTest(unittest.TestCase):\n    def test_a(self):\n        self.assertEqual(app.a(), 1)\n        with open(${JSON.stringify(out)}, "w") as f:\n            f.write(sys.prefix)\n` },
  });
  const marker = tr.newMarker();
  const bin = tr.plantVirtualenv(path.join(repo, '.venv'), marker);
  const r = tr.gateFull(repo, { PATH: tr.pathWith(bin), VIRTUAL_ENV: path.join(repo, '.venv') });
  assert.equal(r.status, 0, r.stderr);
  assert.ok(fs.existsSync(out), `the suite did not run:\n${r.stderr}`);
  assert.equal(fs.readFileSync(out, 'utf8'), path.join(repo, '.venv'), 'the suite ran with another interpreter');
});

test('trusted AC-9: go test runs the trusted go, and the tests get the user\'s PATH', () => {
  const out = path.join(c.mkTemp('acc-out-'), 'path');
  const repo = project({
    languages: ['go'],
    files: { 'a_test.go': `package svc\n\nimport (\n\t"os"\n\t"testing"\n)\n\nfunc TestA(t *testing.T) {\n\tif err := os.WriteFile(${JSON.stringify(out)}, []byte(os.Getenv("PATH")), 0o600); err != nil {\n\t\tt.Fatal(err)\n\t}\n\tif A() != 1 {\n\t\tt.Fatal("A")\n\t}\n}\n` },
  });
  const marker = tr.newMarker();
  const bin = path.join(repo, '.venv', 'bin');
  for (const t of ['go', 'gofmt', 'git']) tr.plant(bin, t, marker);
  const PATH = tr.pathWith(bin);
  const r = tr.gateFull(repo, { PATH });
  tr.assertNothingRan(marker, 'a planted program ran');
  assert.equal(r.status, 0, r.stderr);
  // go puts its GOROOT/bin first in the PATH of the programs it starts.
  const seen = fs.readFileSync(out, 'utf8');
  assert.ok(seen === PATH || seen.endsWith(`:${PATH}`), `the tests got another PATH than the user's:\n${seen}`);
});

test('trusted AC-9: a test recipe finds its command in the repository\'s .venv/bin', () => {
  const marker = tr.newMarker();
  const lcov = 'SF:src/a.ts\nDA:1,1\nend_of_record\n';
  const repo = project({
    languages: ['go'],
    config: { languages: ['go'], test: { command: ['project-suite'], lcov: 'lcov.info' } },
    files: { '.gitignore': `${FILES['.gitignore']}lcov.info\n` },
  });
  c.write(path.join(repo, '.venv', 'bin', 'project-suite'), `#!/bin/sh\nprintf 'suite ran with %s\\n' "$PATH" >> '${marker}'\nprintf '${lcov.replaceAll('\n', '\\n')}' > lcov.info\n`, 0o755);
  const PATH = tr.pathWith(path.join(repo, '.venv', 'bin'));
  const r = tr.gateFull(repo, { PATH });
  assert.match(tr.ran(marker), /suite ran/, `the recipe's command was not found on the user's PATH:\n${r.stderr}`);
  assert.ok(tr.ran(marker).includes(`suite ran with ${PATH}\n`), `the suite got another PATH:\n${tr.ran(marker)}`);
});

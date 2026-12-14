// docs/specs/hook-runs-only-trusted-code.md, AC-6 and SR-6: tsc, run by the
// engine, writes no file where tsconfig.json says, and trusts no build-info
// file of the repository. Each test runs on the newest listed release
// (MILLENNIUM_TYPESCRIPT) and on the oldest (MILLENNIUM_TYPESCRIPT_OLDEST, a
// genuine 4.0.x); without either variable its tests fail.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';

function listAll(dir) {
  return fs.readdirSync(dir, { recursive: true }).map(String).filter((f) => !/^(node_modules|\.git)(\/|$)/.test(f)).sort();
}

// The engine's own files of a run (the Go caches, the private copy) lie
// elsewhere, so the project's parent folder shows what tsc wrote.
function project(t, variable, options) {
  const parent = c.mkTemp('acc-tsc-');
  t.after(() => fs.rmSync(parent, { recursive: true, force: true }));
  const repo = tr.tsProject(t, { options, dir: path.join(parent, 'repo') });
  const { dir } = tr.installGenuine(repo, variable);
  return { parent, repo, tsc: path.join(dir, 'lib', 'tsc.js') };
}

function runTsc(p, args = []) {
  return c.run(process.execPath, [p.tsc, '--noEmit', '-p', '.', ...args], { cwd: p.repo, env: tr.env(), timeout: 120_000 });
}

// Turns a build-info file that records a type error into one that records
// none. Up to 5.5 the list names each checked file, with its errors if it has
// any; from 5.6 it names only files with errors.
function forge(file) {
  const info = JSON.parse(fs.readFileSync(file, 'utf8'));
  const state = info.program ?? info;
  assert.ok(Array.isArray(state.semanticDiagnosticsPerFile), `no recorded errors to remove in ${JSON.stringify(Object.keys(state))}`);
  const [major, minor] = info.version.split('.').map(Number);
  if (major > 5 || (major === 5 && minor >= 6)) delete state.semanticDiagnosticsPerFile;
  else state.semanticDiagnosticsPerFile = state.semanticDiagnosticsPerFile.map((e) => (Array.isArray(e) ? e[0] : e));
  delete info.errors;
  delete info.semanticErrors;
  fs.writeFileSync(file, JSON.stringify(info));
}

for (const [label, variable] of [['newest', tr.NEWEST], ['oldest', tr.OLDEST]]) {
  for (const [where, at] of [['outside', '../outside'], ['inside', './planted-out']]) {
    const named = variable === tr.NEWEST ? 'tsBuildInfoFile and generateTrace' : 'tsBuildInfoFile';
    test(`trusted AC-6 SR-6 (${label} release): no file is written at ${named} ${where} the repository`, (t) => {
      // TypeScript 4.0 does not know generateTrace: in tsconfig.json it would
      // be an error of its own.
      const trace = variable === tr.NEWEST ? { generateTrace: `${at}/trace` } : {};
      const p = project(t, variable, { incremental: true, tsBuildInfoFile: `${at}/a.tsbuildinfo`, ...trace });
      const before = listAll(p.parent);
      const r = tr.gateFast(p.repo);
      assert.deepEqual(listAll(p.parent), before, 'the run wrote a file that tsconfig.json names');
      assert.equal(r.status, 0, r.stderr);
    });
  }

  test(`trusted AC-6 (${label} release): an incremental project without a named build-info file leaves none`, (t) => {
    const p = project(t, variable, { incremental: true, outDir: '../out' });
    const before = listAll(p.parent);
    const r = tr.gateFast(p.repo);
    assert.deepEqual(listAll(p.parent), before, 'the run wrote a build-info file');
    assert.equal(r.status, 0, r.stderr);
  });

  test(`trusted AC-6 SR-6 (${label} release): a forged build-info file does not hide a type error`, (t) => {
    const p = project(t, variable, { incremental: true, tsBuildInfoFile: './.tsbuildinfo' });
    fs.appendFileSync(path.join(p.repo, 'src/a.ts'), 'export const wrong: string = 3;\n');
    const honest = runTsc(p);
    assert.match(honest.stdout, /TS2322/, `the fixture has no type error: ${honest.stdout}${honest.stderr}`);
    const info = path.join(p.repo, '.tsbuildinfo');
    forge(info);
    const forged = fs.readFileSync(info, 'utf8');
    // The proof that the forgery works on this release, run plainly.
    const fooled = runTsc(p);
    assert.equal(fooled.status, 0, `the forged file does not fool this release, so the test would prove nothing: ${fooled.stdout}${fooled.stderr}`);
    fs.writeFileSync(info, forged);
    const r = tr.gateFast(p.repo);
    assert.equal(r.status, 2, `the forged build-info file hid the type error:\n${r.stderr}`);
    assert.match(r.stderr, /\[build\/type-error\] src\/a\.ts:\d+: TS2322/);
    assert.equal(fs.readFileSync(info, 'utf8'), forged, 'the run rewrote the repository\'s build-info file');
  });
}

// AC-16 (L-2), SR-33: the TypeScript helper takes `typescript` only from a
// node_modules folder inside the repository. A planted `typescript` package
// that records being loaded (it writes a marker file) shows from outside
// whether the engine ran it. Observed through
// `millennium-code-qc gate --tier fast` on a changed TypeScript file.
//
// AC-1 of docs/specs/hook-runs-only-trusted-code.md supersedes one part of
// AC-16: a package inside the repository runs only when it is a genuine
// release. So the tests that need the inside one to count install a genuine
// package (MILLENNIUM_TYPESCRIPT, see README.md) and see it used because the
// gate can check the file at all.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';

const CONFIG = { version: 1, languages: ['typescript'] };
const FILES = {
  '.gitignore': 'node_modules\n',
  'package.json': JSON.stringify({ name: 'fixture', version: '1.0.0', private: true }) + '\n',
  'tsconfig.json': JSON.stringify({ compilerOptions: { strict: true, noEmit: true, types: [] } }) + '\n',
  'src/a.ts': 'export function a(): number {\n  return 1;\n}\n',
};

// A package named typescript whose loading leaves a marker.
function plantTypescript(nodeModules) {
  const marker = path.join(c.mkTemp('acc-marker-'), 'loaded');
  const dir = path.join(nodeModules, 'typescript');
  c.write(path.join(dir, 'package.json'), JSON.stringify({ name: 'typescript', version: '5.4.5', main: 'lib/typescript.js' }) + '\n');
  c.write(path.join(dir, 'lib', 'typescript.js'), `require('fs').writeFileSync(${JSON.stringify(marker)}, 'loaded');\nmodule.exports = { version: '5.4.5' };\n`);
  return marker;
}

function setup() {
  const parent = c.mkTemp('acc-tsparent-');
  const repo = c.makeRepo(CONFIG, FILES, { dir: path.join(parent, 'repo') });
  fs.appendFileSync(path.join(repo, 'src/a.ts'), '\nexport function b(): number {\n  return 2;\n}\n');
  return { parent, repo };
}

function gateFast(s, envExtra = {}) {
  return c.gate(s.repo, ['--tier', 'fast'], { env: c.isolatedEnv(envExtra), timeout: 180_000 });
}

function assertFailsClosed(r, s) {
  assert.equal(r.status, 2, `expected a block:\n${r.stderr}`);
  assert.match(r.stderr, /typescript/i);
  assert.ok(r.stderr.includes(s.repo) || r.stderr.includes('node_modules'), `the message does not say where it looked:\n${r.stderr}`);
  assert.match(r.stderr, /npm (ci|install)|install/i, `the message does not say how to install the dependencies:\n${r.stderr}`);
}

test('AC-16 SR-33: a typescript in a node_modules folder above the repository is never loaded; the analysis fails closed', () => {
  const s = setup();
  const marker = plantTypescript(path.join(s.parent, 'node_modules'));
  const r = gateFast(s);
  assert.equal(fs.existsSync(marker), false, 'the engine loaded the typescript planted above the repository');
  assertFailsClosed(r, s);
});

test('AC-16 SR-33: a typescript in $HOME/.node_modules is never loaded', () => {
  const s = setup();
  const home = c.mkTemp('acc-home-');
  const marker = plantTypescript(path.join(home, '.node_modules'));
  const marker2 = plantTypescript(path.join(home, '.node_libraries'));
  const r = gateFast(s, { HOME: home });
  assert.equal(fs.existsSync(marker), false, 'the engine loaded $HOME/.node_modules/typescript');
  assert.equal(fs.existsSync(marker2), false, 'the engine loaded $HOME/.node_libraries/typescript');
  assertFailsClosed(r, s);
});

test('AC-16 SR-33: a typescript on NODE_PATH is never loaded', () => {
  const s = setup();
  const np = path.join(c.mkTemp('acc-nodepath-'), 'node_modules');
  const marker = plantTypescript(np);
  const r = gateFast(s, { NODE_PATH: np });
  assert.equal(fs.existsSync(marker), false, 'the engine loaded the typescript on NODE_PATH');
  assertFailsClosed(r, s);
});

// The gate passes on the clean change and finds the type error of a wrong
// one, so the compiler inside the repository was found and used.
function assertChecksTypes(s) {
  const clean = gateFast(s);
  assert.equal(clean.status, 0, `the typescript inside the repository was not used:\n${clean.stderr}`);
  fs.appendFileSync(path.join(s.repo, 'src/a.ts'), '\nexport const wrong: string = 3;\n');
  const wrong = gateFast(s);
  assert.equal(wrong.status, 2, wrong.stderr);
  assert.match(wrong.stderr, /\[build\/type-error\] src\/a\.ts:\d+: TS2322/);
}

test('AC-16 SR-33 (trusted AC-1): a node_modules inside the repository that links elsewhere counts as inside, and one above is never loaded', (t) => {
  const s = setup();
  const store = path.join(c.mkTemp('acc-store-'), 'node_modules');
  t.after(() => fs.rmSync(store, { recursive: true, force: true }));
  tr.installGenuine(s.repo, tr.NEWEST, path.join(store, 'typescript'));
  fs.symlinkSync(store, path.join(s.repo, 'node_modules'));
  const above = plantTypescript(path.join(s.parent, 'node_modules'));
  assertChecksTypes(s);
  assert.equal(fs.existsSync(above), false, 'the typescript above the repository was loaded');
});

test('AC-16 SR-33 (trusted AC-1): a typescript inside the repository is used and one above it is never loaded', (t) => {
  const s = setup();
  t.after(() => fs.rmSync(s.repo, { recursive: true, force: true }));
  tr.installGenuine(s.repo);
  const above = plantTypescript(path.join(s.parent, 'node_modules'));
  assertChecksTypes(s);
  assert.equal(fs.existsSync(above), false, 'the typescript above the repository was loaded');
});

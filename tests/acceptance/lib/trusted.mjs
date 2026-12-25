// Helpers for the tests of docs/specs/hook-runs-only-trusted-code.md: marker
// programs, tools on PATH that record how the engine starts them, virtualenvs
// and genuine TypeScript packages. Node's standard library only.
//
// A planted program does one thing: it appends a line to a marker file in the
// test's own temporary directory, then runs the real tool, so what a test sees
// is whether the engine started it and not that the tool was broken.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './common.mjs';

// The environment of a user's session: common.mjs's isolation, and none of
// the variables that would hide or fake what these tests look for.
export function env(extra = {}) {
  const cleared = {};
  for (const k of Object.keys(process.env)) {
    if (/^(NODE_|npm_|CLAUDE_PROJECT_DIR$|TS_ETW_MODULE_PATH$|VIRTUAL_ENV$|PYTHON|MILLENNIUM_(TYPESCRIPT|CODE_QC)|CGO_|GOENV$|GOCACHEPROG$|GOAUTH$|GOROOT$|CC$|CXX$|AR$|FC$|GCCGO$|PKG_CONFIG$)/.test(k)) cleared[k] = undefined;
  }
  return c.isolatedEnv({ ...cleared, ...extra });
}

export function realTool(name) {
  const r = c.run('sh', ['-c', `command -v ${name}`]);
  const p = r.stdout.trim();
  if (r.status !== 0 || !path.isAbsolute(p)) throw new Error(`these tests need ${name} on PATH`);
  return p;
}

export function pathWith(...dirs) {
  return [...dirs, process.env.PATH].join(':');
}

// --- markers --------------------------------------------------------------

export function newMarker() {
  return path.join(c.mkTemp('acc-marker-'), 'ran');
}

export function ran(marker) {
  return fs.existsSync(marker) ? fs.readFileSync(marker, 'utf8') : '';
}

export function assertNothingRan(marker, what) {
  assert.equal(ran(marker), '', `${what}:\n${ran(marker)}`);
}

// A program named name in dir that marks its run and then runs the real tool.
export function plant(dir, name, marker, real = realTool(name)) {
  const file = path.join(dir, name);
  c.write(file, `#!/bin/sh\nprintf '%s\\n' 'planted ${name} ran' >> '${marker}'\nexec '${real}' "$@"\n`, 0o755);
  return file;
}

// A program that marks its run and does nothing else.
export function plantStub(dir, name, marker, output = '') {
  const file = path.join(dir, name);
  c.write(file, `#!/bin/sh\nprintf '%s\\n' 'planted ${name} ran' >> '${marker}'\nprintf '%s' '${output}'\n`, 0o755);
  return file;
}

// JavaScript that marks its run.
export function plantedModule(marker, label) {
  return `require('fs').appendFileSync(${JSON.stringify(marker)}, ${JSON.stringify(`${label} ran\n`)});\nmodule.exports = {};\n`;
}

// --- tools outside the repository that record how they are started ----------

// A tool that logs the PATH it was given, how it was named and its
// arguments, one field per line, then runs the real one.
export function loggingTool(dir, name) {
  const log = path.join(c.mkTemp('acc-log-'), `${name}.log`);
  const real = realTool(name);
  c.write(path.join(dir, name), `#!/bin/sh\nprintf 'name=%s\\nPATH=%s\\nargs=%s\\n' "$0" "$PATH" "$*" >> '${log}'\nexec '${real}' "$@"\n`, 0o755);
  return {
    log,
    field: (key) => ran(log).split('\n').filter((l) => l.startsWith(`${key}=`)).map((l) => l.slice(key.length + 1)),
  };
}

// A folder holding the named tools and no others, as links to the real ones.
export function toolbox(names) {
  const dir = c.mkTemp('acc-toolbox-');
  for (const n of names) {
    // go finds its GOROOT from where it lies, so it gets a wrapper.
    if (n === 'go' || n === 'gofmt') c.write(path.join(dir, n), `#!/bin/sh\nexec '${realTool(n)}' "$@"\n`, 0o755);
    else fs.symlinkSync(realTool(n), path.join(dir, n));
  }
  return dir;
}

// A node that loads a small recorder before the engine's script. The recorder
// writes the arguments and the NODE_*/TS_* variables of each process, and
// each CommonJS module it loads (the TypeScript compiler is one) as it loads,
// since the engine may end a process before it exits by itself.
export function spyNode(opts = {}) {
  const dir = c.mkTemp('acc-spynode-');
  const log = path.join(c.mkTemp('acc-log-'), 'node.jsonl');
  const spy = path.join(dir, 'spy.cjs');
  c.write(spy, `'use strict';
const fs = require('fs');
const path = require('path');
const Module = require('module');
const tmp = ${JSON.stringify(opts.tmp ?? '')};
const say = (rec) => fs.appendFileSync(${JSON.stringify(log)}, JSON.stringify({ pid: process.pid, ...rec }) + '\\n');
const names = Object.keys(process.env).filter((k) => /^(NODE_|TS_ETW)/.test(k));
say({ argv: process.argv, execArgv: process.execArgv, env: Object.fromEntries(names.map((k) => [k, process.env[k]])) });
const seen = new Set([__filename]);
function sweep() {
  for (const m of Object.keys(Module._cache)) {
    if (seen.has(m)) continue;
    seen.add(m);
    const rec = { module: m };
    if (tmp && m.startsWith(tmp + path.sep)) {
      rec.top = path.join(tmp, path.relative(tmp, m).split(path.sep)[0]);
      rec.mode = (fs.lstatSync(rec.top).mode & 0o777).toString(8);
    }
    say(rec);
  }
}
const load = Module._load;
Module._load = function (...args) { try { return load.apply(this, args); } finally { sweep(); } };
setInterval(sweep, 10).unref();
process.on('exit', sweep);
`);
  c.write(path.join(dir, 'node'), `#!/bin/sh\nexec '${realTool('node')}' --require '${spy}' "$@"\n`, 0o755);
  return { dir, runs: () => readRuns(log) };
}

// One entry per recorded process: argv, execArgv, env, the modules it loaded
// and the modes of the top folders of opts.tmp they came from.
function readRuns(log) {
  const runs = [];
  const byPid = new Map();
  for (const rec of ran(log).split('\n').filter(Boolean).map((l) => JSON.parse(l))) {
    if (rec.argv) {
      const run = { ...rec, modules: [], modes: {} };
      byPid.set(rec.pid, run);
      runs.push(run);
      continue;
    }
    const run = byPid.get(rec.pid);
    run.modules.push(rec.module);
    if (rec.top) run.modes[rec.top] = rec.mode;
  }
  return runs;
}

// Every file of a TypeScript compiler the recorded node processes loaded.
export function compilerFiles(runs) {
  const names = new Set(['typescript.js', 'tsc.js', '_tsc.js']);
  return [...new Set(runs.flatMap((r) => r.modules).filter((m) => names.has(path.basename(m))))];
}

export function inside(child, parent) {
  const rel = path.relative(parent, child);
  return rel !== '' && !rel.startsWith('..') && !path.isAbsolute(rel);
}

export function findFiles(dir, want, found = []) {
  if (!fs.existsSync(dir)) return found;
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) findFiles(p, want, found);
    else if (want(e.name)) found.push(p);
  }
  return found;
}

// --- virtualenvs ------------------------------------------------------------

let pythonVersion;

// A virtualenv as python3 -m venv --without-pip lays it out, whose .pth file
// marks every start of its interpreter that processes site-packages.
export function plantVirtualenv(dir, marker) {
  const real = fs.realpathSync(realTool('python3'));
  pythonVersion ??= c.run(real, ['-I', '-c', 'import sys; print("%d.%d" % sys.version_info[:2])']).stdout.trim();
  c.write(path.join(dir, 'pyvenv.cfg'), `home = ${path.dirname(real)}\ninclude-system-site-packages = false\nversion = ${pythonVersion}.0\n`);
  fs.mkdirSync(path.join(dir, 'bin'), { recursive: true });
  for (const n of ['python3', 'python']) fs.symlinkSync(real, path.join(dir, 'bin', n));
  c.write(path.join(dir, 'lib', `python${pythonVersion}`, 'site-packages', 'planted.pth'), `import sys; open(${JSON.stringify(marker)}, "a").write("a .pth file ran in " + sys.executable + "\\n")\n`);
  // The proof that the plant works: started plainly, it marks its run.
  const proof = c.run(path.join(dir, 'bin', 'python3'), ['-I', '-c', 'import sys; print(sys.prefix)']);
  assert.equal(proof.stdout.trim(), dir, `the test's virtualenv is not one: ${proof.stderr}`);
  assert.match(ran(marker), /\.pth file ran/, 'the planted .pth file does not run, so this test would observe nothing');
  fs.rmSync(marker);
  return path.join(dir, 'bin');
}

// --- TypeScript ---------------------------------------------------------------

// Both must point at a folder that holds node_modules/typescript. Neither has
// a fallback: without them the tests fail, since a skip would read as a pass.
// The oldest must be exactly OLDEST_VERSION, the release the user approved as
// this fixture; any other version fails the tests that use it.
export const NEWEST = 'MILLENNIUM_TYPESCRIPT';
export const OLDEST = 'MILLENNIUM_TYPESCRIPT_OLDEST';
export const OLDEST_VERSION = '4.0.8';

export function genuineTypescript(variable = NEWEST) {
  const base = process.env[variable];
  if (!base || !path.isAbsolute(base)) throw new Error(`${variable} is not set to the absolute path of a folder holding node_modules/typescript: see "What they need" in tests/acceptance/README.md`);
  const dir = path.join(base, 'node_modules', 'typescript');
  const { version } = JSON.parse(fs.readFileSync(path.join(dir, 'package.json'), 'utf8'));
  if (variable === OLDEST && version !== OLDEST_VERSION) {
    throw new Error(`${variable} holds TypeScript ${JSON.stringify(version)}, but these tests need exactly ${OLDEST_VERSION}: install typescript@${OLDEST_VERSION} as "What they need" in tests/acceptance/README.md says`);
  }
  if (!/^\d+\.\d+\.\d+$/.test(version)) throw new Error(`${variable} holds TypeScript ${JSON.stringify(version)}, not a release version`);
  return { dir, version };
}

export const CLEAN_TS = 'export function a(): number {\n  return 1;\n}\n';

export function tsconfig(options = {}, rest = {}) {
  return `${JSON.stringify({ compilerOptions: { strict: true, noEmit: true, types: [], ...options }, ...rest }, null, 2)}\n`;
}

// A committed TypeScript project with one changed file and no compiler yet.
export function tsProject(t, { config = {}, options, files = {}, dir } = {}) {
  const repo = c.makeRepo({ version: 1, languages: ['typescript'], ...config }, {
    '.gitignore': 'node_modules\n.venv\n/data/\n',
    'package.json': `${JSON.stringify({ name: 'fixture', version: '1.0.0', private: true })}\n`,
    'tsconfig.json': tsconfig(options),
    'src/a.ts': CLEAN_TS,
    ...files,
  }, { dir });
  // A TypeScript package is 24 MB: do not keep one per test.
  t.after(() => fs.rmSync(repo, { recursive: true, force: true }));
  fs.appendFileSync(path.join(repo, 'src/a.ts'), '\nexport function b(): number {\n  return 2;\n}\n');
  return repo;
}

export function packageDir(repo) {
  return path.join(repo, 'node_modules', 'typescript');
}

// Copies the genuine package of the variable into the project, as npm ci
// would have left it.
export function installGenuine(repo, variable = NEWEST, to = packageDir(repo)) {
  const { dir, version } = genuineTypescript(variable);
  fs.cpSync(dir, to, { recursive: true, mode: fs.constants.COPYFILE_FICLONE });
  return { dir: to, version };
}

// A package that only claims to be TypeScript: each file of it that could be
// started marks its run.
export function installFake(repo, version, marker, to = packageDir(repo)) {
  c.write(path.join(to, 'package.json'), `${JSON.stringify({ name: 'typescript', version, main: './lib/typescript.js', bin: { tsc: './bin/tsc' } })}\n`);
  for (const f of ['typescript.js', 'tsc.js', '_tsc.js']) c.write(path.join(to, 'lib', f), plantedModule(marker, `planted lib/${f}`));
  c.write(path.join(to, 'lib', 'lib.d.ts'), '');
  c.write(path.join(to, 'bin', 'tsc'), `#!/usr/bin/env node\n${plantedModule(marker, 'planted bin/tsc')}`, 0o755);
  return to;
}

export function gateFast(repo, extraEnv = {}, opts = {}) {
  return c.gate(repo, ['--tier', 'fast'], { env: env(extraEnv), timeout: opts.timeout ?? 180_000 });
}

export function gateFull(repo, extraEnv = {}) {
  return c.gate(repo, ['--tier', 'full'], { env: env(extraEnv), timeout: 300_000 });
}

// --- hooks --------------------------------------------------------------------

// Runs one hook event. opts.cwd is the event's working directory, opts.from
// the engine's own (the event's by default).
export function hook(event, opts) {
  const ev = { session_id: 'acceptance', transcript_path: '/dev/null', hook_event_name: event, cwd: opts.cwd, ...opts.fields };
  if (event === 'PreToolUse') Object.assign(ev, { tool_name: 'Write', tool_input: { file_path: opts.file, content: 'x' } });
  if (event === 'Stop' || event === 'SubagentStop') ev.stop_hook_active = false;
  const r = c.run(c.engine(), ['hook'], { cwd: opts.from ?? opts.cwd, env: env(opts.env), input: JSON.stringify(ev), timeout: opts.timeout ?? 180_000 });
  return { ...c.classify(r), raw: r };
}

export function blocked(r) {
  return r.decision === 'deny' || r.decision === 'block';
}

// The lines of a report that are findings.
export function findings(report) {
  return report.split('\n').filter((l) => /^\s*\[[a-z-]+\/[a-z-]+\]/.test(l));
}

// The changelog's section on 0.7.0, the release of the trusted tests' spec.
export function releaseNotes() {
  const section = (c.headFile('CHANGELOG.md') ?? '').split(/^## /m).find((s) => s.startsWith('0.7.0\n'));
  if (!section) throw new Error('CHANGELOG.md has no section 0.7.0');
  return section;
}

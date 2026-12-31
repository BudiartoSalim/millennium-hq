// docs/specs/hook-runs-only-trusted-code.md, AC-10 and SR-9: the launcher
// takes its own tools from a fixed list of system folders, never from PATH,
// and passes the user's PATH on to the engine unchanged. Each test installs
// this checkout's launcher in a throwaway plugin folder whose lock names a
// stand-in engine that prints the PATH it got. Nothing is downloaded: the
// download tests point the proxy at a local port that closes every
// connection at once, so the download fails at once on any machine.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';

const LAUNCHER = path.join(c.repoRoot, 'plugin', 'scripts', 'millennium-code-qc');
const LOCK = path.join(c.repoRoot, 'plugin', 'code-qc.lock');

// Whatever a shell script may use to find, check and fetch a release.
const PLANTED = [
  'sha256sum', 'shasum', 'openssl', 'uname', 'curl', 'wget', 'sh', 'bash', 'env', 'cat', 'cut', 'sed', 'awk', 'grep', 'tr', 'head', 'tail',
  'mkdir', 'mktemp', 'mv', 'cp', 'rm', 'ln', 'ls', 'chmod', 'dirname', 'basename', 'readlink', 'realpath', 'id', 'date', 'sleep', 'test', 'printf', 'command',
];

const PLATFORM = `${process.platform}-${{ x64: 'amd64' }[process.arch] ?? process.arch}`;

function plugin({ cached = true } = {}) {
  const dir = c.mkTemp('acc-plugin-');
  c.write(path.join(dir, 'scripts', 'millennium-code-qc'), fs.readFileSync(LAUNCHER), 0o755);
  const lock = fs.readFileSync(LOCK, 'utf8');
  const version = lock.match(/^version (\S+)$/m)[1];
  const fake = '#!/bin/sh\nprintf \'PATH=%s\\nargs=%s\\n\' "$PATH" "$*"\n';
  const sha = crypto.createHash('sha256').update(fake).digest('hex');
  const changed = lock.replace(new RegExp(`^sha256 ${PLATFORM} .*$`, 'm'), `sha256 ${PLATFORM} ${sha}`);
  assert.ok(changed.includes(sha), `plugin/code-qc.lock has no line for ${PLATFORM}`);
  c.write(path.join(dir, 'code-qc.lock'), changed);
  const binary = path.join(dir, '.code-qc', version, `millennium-code-qc-${PLATFORM}`);
  if (cached) c.write(binary, fake, 0o755);
  return { dir, launcher: path.join(dir, 'scripts', 'millennium-code-qc'), binary };
}

// hooks.json starts the launcher with /bin/sh.
function launch(p, extra) {
  return c.run('/bin/sh', [p.launcher, 'hook', '--flag'], { cwd: p.dir, env: tr.env(extra), input: '', timeout: 60_000 });
}

function plantedPath(marker) {
  const dir = c.mkTemp('acc-planted-');
  for (const t of PLANTED) if (c.hasCommand(t)) tr.plant(dir, t, marker, ['test', 'printf', 'command'].includes(t) ? '/bin/true' : tr.realTool(t));
  return dir;
}

test('trusted AC-10 SR-9: tools planted first on PATH do not run, and the engine gets the user\'s PATH unchanged', () => {
  const p = plugin();
  const marker = tr.newMarker();
  // Relative and empty entries included: the engine is the one to judge them.
  const PATH = `${plantedPath(marker)}:relative/bin::${process.env.PATH}:`;
  const r = launch(p, { PATH });
  tr.assertNothingRan(marker, 'the launcher ran a planted tool');
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.stdout, `PATH=${PATH}\nargs=hook --flag\n`);
});

test('trusted AC-10 SR-9: the launcher needs nothing from PATH, even when it names no system folder', () => {
  const p = plugin();
  const PATH = c.mkTemp('acc-emptypath-');
  const r = launch(p, { PATH });
  assert.equal(r.status, 0, `the launcher looked on PATH for its tools:\n${r.stderr}`);
  assert.equal(r.stdout, `PATH=${PATH}\nargs=hook --flag\n`);
});

test('trusted AC-10 SR-9: a planted sha256sum that approves anything does not let a changed engine run', () => {
  const p = plugin();
  const expected = fs.readFileSync(path.join(p.dir, 'code-qc.lock'), 'utf8').match(new RegExp(`^sha256 ${PLATFORM} (\\S+)$`, 'm'))[1];
  const ran = tr.newMarker();
  fs.writeFileSync(p.binary, `#!/bin/sh\necho changed >> '${ran}'\n`);
  const marker = tr.newMarker();
  const dir = c.mkTemp('acc-planted-');
  for (const t of ['sha256sum', 'shasum']) tr.plantStub(dir, t, marker, `${expected}  ${p.binary}`);
  const r = launch(p, { PATH: tr.pathWith(dir) });
  tr.assertNothingRan(marker, 'the launcher asked a planted tool for the hash');
  tr.assertNothingRan(ran, 'the launcher ran an engine that does not match its lock');
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /does not match/);
});

test('trusted AC-10 SR-9: a planted curl does not run when the release must be downloaded', async () => {
  const p = plugin({ cached: false });
  const marker = tr.newMarker();
  // A proxy that accepts and closes every connection at once: the download
  // fails at once, whatever the machine does with a connection to a closed
  // port — some environments drop it instead of refusing it, and the
  // launcher would then wait out curl's --max-time. The launcher runs with
  // runAsync, so this process keeps serving the proxy while it runs.
  const blocker = net.createServer((conn) => conn.destroy());
  await new Promise((resolve) => blocker.listen(0, '127.0.0.1', resolve));
  const proxy = `http://127.0.0.1:${blocker.address().port}`;
  let r;
  try {
    r = await c.runAsync('/bin/sh', [p.launcher, 'hook', '--flag'], {
      cwd: p.dir,
      env: tr.env({ PATH: tr.pathWith(plantedPath(marker)), https_proxy: proxy, HTTPS_PROXY: proxy, ALL_PROXY: proxy, all_proxy: proxy, NO_PROXY: undefined, no_proxy: undefined }),
      input: '',
      timeout: 60_000,
    });
  } finally {
    blocker.close();
  }
  tr.assertNothingRan(marker, 'the launcher ran a planted tool');
  assert.equal(r.status, 2, `expected a block, since nothing can be downloaded:\n${r.stdout}${r.stderr}`);
});

test('trusted AC-10: with MILLENNIUM_CODE_QC set, planted tools do not run and the engine gets the user\'s PATH unchanged', () => {
  const p = plugin();
  const marker = tr.newMarker();
  const PATH = `${plantedPath(marker)}:.::${process.env.PATH}`;
  const r = launch(p, { PATH, MILLENNIUM_CODE_QC: p.binary });
  tr.assertNothingRan(marker, 'the launcher ran a planted tool');
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.stdout, `PATH=${PATH}\nargs=hook --flag\n`);
});

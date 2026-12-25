// Shared helpers for the black-box acceptance tests: temporary repositories
// with git's global and system config isolated, the engine built by run.sh,
// the eval harness's command line, and a fake chat-completion endpoint.
// Node's standard library only.
import { spawn, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

// The checkout under test: this one, or ACCEPTANCE_REPO_ROOT (an absolute
// path) to run the tests against another copy of the repository.
export const repoRoot = process.env.ACCEPTANCE_REPO_ROOT || path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..', '..');

// The rules directory every opted-in fixture needs, spelled once.
export const RULES_DIR = '.' + 'millennium';

export function engine() {
  const e = process.env.ACCEPTANCE_ENGINE;
  if (!e || !path.isAbsolute(e) || !fs.existsSync(e)) {
    throw new Error('ACCEPTANCE_ENGINE is not set to a built engine: run the tests with bash tests/acceptance/run.sh');
  }
  return e;
}

export function tmpBase() {
  return process.env.TMPDIR || os.tmpdir();
}

export function mkTemp(prefix = 'acc-') {
  return fs.realpathSync(fs.mkdtempSync(path.join(tmpBase(), prefix)));
}

// The environment every git and engine call gets: no global or system git
// config, a private plugin data folder and local-config folder, so nothing
// of the user's machine takes part.
export function isolatedEnv(extra = {}) {
  const scratch = mkTemp('acc-env-');
  const env = { ...process.env };
  for (const k of Object.keys(env)) {
    if (k.startsWith('GIT_') || k === 'GOFLAGS' || k === 'MILLENNIUM_STATE_DIR' || k === 'MILLENNIUM_AGENT' || k === 'MILLENNIUM_AGENT_ID') delete env[k];
  }
  Object.assign(env, {
    GIT_CONFIG_GLOBAL: '/dev/null',
    GIT_CONFIG_NOSYSTEM: '1',
    GIT_AUTHOR_NAME: 'acceptance',
    GIT_AUTHOR_EMAIL: 'acceptance@example.invalid',
    GIT_COMMITTER_NAME: 'acceptance',
    GIT_COMMITTER_EMAIL: 'acceptance@example.invalid',
    CLAUDE_PLUGIN_DATA: path.join(scratch, 'plugin-data'),
    MILLENNIUM_LOCAL_DIR: path.join(scratch, 'local'),
    GOTOOLCHAIN: 'local',
  });
  fs.mkdirSync(env.CLAUDE_PLUGIN_DATA);
  fs.mkdirSync(env.MILLENNIUM_LOCAL_DIR);
  Object.assign(env, extra);
  // An extra value of undefined removes the variable.
  for (const [k, v] of Object.entries(env)) if (v === undefined) delete env[k];
  return env;
}

export function run(cmd, args, opts = {}) {
  const r = spawnSync(cmd, args, {
    cwd: opts.cwd,
    env: opts.env ?? isolatedEnv(),
    input: opts.input,
    encoding: 'utf8',
    timeout: opts.timeout ?? 300_000,
    maxBuffer: 256 * 1024 * 1024,
    killSignal: 'SIGKILL',
  });
  if (r.error && r.error.code !== 'ETIMEDOUT') throw r.error;
  return { status: r.status, stdout: r.stdout ?? '', stderr: r.stderr ?? '', signal: r.signal, timedOut: r.error?.code === 'ETIMEDOUT' };
}

// Async variant: needed whenever this process must keep serving (a fake
// endpoint) while the child runs.
export function runAsync(cmd, args, opts = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(cmd, args, { cwd: opts.cwd, env: opts.env ?? isolatedEnv(), stdio: ['pipe', 'pipe', 'pipe'] });
    let stdout = '';
    let stderr = '';
    let timedOut = false;
    const timer = setTimeout(() => { timedOut = true; child.kill('SIGKILL'); }, opts.timeout ?? 120_000);
    child.stdout.setEncoding('utf8').on('data', (d) => { stdout += d; });
    child.stderr.setEncoding('utf8').on('data', (d) => { stderr += d; });
    child.on('error', reject);
    child.on('close', (status, signal) => { clearTimeout(timer); resolve({ status, signal, stdout, stderr, timedOut }); });
    if (opts.input !== undefined) child.stdin.end(opts.input); else child.stdin.end();
  });
}

export function git(cwd, args, env) {
  const r = run('git', args, { cwd, env: env ?? isolatedEnv() });
  if (r.status !== 0) throw new Error(`git ${args.join(' ')} failed in ${cwd}: ${r.stderr}`);
  return r.stdout;
}

export function write(file, content, mode) {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, content);
  if (mode !== undefined) fs.chmodSync(file, mode);
}

// A committed, opted-in repository with the given config and files.
export function makeRepo(config, files = {}, opts = {}) {
  const dir = opts.dir ?? path.join(mkTemp('acc-repo-'), 'repo');
  fs.mkdirSync(dir, { recursive: true });
  const env = isolatedEnv();
  git(dir, ['init', '-q', '-b', 'main'], env);
  write(path.join(dir, RULES_DIR, 'config.json'), JSON.stringify(config, null, 2) + '\n');
  for (const [rel, content] of Object.entries(files)) write(path.join(dir, rel), content);
  git(dir, ['add', '-A'], env);
  git(dir, ['commit', '-q', '-m', 'base'], env);
  return dir;
}

export const SHELL_CONFIG = { version: 1, languages: ['shell'], shell: { lint: 'off' } };

export const GO_MOD = 'module example.com/svc\n\ngo 1.24\n';

// --- a go that shows which go commands ran ---------------------------------

// A go to put first on PATH, which logs each start and runs the installed go.
// The engine runs go vet and go test not through PATH but as <GOROOT>/bin/go
// of the toolchain the trusted go picks (`go env -json GOROOT GOVERSION`,
// hook-runs-only-trusted-code.md SR-11d and SR-11e). So this go answers that
// one call with GOROOT set to a copy of the installed GOROOT, outside every
// repository, whose bin/go logs each start too and runs the installed go;
// every other call it passes on unchanged, so all else go reports stays the
// installed go's. calls() is the arguments of every start of either, in
// order: a go command shows up there whichever of the two the engine runs.
//
// body(go) gives the shell lines both run after logging, in place of
// `exec <go> "$@"`, for a test that does more than log (go is the absolute
// path of the go to run).
export function loggingGo({ body = (go) => `exec '${go}' "$@"\n` } = {}) {
  const real = run('sh', ['-c', 'command -v go']).stdout.trim();
  if (!path.isAbsolute(real)) throw new Error('these tests need go on PATH');
  const installed = run(real, ['env', 'GOROOT'], { env: isolatedEnv({ GOENV: 'off', GOROOT: undefined, GOFLAGS: undefined }) }).stdout.trim();
  if (!path.isAbsolute(installed)) throw new Error(`go env GOROOT gave no absolute path: ${installed}`);
  const log = path.join(mkTemp('acc-log-'), 'go.log');
  const root = mkTemp('acc-goroot-');
  for (const e of fs.readdirSync(installed)) if (e !== 'bin') fs.symlinkSync(path.join(installed, e), path.join(root, e));
  write(path.join(root, 'bin', 'go'), `#!/bin/sh\nprintf 'pinned\\t%s\\n' "$*" >> '${log}'\n${body(path.join(installed, 'bin', 'go'))}`, 0o755);
  fs.symlinkSync(path.join(installed, 'bin', 'gofmt'), path.join(root, 'bin', 'gofmt'));
  const bin = mkTemp('acc-gobin-');
  write(path.join(bin, 'go'), `#!/bin/sh
printf 'path\\t%s\\n' "$*" >> '${log}'
if [ "$#" = 4 ] && [ "$1" = env ] && [ "$2" = -json ] && [ -z "\${GOROOT:-}" ]; then
  case "$3 $4" in
  'GOROOT GOVERSION'|'GOVERSION GOROOT') GOROOT='${root}' exec '${real}' "$@" ;;
  esac
fi
${body(real)}`, 0o755);
  const lines = () => (fs.existsSync(log) ? fs.readFileSync(log, 'utf8') : '').split('\n').filter(Boolean).map((l) => [l.slice(0, l.indexOf('\t')), l.slice(l.indexOf('\t') + 1)]);
  return {
    bin,
    reset: () => fs.rmSync(log, { force: true }),
    calls: () => lines().map(([, args]) => args),
  };
}

// --- engine hook protocol ------------------------------------------------

export function hookEvent(cwd, toolName, toolInput, extra = {}) {
  return { session_id: 'acceptance', transcript_path: '/dev/null', hook_event_name: 'PreToolUse', cwd, tool_name: toolName, tool_input: toolInput, ...extra };
}

// Runs one PreToolUse event and returns { decision: 'allow'|'deny'|'block', reason, ... }.
export function preToolUse(cwd, toolName, toolInput, opts = {}) {
  const ev = hookEvent(cwd, toolName, toolInput, opts.extra);
  const start = Date.now();
  const r = run(engine(), ['hook'], { cwd, env: opts.env ?? isolatedEnv(opts.envExtra), input: JSON.stringify(ev), timeout: opts.timeout ?? 60_000 });
  const ms = Date.now() - start;
  return { ...classify(r), ms, raw: r };
}

export function classify(r) {
  if (r.timedOut) return { decision: 'timeout', reason: '' };
  if (r.status === 2) return { decision: 'block', reason: r.stderr + r.stdout };
  if (r.status !== 0) return { decision: `exit-${r.status}`, reason: r.stderr + r.stdout };
  const out = r.stdout.trim();
  if (out === '') return { decision: 'allow', reason: r.stderr };
  let j;
  try { j = JSON.parse(out); } catch { return { decision: 'unparsed', reason: out }; }
  const h = j.hookSpecificOutput ?? {};
  const d = h.permissionDecision ?? j.decision;
  if (d === 'deny' || d === 'block') return { decision: 'deny', reason: String(h.permissionDecisionReason ?? j.reason ?? '') };
  return { decision: 'allow', reason: String(h.permissionDecisionReason ?? j.reason ?? ''), json: j };
}

export function bash(cwd, command, opts = {}) {
  return preToolUse(cwd, 'Bash', { command }, opts);
}

export function gate(cwd, args = [], opts = {}) {
  const env = opts.env ?? isolatedEnv(opts.envExtra);
  return run(engine(), ['gate', ...args], { cwd, env, timeout: opts.timeout ?? 600_000 });
}

// --- eval harness ---------------------------------------------------------

export const harnessMain = path.join(repoRoot, 'evals', 'src', 'main.ts');

export function harness(args, opts = {}) {
  return runAsync(process.execPath, [harnessMain, ...args], { cwd: opts.cwd ?? repoRoot, env: opts.env ?? isolatedEnv(opts.envExtra), timeout: opts.timeout ?? 120_000 });
}

export function completion(content) {
  return {
    id: 'chatcmpl-acceptance',
    object: 'chat.completion',
    created: 0,
    model: 'fake',
    choices: [{ index: 0, message: { role: 'assistant', content }, finish_reason: 'stop' }],
    usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 },
  };
}

// A local OpenAI-compatible endpoint. `respond(req, body, n)` returns
// { status, json } or { status, text } or 'hang'.
export async function fakeEndpoint(respond) {
  const requests = [];
  const sockets = new Set();
  const server = http.createServer((req, res) => {
    let body = '';
    req.setEncoding('utf8');
    req.on('data', (d) => { body += d; });
    req.on('end', () => {
      requests.push({ method: req.method, url: req.url, headers: req.headers, body });
      const r = respond(req, body, requests.length - 1, res);
      if (r === 'hang') return;
      res.writeHead(r.status ?? 200, { 'content-type': 'application/json' });
      res.end(r.json !== undefined ? JSON.stringify(r.json) : (r.text ?? ''));
    });
  });
  server.on('connection', (s) => { sockets.add(s); s.on('close', () => sockets.delete(s)); });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const { port } = server.address();
  return {
    url: `http://127.0.0.1:${port}`,
    port,
    requests,
    close: () => new Promise((resolve) => { for (const s of sockets) s.destroy(); server.close(() => resolve()); }),
  };
}

// Runs one case once against replies served in order, and returns the
// harness result with the parsed JSON report.
export async function runCaseWithReplies(caseName, replies, opts = {}) {
  const ep = await fakeEndpoint((req, body, n) => {
    const r = replies[Math.min(n, replies.length - 1)];
    if (typeof r === 'string') return { json: completion(r) };
    return r;
  });
  try {
    const args = ['--endpoint', ep.url, '--model', opts.model ?? 'fake', '--case', caseName, '--runs', String(opts.runs ?? replies.length), '--format', 'json', '--timeout', String(opts.timeout ?? 30)];
    const r = await harness(args, { envExtra: opts.envExtra });
    let report;
    try { report = JSON.parse(r.stdout); } catch { report = undefined; }
    return { ...r, report, requests: ep.requests };
  } finally {
    await ep.close();
  }
}

// --- reading reports without depending on more of their shape than the
// docs give: cases[].runs[], each case named, each check named with a pass.

export function caseOf(report, name) {
  const c = (report?.cases ?? []).find((x) => x.name === name || x.case === name);
  if (!c) throw new Error(`report has no case ${name}: ${JSON.stringify(Object.keys(report ?? {}))}`);
  return c;
}

// Per-run pass flags of one check, from whatever per-run check list the
// report carries (an array of {name, pass} or an object name -> pass).
export function runChecks(run) {
  const out = {};
  const c = run.checks ?? run.results ?? [];
  if (Array.isArray(c)) for (const x of c) out[x.name] = Boolean(x.pass ?? x.passed ?? x.ok);
  else for (const [k, v] of Object.entries(c)) out[k] = typeof v === 'object' ? Boolean(v.pass ?? v.passed ?? v.ok) : Boolean(v);
  return out;
}

export function checkPassed(report, caseName, checkName, runIndex = 0) {
  const c = caseOf(report, caseName);
  const flags = runChecks(c.runs[runIndex]);
  if (!(checkName in flags)) throw new Error(`run ${runIndex} of ${caseName} has no check ${checkName}: ${JSON.stringify(c.runs[runIndex]).slice(0, 2000)}`);
  return flags[checkName];
}

// Every per-run pass flag of a report, as "case/run/check" -> bool.
export function passFlags(report) {
  const out = {};
  for (const c of report.cases ?? []) {
    const name = c.name ?? c.case;
    (c.runs ?? []).forEach((r, i) => {
      for (const [k, v] of Object.entries(runChecks(r))) out[`${name}/${i}/${k}`] = v;
    });
  }
  return out;
}

export function headFile(rel) {
  const r = run('git', ['-c', 'core.fsmonitor=false', 'show', `HEAD:${rel}`], { cwd: repoRoot });
  if (r.status !== 0) return undefined;
  return r.stdout;
}

// A file that must be there at the head commit.
export function committed(rel) {
  const text = headFile(rel);
  if (!text) throw new Error(`${rel} is not committed`);
  return text;
}

export function headList(dir) {
  const r = run('git', ['-c', 'core.fsmonitor=false', 'ls-tree', '--name-only', 'HEAD', dir.endsWith('/') ? dir : dir + '/'], { cwd: repoRoot });
  if (r.status !== 0) return [];
  return r.stdout.split('\n').filter(Boolean);
}

export function hasCommand(name) {
  return spawnSync('sh', ['-c', `command -v ${name}`], { encoding: 'utf8' }).status === 0;
}

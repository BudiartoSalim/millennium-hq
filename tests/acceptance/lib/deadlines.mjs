// Helpers for the tests of "Hooks never wait without end" in
// docs/specs/hook-runs-only-trusted-code.md (SR-22 to SR-24): named pipes in
// test repositories, hook runs that can be killed from outside, and a look at
// the processes a run left behind. Node's standard library only; Linux only
// for the process look (it reads /proc).
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './common.mjs';
import * as tr from './trusted.mjs';

// The harness timeouts of plugin/hooks/hooks.json and the hook budgets of
// SR-22a, in milliseconds.
export const STOP_TIMEOUT_MS = 600_000;
export const STOP_BUDGET_MS = 540_000;
export const GUARD_BUDGET_MS = 20_000;
// What SR-22c allows past a budget: the wait delay of about 2 s, and some
// slack for a loaded machine.
export const PAST_BUDGET_MS = 5_000;

// The slow tests wait out the Stop budget of 540 s; they run only on request.
export const SLOW = process.env.ACCEPTANCE_SLOW === '1';
export const SLOW_SKIP = SLOW ? false : 'waits out the 540 s Stop budget: set ACCEPTANCE_SLOW=1 to run it';

// A credential-shaped line, a hygiene finding of the fast tier, assembled at
// run time so this file holds none.
export const SECRET_LINE = 'aws_access_key_id = ' + 'AKIA' + 'Q7ZK3M5N2P4R6T8V' + '\n';

// Makes a named pipe at file, which must lie in a test repository under the
// test's temporary folder. An existing file there is replaced.
export function fifo(file) {
  assert.ok(file.startsWith(c.tmpBase() + path.sep) || file.startsWith(fs.realpathSync(c.tmpBase()) + path.sep), `refusing to make a pipe outside the temporary folder: ${file}`);
  fs.rmSync(file, { force: true });
  execFileSync('mkfifo', [file]);
  return file;
}

// An opted-in shell repository with a committed README, in a folder of its
// own (repo's parent) that holds nothing else of other tests.
export function shellRepo(files = {}) {
  return c.makeRepo(c.SHELL_CONFIG, { 'README.md': 'fixture\n', ...files });
}

// The same environment for every hook of one test, so that the counter of
// blocked Stops (kept in the plugin data folder) carries over.
export function sessionEnv(extra = {}) {
  return {
    CLAUDE_PLUGIN_DATA: c.mkTemp('acc-plugin-data-'),
    MILLENNIUM_LOCAL_DIR: c.mkTemp('acc-local-'),
    ...extra,
  };
}

export function event(name, opts) {
  const ev = { session_id: 'acceptance', transcript_path: '/dev/null', hook_event_name: name, cwd: opts.cwd, ...opts.fields };
  if (name === 'PreToolUse' && !opts.fields?.tool_name) Object.assign(ev, { tool_name: 'Write', tool_input: { file_path: opts.file, content: 'x' } });
  if ((name === 'Stop' || name === 'SubagentStop') && !('stop_hook_active' in ev)) ev.stop_hook_active = false;
  return ev;
}

// Runs one hook event and times it. Like tr.hook, with the event's fields
// given in full (opts.fields) and the run's duration (ms).
export function hook(name, opts) {
  const start = Date.now();
  const r = c.run(c.engine(), ['hook'], { cwd: opts.from ?? opts.cwd, env: tr.env(opts.env), input: JSON.stringify(event(name, opts)), timeout: opts.timeout ?? 120_000 });
  return { ...c.classify(r), ms: Date.now() - start, raw: r };
}

// hook, without holding up the other tests of the file while it runs.
export async function hookAsync(name, opts) {
  const start = Date.now();
  const r = await c.runAsync(c.engine(), ['hook'], { cwd: opts.from ?? opts.cwd, env: tr.env(opts.env), input: JSON.stringify(event(name, opts)), timeout: opts.timeout ?? 120_000 });
  return { ...c.classify(r), ms: Date.now() - start, raw: r };
}

// Starts one hook event without waiting: the test can signal the engine.
// done resolves to { status, signal, stdout, stderr, ms }.
export function startHook(name, opts) {
  const start = Date.now();
  const child = spawn(c.engine(), ['hook'], { cwd: opts.from ?? opts.cwd, env: tr.env(opts.env), stdio: ['pipe', 'pipe', 'pipe'] });
  let stdout = '';
  let stderr = '';
  child.stdout.setEncoding('utf8').on('data', (d) => { stdout += d; });
  child.stderr.setEncoding('utf8').on('data', (d) => { stderr += d; });
  const done = new Promise((resolve, reject) => {
    child.on('error', reject);
    child.on('close', (status, signal) => resolve({ status, signal, stdout, stderr, ms: Date.now() - start }));
  });
  child.stdin.end(JSON.stringify(event(name, opts)));
  return { child, done, exited: () => child.exitCode !== null || child.signalCode !== null };
}

export const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// Every process, other than this one, whose working directory lies in dir or
// whose command line names it: what the engine started there and left.
export function processesIn(dir) {
  const found = [];
  for (const e of fs.readdirSync('/proc')) {
    if (!/^\d+$/.test(e) || Number(e) === process.pid) continue;
    let cwd = '';
    let cmd = '';
    try { cwd = fs.readlinkSync(`/proc/${e}/cwd`); } catch { /* gone, or not ours */ }
    try { cmd = fs.readFileSync(`/proc/${e}/cmdline`, 'utf8').split('\0').join(' ').trim(); } catch { /* gone */ }
    if (cwd === dir || cwd.startsWith(dir + path.sep) || cmd.includes(dir)) found.push({ pid: Number(e), cwd, cmd });
  }
  return found;
}

// Waits up to ms for every process in dir to end; returns those left.
export async function leftAfter(dir, ms) {
  const end = Date.now() + ms;
  let left = processesIn(dir);
  while (left.length > 0 && Date.now() < end) {
    await sleep(100);
    left = processesIn(dir);
  }
  return left;
}

// Kills what a run left in dir, so no test leaves a process behind (they are
// the test's own: the engine and what it started in the test's repository).
export function killIn(dir) {
  for (const p of processesIn(dir)) {
    try { process.kill(p.pid, 'SIGKILL'); } catch { /* already gone */ }
  }
}

export function describeProcesses(list) {
  return list.map((p) => `  ${p.pid} in ${p.cwd}: ${p.cmd}`).join('\n');
}

// An escalation: the Stop lets the agent stop, with a warning to the user
// that the work is not done.
export function escalated(r) {
  return r.decision === 'allow' && /not done/i.test(String(r.json?.systemMessage ?? ''));
}

// The programs a timeout finding names (SR-22g): git, not the word in .git
// or git-; go vet or gofmt, not the go of b.go or go.mod.
export const NAMES_GIT = /(?<![.\w-])git(?![\w/-])/;
export const NAMES_GO = /gofmt|(?<![.\w-])go(?![\w.-])[^\n]*\bvet\b/;
// A finding about a deadline, not some other failure.
export const NAMES_DEADLINE = /deadline|time ?out|timed out|budget/i;

export function show(r) {
  return `decision ${r.decision} after ${r.ms} ms, exit ${r.raw?.status}\nstdout: ${r.raw?.stdout}\nstderr: ${r.raw?.stderr}`;
}

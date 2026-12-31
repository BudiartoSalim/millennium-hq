// Helpers for the feedback-telemetry acceptance tests (docs/specs/
// feedback-telemetry.md): the engine's store files — per-day JSONL in the
// engine's plugin data directory (docs/cli.md, docs/design.md "Telemetry") —
// observe-event constructors, and the stats command. Node's standard library
// only.
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import assert from 'node:assert/strict';
import * as c from './common.mjs';

// The store folder the engine writes under its plugin data directory. The
// tests that place store files themselves (a corrupt line, an old day) need
// the folder before the engine has written to it, so they use this; the
// engine's own writes are then found by storeFiles below, and a test fails
// loudly here if the engine ever stores records somewhere else.
export function storeFolder(env) {
  return path.join(env.CLAUDE_PLUGIN_DATA, 'telemetry');
}

// Every store file the engine wrote under the plugin data directory: the
// per-day JSONL files (docs/cli.md), found by what they are, wherever the
// engine keeps them.
export function storeFiles(env) {
  const root = env.CLAUDE_PLUGIN_DATA;
  if (!root || !fs.existsSync(root)) return [];
  const out = [];
  const walk = (dir) => {
    for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
      const p = path.join(dir, e.name);
      if (e.isDirectory()) walk(p);
      else if (e.isFile() && e.name.endsWith('.jsonl')) out.push(p);
    }
  };
  walk(root);
  return out.sort();
}

// The folder the engine's store files live in; throws when it wrote none.
export function storeDir(env) {
  const files = storeFiles(env);
  if (files.length === 0) throw new Error(`the engine wrote no store file under ${env.CLAUDE_PLUGIN_DATA}`);
  return path.dirname(files[0]);
}

// The store's raw lines per file; lines null when the file cannot be read.
export function rawLines(env) {
  return storeFiles(env).map((file) => {
    try {
      const text = fs.readFileSync(file, 'utf8');
      return { file, lines: text.split('\n').filter((l) => l.trim() !== '') };
    } catch {
      return { file, lines: null };
    }
  });
}

// Every record in the store, parsed. For well-formed stores only; a corrupt
// store throws here by design, and its test reads rawLines instead.
export function records(env) {
  const out = [];
  for (const { lines } of rawLines(env)) {
    if (lines === null) continue;
    for (const l of lines) out.push(JSON.parse(l));
  }
  return out;
}

// --- hook events: the shapes docs/cli.md and docs/hooks.md describe -------

let seq = 0;

export function observeEvent(cwd, extra = {}) {
  seq += 1;
  return {
    session_id: `acc-sess-${seq}`,
    transcript_path: '/dev/null',
    hook_event_name: 'PostToolUse',
    cwd,
    tool_name: 'Bash',
    duration_ms: 100,
    tool_use_id: `toolu_acc_${seq}`,
    ...extra,
  };
}

export function stopEvent(cwd, extra = {}) {
  seq += 1;
  return {
    session_id: `acc-stop-${seq}`,
    transcript_path: '/dev/null',
    hook_event_name: 'Stop',
    cwd,
    stop_hook_active: false,
    ...extra,
  };
}

export function messageEndEvent(cwd, extra = {}) {
  seq += 1;
  return {
    session_id: `acc-msg-${seq}`,
    transcript_path: '/dev/null',
    hook_event_name: 'MessageEnd',
    cwd,
    ...extra,
  };
}

// One hook call: the engine's hook command, the event on stdin.
export function postHook(env, cwd, ev, timeout = 60_000) {
  return c.run(c.engine(), ['hook'], { cwd, env, input: JSON.stringify(ev), timeout });
}

// --- stats ------------------------------------------------------------------

export function statsJson(env, args = [], opts = {}) {
  const r = c.run(c.engine(), ['stats', '--format', 'json', ...args], {
    cwd: opts.cwd ?? env.CLAUDE_PLUGIN_DATA,
    env,
    timeout: opts.timeout,
  });
  let report;
  try { report = JSON.parse(r.stdout); } catch { report = undefined; }
  return { ...r, report };
}

export function statsText(env, args = [], opts = {}) {
  return c.run(c.engine(), ['stats', ...args], {
    cwd: opts.cwd ?? env.CLAUDE_PLUGIN_DATA,
    env,
    timeout: opts.timeout,
  });
}

// --- SR-5: content-free records ----------------------------------------------

// The record schema, as the public docs name it (docs/cli.md's stats
// section, docs/design.md "Telemetry", the spec's AC-8): records carry
// only timestamps, kind, harness, project path, session id, gate/tool/
// model names (including an agent run's list of the models it used),
// durations, token counts and outcome. These are exactly those key names;
// any other key in a record is a finding, because it is a field that could
// hold content. The stats report's aggregate keys (counts, per-gate totals
// and averages) are not record keys and stay out of the list.
export const RECORD_KEYS = new Set([
  'kind', 'ts', 'harness', 'session', 'project',
  'tier', 'outcome',
  'duration_ms', 'gates', 'gate',
  'tool', 'tool_use_id', 'tool_use_count', 'model', 'models',
  'tokens', 'total_tokens', 'input_tokens', 'output_tokens', 'cache_read_tokens', 'cache_write_tokens',
]);

// Fails when any key of a parsed record (at any depth) is outside the
// allowlist above.
export function assertContentFreeKeys(value, where) {
  if (Array.isArray(value)) {
    value.forEach((v, i) => assertContentFreeKeys(v, `${where}[${i}]`));
    return;
  }
  if (value !== null && typeof value === 'object') {
    for (const [k, v] of Object.entries(value)) {
      assert.ok(RECORD_KEYS.has(k), `a record carries the key "${k}" at ${where}, which no documented field of a record needs (SR-5)`);
      assertContentFreeKeys(v, `${where}.${k}`);
    }
  }
}

// A unique, unguessable marker: the tests send events carrying these and
// assert none of them reaches the store.
export function secret(label) {
  return `QAMARK${label.toUpperCase().replace(/[^A-Z0-9]/g, '')}${crypto.randomBytes(8).toString('hex').toUpperCase()}`;
}

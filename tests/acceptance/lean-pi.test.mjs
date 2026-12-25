// docs/specs/small-model-phase-2.md, AC-13 to AC-16: the pi extension in
// lib/pi-host.mjs, a stand-in for pi with no other package, and what a pi user
// installs and reads.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as l from './lib/lean.mjs';

const HOST = path.join(import.meta.dirname, 'lib', 'pi-host.mjs');

// Runs a pi session in a new project; returns what it and its agents saved.
function piSession(plan = {}) {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'a.sh': '#!/bin/sh\necho a\n' });
  const dir = c.mkTemp('acc-pi-');
  const env = c.isolatedEnv({
    HOME: c.mkTemp('acc-home-'),
    CLAUDE_PROJECT_DIR: undefined,
    MILLENNIUM_CODE_QC: c.engine(),
    ACCEPTANCE_PI_PLAN: JSON.stringify({ dir, ...plan }),
  });
  const extension = JSON.parse(l.committed('package.json')).pi.extensions[0];
  const r = c.run(process.execPath, [HOST, path.join(c.repoRoot, extension)], { cwd: repo, env, timeout: 120_000 });
  assert.equal(r.status, 0, `the session failed:\n${r.stderr}`);
  const read = (f) => JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'));
  return { ...read('session.json'), agents: fs.readdirSync(dir).filter((f) => f.startsWith('agent-')).map(read) };
}

const TASKS = [
  { agent: 'software-engineer', task: 'the-engineer-task' },
  { agent: 'qa-tester', task: 'the-qa-task' },
];
const AGENT_EVENTS = [
  { type: 'tool_call', toolCallId: '1', toolName: 'bash', input: { command: 'git config core.hooksPath /x' } },
  { type: 'tool_call', toolCallId: '2', toolName: 'write', input: { path: 'tests/acceptance/new.sh', content: 'echo\n' } },
  { type: 'agent_before_settle', outcome: 'completed', entries: [] },
];

let shared;
function twoAgents() {
  shared ??= piSession({ tasks: TASKS, agentEvents: AGENT_EVENTS });
  const [engineer, qa] = TASKS.map((t) => shared.agents.find((a) => a.role === t.agent));
  assert.ok(engineer && qa, `agents that ran: ${shared.agents.map((a) => a.role).join(', ') || 'none'}`);
  return { engineer, qa };
}

test('lean AC-13: two tasks in one millennium_agent call run at the same time, each process with only its own task', () => {
  const { engineer, qa } = twoAgents();
  assert.ok(engineer.together && qa.together, 'one agent waited for the other');
  assert.ok(engineer.input.includes('the-engineer-task') && !engineer.input.includes('the-qa-task'), 'the engineer\'s input');
  assert.ok(qa.input.includes('the-qa-task') && !qa.input.includes('the-engineer-task'), 'the QA tester\'s input');
});

test('lean AC-13: each agent is guarded, with its own role\'s rules', () => {
  const { engineer, qa } = twoAgents();
  for (const agent of [engineer, qa]) assert.equal(agent.results[0].block, true, `${agent.role} may change git's settings`);
  assert.equal(engineer.results[1].block, true, 'the engineer may write acceptance tests');
  assert.ok(!qa.results[1].block, `the QA tester may not: ${qa.results[1].reason}`);
});

test('lean AC-13: an engineer whose work fails the gates is sent back with the finding', () => {
  const sentBack = twoAgents().engineer.results[2];
  assert.equal(sentBack.continue, true, JSON.stringify(sentBack));
  assert.match(JSON.stringify(sentBack), /a\.sh/);
});

test('lean AC-14: the briefing says how to start several agents, resume one and find its worktree and branch', () => {
  l.says(piSession().briefing ?? '', 'the briefing', /millennium_agent/, /one call/i, /parallel|same time/i, /resume/i, /worktree/i, /branch/i);
});

test('lean AC-15: docs/pi.md says nothing else is needed, and that agents of other packages are not covered', () => {
  const passages = l.committed('docs/pi.md').split(/\n\s*\n|\n(?=\s*[-*|] ?)/).map((p) => p.replace(/\s+/g, ' '));
  const states = (...patterns) => passages.some((p) => patterns.every((re) => re.test(p)));
  assert.ok(states(/\b(nothing (else|more)|no (other|further|more|additional))\b/i, /install|package/i), 'it does not say that nothing else has to be installed');
  assert.ok(states(/pi-subagents/, /\bnot?\b|n't\b/i, /check|cover|gate|guarantee|promise/i), 'it does not say that agents of pi-subagents are not covered');
});

const NPM_INSTALLS = ['dependencies', 'optionalDependencies', 'peerDependencies', 'bundleDependencies', 'bundledDependencies'];

test('lean AC-16: the package pi installs declares no dependency and no script', () => {
  const manifest = JSON.parse(l.committed('package.json'));
  for (const field of [...NPM_INSTALLS, 'devDependencies', 'scripts']) assert.ok(!(field in manifest), `package.json has ${field}`);
});

for (const file of ['pi/package.json', 'evals/package.json']) {
  test(`lean AC-16: ${file} declares nothing but the TypeScript compiler, for development`, () => {
    const manifest = JSON.parse(l.committed(file));
    for (const field of NPM_INSTALLS) assert.ok(!(field in manifest), `${file} has ${field}`);
    assert.deepEqual(Object.keys(manifest.devDependencies ?? {}), ['typescript']);
  });
}

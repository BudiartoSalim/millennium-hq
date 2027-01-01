// AC-8 and SR-5 of docs/specs/loop-measurements.md: no record contains
// conversation content. A PostToolUse event carrying command text, a
// tool_response with prompt/description/content fields and a secret-looking
// value produces records that carry none of it — only the named counters.
// Black-box: the events go in through the engine's hook command; the store
// files' bytes are inspected.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as c from './lib/common.mjs';
import * as t from './lib/measurements.mjs';

if (process.platform === 'win32') throw new Error('these tests cover Linux and macOS, as the engine does');

test('measurements AC-8 SR-5: records of a full event carry none of the event\'s content', () => {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });
  const env = c.isolatedEnv();

  const command = t.secret('command');
  const prompt = t.secret('prompt');
  const description = t.secret('description');
  const content = t.secret('content');
  const fileContent = t.secret('file');
  const apiKey = t.secret('api_key');
  // A secret-looking value: an AWS access key ID's shape, built in parts.
  const awsKey = 'AKIA' + 'Q7ZK3M5N2P4R6T8V';
  const secrets = [command, prompt, description, content, fileContent, apiKey, awsKey];

  // A Bash completion: command text in tool_input, a secret-looking value.
  const bashEv = t.observeEvent(repo, {
    tool_name: 'Bash',
    duration_ms: 321,
    tool_input: { command, description, env: { AWS_ACCESS_KEY_ID: awsKey, API_KEY: apiKey } },
  });
  // A Task completion: the Agent tool_response measurements next to content
  // fields it must not copy.
  const taskEv = t.observeEvent(repo, {
    tool_name: 'Task',
    tool_input: { prompt, description },
    tool_response: {
      prompt, description, content,
      file: { content: fileContent },
      totalTokens: 4242, totalDurationMs: 654, totalToolUseCount: 7,
    },
  });
  for (const ev of [bashEv, taskEv]) {
    const r = t.postHook(env, repo, ev);
    assert.equal(r.status, 0, r.stderr);
    assert.equal(r.stdout, '');
  }

  // The records exist — the feature recorded the events — and none of the
  // event's content is anywhere in the store.
  const recs = t.records(env);
  assert.ok(recs.some((r) => r.kind === 'tool_call'), `no tool_call recorded: ${JSON.stringify(recs)}`);
  assert.ok(recs.some((r) => r.kind === 'agent_run'), `no agent_run recorded: ${JSON.stringify(recs)}`);
  for (const { file, lines } of t.rawLines(env)) {
    assert.ok(lines !== null, `the store file ${file} could not be read`);
    const text = lines.join('\n');
    for (const s of secrets) {
      assert.ok(!text.includes(s), `the store file ${file} carries the event's content "${s.slice(0, 12)}…"`);
    }
    for (const l of lines) t.assertContentFreeKeys(JSON.parse(l), file);
  }

  // The agent_run keeps the measurements counters, not the content.
  const agent = recs.find((r) => r.kind === 'agent_run');
  assert.equal(agent.tool, 'Task');
  assert.equal(agent.duration_ms, 654);
  assert.equal(agent.tool_use_count, 7);
  assert.equal(agent.tokens.total_tokens, 4242);
  const call = recs.find((r) => r.kind === 'tool_call');
  assert.equal(call.tool, 'Bash');
  assert.equal(call.duration_ms, 321);
});

test('measurements AC-8 SR-5: an agent_run from a Task carrying modelsUsed keeps the model names, content-free', () => {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });
  const env = c.isolatedEnv();
  const prompt = t.secret('prompt');
  const content = t.secret('content');
  // Claude Code's subagent tool_response carries modelsUsed alongside the
  // counters (docs/cli.md); the record names the models it used, so the
  // models key must be one of the record schema's keys (MR-1).
  const models = ['acc-model-alpha', 'acc-model-beta'];
  const ev = t.observeEvent(repo, {
    tool_name: 'Task',
    tool_input: { prompt },
    tool_response: {
      prompt, content,
      totalTokens: 111, totalDurationMs: 222, totalToolUseCount: 3,
      modelsUsed: models,
    },
  });
  const r = t.postHook(env, repo, ev);
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.stdout, '');

  const recs = t.records(env);
  const agent = recs.find((x) => x.kind === 'agent_run');
  assert.ok(agent, `no agent_run recorded: ${JSON.stringify(recs)}`);
  assert.ok(Array.isArray(agent.models), `agent_run carries no models list: ${JSON.stringify(agent)}`);
  for (const m of models) {
    assert.ok(agent.models.includes(m), `agent_run models lacks "${m}": ${JSON.stringify(agent)}`);
  }
  assert.equal(agent.duration_ms, 222);
  assert.equal(agent.tool_use_count, 3);
  assert.equal(agent.tokens.total_tokens, 111);

  for (const { file, lines } of t.rawLines(env)) {
    assert.ok(lines !== null, `the store file ${file} could not be read`);
    const text = lines.join('\n');
    for (const s of [prompt, content]) {
      assert.ok(!text.includes(s), `the store file ${file} carries the event's content "${s.slice(0, 12)}…"`);
    }
    for (const l of lines) t.assertContentFreeKeys(JSON.parse(l), file);
  }
});

test('measurements AC-8 SR-5: a MessageEnd with unknown fields records only the model and the counts', () => {
  const repo = c.makeRepo(c.SHELL_CONFIG, { 'README.md': '# repo\n' });
  const env = c.isolatedEnv();
  const junk = t.secret('junk');
  const ev = t.messageEndEvent(repo, {
    model: 'acc-model',
    usage: { input_tokens: 3, output_tokens: 4, [junk]: junk },
    [junk]: junk,
    content: junk,
  });
  const r = t.postHook(env, repo, ev);
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.stdout, '');

  const recs = t.records(env);
  assert.equal(recs.length, 1, JSON.stringify(recs));
  assert.equal(recs[0].kind, 'llm_usage');
  assert.equal(recs[0].model, 'acc-model');
  assert.equal(recs[0].tokens.input_tokens, 3);
  assert.equal(recs[0].tokens.output_tokens, 4);
  for (const { file, lines } of t.rawLines(env)) {
    assert.ok(lines !== null);
    assert.ok(!lines.join('\n').includes(junk), `the store file ${file} carries the event's unknown content`);
    for (const l of lines) t.assertContentFreeKeys(JSON.parse(l), file);
  }
});

// A stand-in for pi for the agent-output-accumulation tests
// (docs/specs/agent-output-accumulation.md).
//
//   node output-host.mjs <extension file>
//
// Session mode loads the extension, sends the events docs/pi.md lists, calls
// millennium_agent with the plan's tasks and saves the tool's result as
// result.json. The extension starts each agent as pi started itself, so this
// file is the agents too: agent mode (--print) writes the planned output —
// the stream the extension's process runner must handle — and exits with the
// planned status.
//
// ACCEPTANCE_OUTPUT_PLAN is the plan as JSON:
//   { dir, tasks, agent: { stdoutBytes, lineLen, singleLineBytes,
//                          stderrBytes, exitCode } }
//
// The agent writes with fs.writeSync, which blocks until the parent reads: a
// child that finishes its writes has had every byte consumed. A child killed
// mid-write (SIGKILL cannot be caught) leaves no child-wrote.txt at all.
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const plan = JSON.parse(process.env.ACCEPTANCE_OUTPUT_PLAN);
const args = process.argv.slice(2);

function save(name, value) {
  fs.writeFileSync(path.join(plan.dir, name), String(value));
}

async function session() {
  const handlers = {};
  const tools = {};
  const own = {
    on: (event, handler) => { (handlers[event] ??= []).push(handler); },
    registerTool: (tool) => { tools[tool.name] = tool; },
  };
  // Every other call of pi's API does nothing.
  const quiet = (known) => new Proxy(known, { get: (t, k) => t[k] ?? (typeof k === 'symbol' || k === 'then' ? undefined : () => undefined) });
  const { default: activate } = await import(pathToFileURL(path.resolve(args[0])).href);
  await activate(quiet(own));
  if (!tools.millennium_agent) throw new Error('the extension registered no millennium_agent tool');
  const ctx = { cwd: process.cwd(), hasUI: true, ui: quiet({}), sessionManager: quiet({ getSessionId: () => `output-${process.pid}` }), model: { provider: 'fake', id: 'fake' } };
  const events = [
    { type: 'session_start', reason: 'startup' },
    { type: 'before_agent_start', prompt: '', systemPromptOptions: { sections: {} } },
  ];
  for (const event of events) {
    for (const handler of handlers[event.type] ?? []) await handler(event, ctx);
  }
  const started = Date.now();
  let result;
  try {
    result = await tools.millennium_agent.execute('1', { tasks: plan.tasks }, undefined, undefined, ctx);
  } catch (e) {
    result = { threw: String((e && e.stack) || e) };
  }
  save('result.json', JSON.stringify({ ms: Date.now() - started, result: result ?? null }));
}

function agent() {
  const b = plan.agent ?? {};
  const sessionAt = args.indexOf('--session');
  save('child-session.txt', sessionAt >= 0 ? args[sessionAt + 1] ?? '' : '');
  let written = 0;
  try {
    if (b.singleLineBytes) {
      fs.writeSync(1, 'x'.repeat(b.singleLineBytes));
      written = b.singleLineBytes;
    }
    const line = 'x'.repeat(b.lineLen ?? 1023) + '\n';
    while (written + line.length <= (b.stdoutBytes ?? 0)) {
      fs.writeSync(1, line);
      written += line.length;
    }
    if (b.stderrBytes) fs.writeSync(2, 'e'.repeat(b.stderrBytes));
  } catch (e) {
    save('child-error.txt', `${e.code ?? e} after ${written} bytes`);
  }
  save('child-wrote.txt', written);
  process.exit(b.exitCode ?? 0);
}

if (args.includes('--print')) agent();
else await session();

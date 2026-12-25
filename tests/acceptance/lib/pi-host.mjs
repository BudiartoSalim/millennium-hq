// A stand-in for pi, without a model or any other package.
//
//   node pi-host.mjs <extension file>
//
// starts a session: it loads the extension, sends the events docs/pi.md lists,
// calls millennium_agent with the tasks of the plan, and saves what it saw as
// session.json. The extension starts each agent as pi started itself, so this
// file is the agents too: each waits until all of them run, sends the plan's
// events to the extension it was given, and saves what it saw.
//
// ACCEPTANCE_PI_PLAN is the plan as JSON: { dir, tasks, agentEvents }.
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const plan = JSON.parse(process.env.ACCEPTANCE_PI_PLAN);
const args = process.argv.slice(2);

function save(name, value) {
  fs.writeFileSync(path.join(plan.dir, name), JSON.stringify(value));
}

async function load(extension) {
  const handlers = {};
  const tools = {};
  const own = {
    on: (event, handler) => { (handlers[event] ??= []).push(handler); },
    registerTool: (tool) => { tools[tool.name] = tool; },
  };
  // Every other call of pi's API does nothing.
  const quiet = (known) => new Proxy(known, { get: (t, k) => t[k] ?? (typeof k === 'symbol' || k === 'then' ? undefined : () => undefined) });
  const { default: activate } = await import(pathToFileURL(path.resolve(extension)).href);
  await activate(quiet(own));
  const ctx = { cwd: process.cwd(), hasUI: true, ui: quiet({}), sessionManager: quiet({ getSessionId: () => `acceptance-${process.pid}` }), model: { provider: 'fake', id: 'fake' } };
  const send = async (event) => {
    let result;
    for (const handler of handlers[event.type] ?? []) result = (await handler(event, ctx)) ?? result;
    return result;
  };
  return { tools, ctx, send };
}

async function session() {
  const { tools, ctx, send } = await load(args[0]);
  await send({ type: 'session_start', reason: 'startup' });
  const start = { type: 'before_agent_start', prompt: '', systemPromptOptions: { sections: {} } };
  await send(start);
  const seen = { briefing: start.systemPromptOptions.sections.millennium };
  if (plan.tasks) await tools.millennium_agent.execute('1', { tasks: plan.tasks }, undefined, undefined, ctx);
  save('session.json', seen);
}

async function othersStarted() {
  const deadline = Date.now() + 15_000;
  while (Date.now() < deadline) {
    if (fs.readdirSync(plan.dir).filter((f) => f.startsWith('started-')).length === plan.tasks.length) return true;
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
  return false;
}

async function agent() {
  save(`started-${process.pid}`, null);
  const together = await othersStarted();
  const { send } = await load(args[args.indexOf('--extension') + 1]);
  const input = args.join('\n') + (process.stdin.isTTY ? '' : fs.readFileSync(0, 'utf8'));
  await send({ type: 'session_start', reason: 'startup' });
  // The agent's work: a file that fails the gates.
  fs.writeFileSync('a.sh', '#!/bin/sh\nif then\n');
  const results = [];
  for (const event of plan.agentEvents) results.push((await send(event)) ?? {});
  save(`agent-${process.pid}.json`, { role: process.env.MILLENNIUM_AGENT, together, input, results });
}

await (args.includes('--print') ? agent() : session());
process.exit(0);

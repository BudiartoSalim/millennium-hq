import assert from "node:assert/strict";
import { test } from "node:test";
import { symlinkSync } from "node:fs";
import { join } from "node:path";
import { cases, plugin, reviewCase, tempDir, writeTree } from "./__tests__/fixtures.ts";
import { answer, held, recordingTransport, startServer, testKey, type FakeServer, type Handler } from "./__tests__/server.ts";
import { main, processEnvironment, readBodyExtra, type Environment } from "./main.ts";
import { nodeTransport } from "./transport.ts";

interface Outcome {
  code: number;
  stdout: string;
  stderr: string;
  requested: string[];
}

// harness runs main against a fixture plugin and cases, collecting its output
// and every URL it sent a request to. env defaults to no key.
async function harness(args: string[], options: { casesRoot?: string; env?: Record<string, string>; pluginRoot?: string } = {}): Promise<Outcome> {
  const { transport, urls } = recordingTransport();
  let stdout = "";
  let stderr = "";
  const environment: Environment = {
    args,
    env: options.env ?? {},
    pluginRoot: options.pluginRoot ?? plugin(),
    casesRoot: options.casesRoot ?? cases({ review: reviewCase }),
    transport,
    stdout: (text) => (stdout += text),
    stderr: (text) => (stderr += text),
  };
  const code = await main(environment);
  return { code, stdout, stderr, requested: urls };
}

async function withServer(handler: Handler, body: (server: FakeServer) => Promise<void>): Promise<void> {
  const server = await startServer(handler);
  try {
    await body(server);
  } finally {
    await server.close();
  }
}

const run = (server: FakeServer, ...more: string[]) => ["--endpoint", server.url, "--model", "test-model", "--runs", "2", ...more];

test("the tests use a test key and a loopback endpoint only", () => {
  assert.equal(process.env["MILLENNIUM_EVAL_API_KEY"], testKey);
});

test("main runs each case N times, one request at a time, and exits 0 when every run got a reply", async () => {
  let active = 0;
  let most = 0;
  await withServer(
    (_request, response) => {
      active++;
      most = Math.max(most, active);
      setTimeout(() => {
        active--;
        answer("Looks OK to me.")(_request, response);
      }, 20);
    },
    async (server) => {
      const result = await harness(run(server));
      assert.equal(result.code, 0, result.stderr);
      assert.equal(server.received.length, 2);
      assert.equal(most, 1);
      assert.equal(result.stdout, "");
      assert.match(result.stderr, /evals: review run 1\/2: [0-9.]+ s\nevals: review run 2\/2: [0-9.]+ s\n/);
      assert.match(result.stderr, /case review \(agent reviewer\): system prompt [0-9]+ chars/);
      assert.match(result.stderr, /  says-ok  2\/2     100%\n/);
      const body = JSON.parse(server.received[0]?.body ?? "");
      assert.equal(body.model, "test-model");
      assert.equal(body.stream, false);
      assert.match(body.messages[0].content, /^You are the reviewer\.\n\n<skill name="protocol" location="plugin\/skills\/protocol\/SKILL\.md">/);
      assert.equal(body.messages[1].content, 'Review the change below.\n\n<file path="change.diff">\n--- a/x\n+++ b/x\n</file>');
    },
  );
});

test("main exits 0 when checks fail, and scores the content, never the reasoning", async () => {
  await withServer(answer("no verdict", { reasoning_content: "I think it is OK" }), async (server) => {
    const result = await harness(run(server, "--format", "json"));
    assert.equal(result.code, 0, result.stderr);
    const report = JSON.parse(result.stdout);
    assert.deepEqual(report.cases[0].checks, [{ name: "says-ok", passed: 0, runs: 2 }]);
    assert.equal(report.cases[0].runs[0].reasoningChars, "I think it is OK".length);
    assert.equal(report.cases[0].runs[0].contentChars, "no verdict".length);
    assert.equal(typeof report.cases[0].runs[0].durationMs, "number");
    assert.doesNotMatch(result.stderr, /says-ok/);
  });
});

test("--body-extra is merged into every request and recorded in the report", async () => {
  const file = join(writeTree(tempDir(), { "extra.json": '{"chat_template_kwargs": {"enable_thinking": false}}' }), "extra.json");
  await withServer(answer("OK"), async (server) => {
    const result = await harness(run(server, "--body-extra", file, "--format", "json"));
    assert.equal(result.code, 0, result.stderr);
    for (const request of server.received) assert.deepEqual(JSON.parse(request.body).chat_template_kwargs, { enable_thinking: false });
    assert.equal(JSON.parse(result.stdout).bodyExtra, '{"chat_template_kwargs":{"enable_thinking":false}}');
  });
});

test("readBodyExtra wants a small JSON object that leaves the harness's fields alone", () => {
  const dir = writeTree(tempDir(), {
    "array.json": "[1]",
    "bad.json": "{",
    "model.json": '{"model": "other"}',
    "messages.json": '{"messages": []}',
    "big.json": `{"x": "${"y".repeat(64 * 1024)}"}`,
  });
  const cases: Array<[string, RegExp]> = [
    ["array.json", /must hold a JSON object/],
    ["bad.json", /not valid JSON/],
    ["model.json", /must not set model/],
    ["messages.json", /must not set messages/],
    ["big.json", /larger than 65536 bytes/],
    ["missing.json", /must name a regular file/],
    [".", /must name a regular file/],
  ];
  for (const [name, want] of cases) assert.throws(() => readBodyExtra(join(dir, name)), want, name);
});

test("a run that fails (status, timeout, cap, malformed, reset) counts as failed, the next run still happens, and the harness exits 2", async () => {
  const handlers: Array<[Handler, RegExp]> = [
    [(_q, r) => (r.writeHead(500, { "content-type": "text/plain" }), r.end("server error")), /failed: status 500/],
    [() => undefined, /failed: timed out after 0\.2 s/],
    [(_q, r) => (r.writeHead(200), r.end("x".repeat((1 << 20) + 10))), /failed: the response exceeded 1048576 bytes/],
    [(_q, r) => (r.writeHead(200), r.end("{}")), /failed: the response has no choices\[0\]\.message\.content/],
    [(_q, r) => r.destroy(), /failed: the request failed: socket hang up/],
  ];
  for (const [handler, want] of handlers) {
    await withServer(handler, async (server) => {
      const result = await harness(run(server, "--timeout", "0.2"));
      assert.equal(result.code, 2, result.stderr);
      assert.equal(server.received.length, 2);
      assert.match(result.stderr, want);
      assert.match(result.stderr, /  says-ok  0\/2     0%\n/);
      assert.doesNotMatch(result.stderr, /stopped early/);
    });
  }
});

test("headers held past --timeout fail that run as a timeout, and the next run still gets its reply", async () => {
  let requests = 0;
  const firstHeld: Handler = (request, response) => (++requests === 1 ? held(1000, answer("OK")) : answer("OK"))(request, response);
  await withServer(firstHeld, async (server) => {
    const result = await harness(run(server, "--timeout", "0.3"));
    assert.equal(result.code, 2, result.stderr);
    assert.equal(server.received.length, 2);
    assert.match(result.stderr, /evals: review run 1\/2: 0\.[3-9] s, failed: timed out after 0\.3 s\nevals: review run 2\/2: [0-9.]+ s\n/);
    assert.match(result.stderr, /  says-ok  1\/2     50%\n/);
    assert.doesNotMatch(result.stderr, /stopped early/);
  });
});

test("an oversized reply fails a case whose only check is not-matches", async () => {
  const root = cases({
    quiet: {
      "case.json": JSON.stringify({ agent: "reviewer", task: "task.md", checks: [{ kind: "not-matches", name: "no-lgtm", pattern: "LGTM" }] }),
      "task.md": "Review.",
    },
  });
  await withServer(
    (_q, r) => (r.writeHead(200), r.end(JSON.stringify({ choices: [{ message: { content: "fine ".repeat(300_000) } }] }))),
    async (server) => {
      const result = await harness(run(server, "--format", "json"), { casesRoot: root });
      assert.equal(result.code, 2);
      assert.deepEqual(JSON.parse(result.stdout).cases[0].checks, [{ name: "no-lgtm", passed: 0, runs: 2 }]);
    },
  );
});

test("an endpoint that is down stops the harness with exit 2", async () => {
  const server = await startServer(answer("x"));
  await server.close();
  const result = await harness(run(server));
  assert.equal(result.code, 2);
  assert.equal(result.requested.length, 1);
  assert.match(result.stderr, /stopped early: could not reach the endpoint: connect ECONNREFUSED 127\.0\.0\.1:[0-9]+\n/);
});

test("a malformed case, a bad file or a missing agent exits 2 before any request", async () => {
  const outside = writeTree(tempDir(), { "secret.md": "outside the case" });
  const spec = (more: Record<string, unknown>) => JSON.stringify({ ...JSON.parse(reviewCase["case.json"] ?? "{}"), ...more });
  const roots: Array<[string, RegExp]> = [
    [cases({ review: { ...reviewCase, "case.json": spec({ files: ["../secret.md"] }) } }), /^evals: case review: \.\.\/secret\.md: a case file must be a relative path/],
    [cases({ review: { ...reviewCase, "case.json": spec({ files: [join(outside, "secret.md")] }) } }), /^evals: case review: \/.*secret\.md: a case file must be a relative path/],
    [cases({ review: { ...reviewCase, "case.json": spec({ files: ["big.md"] }), "big.md": "x".repeat(200 * 1024) } }), /^evals: case review: big\.md: larger than/],
    [cases({ review: { ...reviewCase, "case.json": spec({ endpoint: "http://evil.example" }) } }), /^evals: case review: case\.json: unknown field "endpoint"/],
    [cases({ review: { ...reviewCase, "case.json": spec({ checks: [{ kind: "matches", name: "m", pattern: "(" }] }) } }), /^evals: case review: checks\[0\] \(m\): invalid regular expression/],
    [cases({ review: { ...reviewCase, "case.json": spec({ agent: "threat-modeler" }) } }), /^evals: case review: agent threat-modeler: no file plugin\/agents\/threat-modeler\.md/],
    [cases({ review: { ...reviewCase, "case.json": spec({ agent: "../agents/reviewer" }) } }), /^evals: case review: agent "\.\.\/agents\/reviewer": a name holds only/],
    [cases({ review: { ...reviewCase, "case.json": spec({ agent: undefined, skill: "../../etc" }) } }), /^evals: case review: skill "\.\.\/\.\.\/etc": a name holds only/],
  ];
  const symlinkRoot = cases({ review: { ...reviewCase, "case.json": spec({ files: ["link.md"] }) } });
  symlinkSync(join(outside, "secret.md"), join(symlinkRoot, "review", "link.md"));
  roots.push([symlinkRoot, /^evals: case review: link\.md: not a regular file \(symlinks are refused\)/]);
  await withServer(answer("OK"), async (server) => {
    for (const [casesRoot, want] of roots) {
      const result = await harness(run(server), { casesRoot });
      assert.equal(result.code, 2, result.stderr);
      assert.match(result.stderr, want);
      assert.match(result.stderr, /^evals: /);
      assert.deepEqual(result.requested, []);
    }
    assert.equal(server.received.length, 0);
  });
});

test("bad arguments exit 2 before any request, and --help exits 0", async () => {
  await withServer(answer("OK"), async (server) => {
    const cases: Array<[string[], RegExp]> = [
      [["--model", "m"], /--endpoint is required/],
      [["--endpoint", server.url, "--model", "m", "--runs", "0"], /--runs must be/],
      [run(server, "--case", "nothing-*"), /no case matches --case nothing-\*/],
      [["--endpoint", "data:text/plain,x", "--model", "m"], /must be an http: or https: URL/],
      [["--endpoint", "file:///etc/passwd", "--model", "m"], /must be an http: or https: URL/],
      [run(server, "--body-extra", "/nonexistent/extra.json"), /--body-extra must name a regular file/],
    ];
    for (const [args, want] of cases) {
      const result = await harness(args);
      assert.equal(result.code, 2, args.join(" "));
      assert.match(result.stderr, want);
      assert.match(result.stderr, /run with --help for the usage\n$/);
      assert.deepEqual(result.requested, []);
    }
    assert.equal(server.received.length, 0);
  });
  const help = await harness(["--help"]);
  assert.equal(help.code, 0);
  assert.match(help.stderr, /^usage: node evals\/src\/main\.ts --endpoint URL --model NAME/);
});

test("a user name or password in the endpoint exits 2 without printing it", async () => {
  await withServer(answer("OK"), async (server) => {
    const endpoint = server.url.replace("http://", "http://user:hunter2pass@");
    const result = await harness(["--endpoint", endpoint, "--model", "m"]);
    assert.equal(result.code, 2);
    assert.doesNotMatch(result.stdout + result.stderr, /hunter2pass/);
    assert.equal(server.received.length, 0);
  });
});

test("with a key, a plain-http endpoint off this machine exits 2 without connecting", async () => {
  const result = await harness(["--endpoint", "http://192.0.2.10:8080", "--model", "m"], { env: { MILLENNIUM_EVAL_API_KEY: testKey } });
  assert.equal(result.code, 2);
  assert.match(result.stderr, /must be https or a loopback address/);
  assert.deepEqual(result.requested, []);
});

test("a 401 that echoes the key leaks it to neither stream", async () => {
  const echo: Handler = (request, response) => {
    response.writeHead(401, `Bad ${String(request.headers["authorization"])}`, { "content-type": "text/plain" });
    response.end(`rejected header: ${String(request.headers["authorization"])}`);
  };
  for (const format of ["text", "json"]) {
    await withServer(echo, async (server) => {
      const result = await harness(run(server, "--format", format), { env: { MILLENNIUM_EVAL_API_KEY: testKey } });
      assert.equal(result.code, 2);
      assert.equal(server.received[0]?.headers["authorization"], `Bearer ${testKey}`);
      assert.ok(!(result.stdout + result.stderr).includes(testKey), format);
      assert.match(result.stdout + result.stderr, /Bearer \[redacted\]/);
    });
  }
});

test("a redirect fails the run and the second server gets nothing", async () => {
  await withServer(answer("followed"), async (second) => {
    await withServer(
      (_q, r) => (r.writeHead(302, { location: `${second.url}/v1/chat/completions` }), r.end()),
      async (first) => {
        const result = await harness(run(first), { env: { MILLENNIUM_EVAL_API_KEY: testKey } });
        assert.equal(result.code, 2);
        assert.equal(first.received.length, 2);
        assert.equal(second.received.length, 0);
        assert.deepEqual(result.requested, [`${first.url}/v1/chat/completions`, `${first.url}/v1/chat/completions`]);
        assert.match(result.stderr, /evals: review run 1\/2: [0-9.]+ s, failed: status 302 Found\n/);
      },
    );
  });
});

test("terminal and bidi controls from the network never reach either stream", async () => {
  const hostile = "OK \u001b[2J\u001b]52;c;ZXZpbA==\u0007 done\rfake \u009b31m \u202eevil";
  for (const format of ["text", "json"]) {
    await withServer(
      (_q, r) => (r.writeHead(200, { "content-type": "application/json" }), r.end(JSON.stringify({ choices: [{ message: { content: hostile }, finish_reason: "\u001b[0m" }] }))),
      async (server) => {
        const result = await harness(run(server, "--format", format), {
          casesRoot: cases({ review: { ...reviewCase, "case.json": JSON.stringify({ agent: "reviewer", task: "task.md", checks: [{ kind: "matches", name: "never", pattern: "^$" }] }) } }),
        });
        for (const bad of ["\u001b", "\u0007", "\r", "\u009b", "\u202e"]) assert.ok(!(result.stdout + result.stderr).includes(bad), `${format}: ${JSON.stringify(bad)}`);
      },
    );
  }
  await withServer(
    (_q, r) => (r.writeHead(503, "Busy\u009b2J"), r.end("down \u001b]52;c;eA==\u0007")),
    async (server) => {
      const result = await harness(run(server));
      assert.ok(!/[\u001b\u0007\u009b]/.test(result.stderr));
      assert.match(result.stderr, /failed: status 503 Busy/);
      assert.match(result.stderr, /\| down \\u001b\]52;c;eA==\\u0007\n/);
    },
  );
});

test("an unexpected error is reported and exits 2", async () => {
  const result = await harness(["--endpoint", "http://127.0.0.1:1", "--model", "m"], { casesRoot: join(tempDir(), "missing") });
  assert.equal(result.code, 2);
  assert.match(result.stderr, /^evals: unexpected error: ENOENT/);
});

test("processEnvironment points at this checkout's plugin and cases, and sends with node:http", () => {
  const environment = processEnvironment();
  assert.equal(environment.transport, nodeTransport);
  assert.match(environment.pluginRoot, /[/\\]plugin$/);
  assert.match(environment.casesRoot, /[/\\]evals[/\\]cases$/);
  assert.deepEqual(environment.args, process.argv.slice(2));
  assert.equal(environment.env, process.env);
  environment.stdout("");
  environment.stderr("");
});

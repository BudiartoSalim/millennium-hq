import assert from "node:assert/strict";
import { test } from "node:test";
import { mkdirSync, symlinkSync, truncateSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { cases, plugin, reviewCase, savedReport, savedRun, tempDir, writeTree } from "./__tests__/fixtures.ts";
import { answer, held, recordingTransport, startServer, testKey, type FakeServer, type Handler } from "./__tests__/server.ts";
import { main, processEnvironment, readBodyExtra, type Environment } from "./main.ts";
import type { Transport } from "./client.ts";
import { maxReportBytes } from "./savedfile.ts";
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

// rescored runs main in re-score mode against the fixture cases, with a
// transport that fails the test if anything calls it (SR-3).
async function rescored(args: string[], options: { casesRoot?: string; env?: Record<string, string> } = {}): Promise<Outcome> {
  const calls: string[] = [];
  const transport: Transport = (outgoing) => {
    calls.push(outgoing.url);
    throw new Error("a re-score called the transport");
  };
  let stdout = "";
  let stderr = "";
  const code = await main({
    args,
    env: options.env ?? {},
    pluginRoot: join(tempDir(), "no-plugin"),
    casesRoot: options.casesRoot ?? cases({ review: reviewCase }),
    transport,
    stdout: (text) => (stdout += text),
    stderr: (text) => (stderr += text),
  });
  assert.deepEqual(calls, [], "the transport was called");
  return { code, stdout, stderr, requested: calls };
}

function reportFile(report: unknown): string {
  return join(writeTree(tempDir(), { "eval.json": typeof report === "string" ? report : JSON.stringify(report) }), "eval.json");
}

const flags = (report: { cases: Array<{ runs: Array<{ checks: Array<{ pass: boolean }> }> }> }) => report.cases.map((c) => c.runs.map((run) => run.checks.map((check) => check.pass)));

test("--rescore judges the saved replies with the current checks, sends nothing, and writes the report format", async () => {
  const saved = savedReport();
  const run2 = { ...savedRun(2), text: "Not yet.", checks: [{ name: "says-ok", pass: true, reason: "passed" }] };
  const file = reportFile({ ...saved, cases: [{ ...(saved["cases"] as object[])[0], runs: [savedRun(1), run2] }] });
  const json = await rescored(["--rescore", file, "--format", "json"]);
  assert.equal(json.code, 0, json.stderr);
  assert.equal(json.stderr, "");
  const report = JSON.parse(json.stdout);
  assert.deepEqual(flags(report), [[[true], [false]]]);
  assert.deepEqual(report.cases[0].checks, [{ name: "says-ok", passed: 1, runs: 2 }]);
  assert.equal(report.cases[0].runs[1].checks[0].reason, "no match for /\\bOK\\b/");
  assert.deepEqual(Object.keys(report), ["model", "endpoint", "runsPerCase", "timeoutSeconds", "bodyExtra", "stopped", "cases"]);
  const text = await rescored(["--rescore", file]);
  assert.equal(text.code, 0, text.stderr);
  assert.equal(text.stdout, "");
  assert.match(text.stderr, /^evals: model test-model at http:\/\/127\.0\.0\.1:8080\/v1\/chat\/completions, 2 runs per case, timeout 300 s\n/);
  assert.match(text.stderr, /\nre-scored .*eval\.json with the checks in evals\/cases; no request was sent\ncheck pass counts, as saved and as re-scored:\n\ncase review\n  check    saved  re-scored\n  says-ok  2\/2    1\/2\n$/);
});

// SR-1: the report is read only as a regular file, within 64 MiB.
test("--rescore refuses a link, a directory, a device and a file past 64 MiB, and writes nothing", async () => {
  const dir = writeTree(tempDir(), { "eval.json": JSON.stringify(savedReport()) });
  symlinkSync(join(dir, "eval.json"), join(dir, "link.json"));
  mkdirSync(join(dir, "folder.json"));
  writeFileSync(join(dir, "sparse.json"), "");
  truncateSync(join(dir, "sparse.json"), maxReportBytes + 1);
  const notRegular = "not a regular file (links, FIFOs, devices and directories are refused)";
  const cases: Array<[string, string]> = [
    [join(dir, "link.json"), notRegular],
    [join(dir, "folder.json"), notRegular],
    ["/dev/null", notRegular],
    [join(dir, "sparse.json"), "larger than 67108864 bytes"],
    [join(dir, "missing.json"), "no such file"],
  ];
  for (const [path, message] of cases) {
    const result = await rescored(["--rescore", path, "--format", "json"]);
    assert.equal(result.code, 2, path);
    assert.equal(result.stdout, "", path);
    assert.equal(result.stderr, `evals: --rescore ${path}: ${message}\n`, path);
  }
});

// SR-2: a report a run would not have written is refused whole.
test("--rescore refuses a report that is not one, and writes no report", async () => {
  const reviewOnly = cases({ review: reviewCase, "lead-spec": reviewCase });
  const json = JSON.stringify(savedReport());
  const sources: Array<[string, RegExp]> = [
    ["not json", /: the report is not valid JSON\n$/],
    [json.replace('"name":"review"', '"name":"../lead-spec"'), /: cases\[0\]: case "\.\.\/lead-spec" is not one of the cases in evals\/cases\n$/],
    [json.replace('"name":"review"', '"name":"absent"'), /: cases\[0\]: case "absent" is not one of the cases in evals\/cases\n$/],
    ['{"__proto__": {}, ' + json.slice(1), /: the report: unknown field "__proto__"\n$/],
    [json.replace('"bodyExtra":null', '"bodyExtra":null,"key":"x"'), /: the report: unknown field "key"\n$/],
    [json.replace(/"cases":\[(.*)\]\}$/, '"cases":[$1,$1]}'), /: case "review" appears twice\n$/],
    [json.replace('"text":"Looks OK."', `"text":"${"x".repeat((1 << 20) + 1)}"`), /runs\[0\]\.text is larger than 1048576 bytes, the harness's cap on a reply\n$/],
    [json.replace(',"text":"Looks OK."', ""), /runs\[0\]: no reply text, so the run cannot be re-scored\n$/],
  ];
  for (const [source, want] of sources) {
    for (const format of ["text", "json"]) {
      const result = await rescored(["--rescore", reportFile(source), "--format", format], { casesRoot: reviewOnly });
      assert.equal(result.code, 2, `${format}: ${result.stderr}`);
      assert.equal(result.stdout, "");
      assert.match(result.stderr, /^evals: --rescore \//);
      assert.match(result.stderr, want);
    }
  }
});

test("--rescore beside a flag that shapes a request is a usage error, and nothing is read or sent", async () => {
  const file = reportFile(savedReport());
  for (const [flag, value] of [["--endpoint", "http://127.0.0.1:1"], ["--model", "m"], ["--runs", "2"], ["--timeout", "5"], ["--body-extra", file]] as const) {
    const result = await rescored(["--rescore", file, flag, value]);
    assert.equal(result.code, 2, flag);
    assert.equal(result.stdout, "");
    assert.match(result.stderr, new RegExp(`^evals: --rescore cannot be combined with ${flag}: a re-score judges a saved report and sends no request\nrun with --help for the usage\n$`));
  }
});

// SR-4: the saved report's strings came from the network once; they are
// made printable, and the key redacted, again on the way out.
test("terminal and bidi controls in a saved report are escaped again, and the key redacted, in both formats", async () => {
  const hostile = "x\u001b[2J\u001b]52;c;ZXZpbA==\u0007\u202ey";
  const saved = savedReport({ model: hostile, endpoint: `http://127.0.0.1/${hostile}`, stopped: hostile, bodyExtra: hostile });
  const kase = (saved["cases"] as Array<Record<string, unknown>>)[0] ?? {};
  kase["role"] = hostile;
  kase["runs"] = [savedRun(1, { finishReason: hostile }), savedRun(2, { text: `Looks OK. ${hostile} example-eval-key-for-tests` })];
  for (const format of ["text", "json"]) {
    const result = await rescored(["--rescore", reportFile(saved), "--format", format], { env: { MILLENNIUM_EVAL_API_KEY: "example-eval-key-for-tests" } });
    assert.equal(result.code, 0, result.stderr);
    const out = result.stdout + result.stderr;
    for (const bad of ["\u001b", "\u0007", "\u202e", "example-eval-key-for-tests"]) assert.ok(!out.includes(bad), `${format}: ${JSON.stringify(bad)}`);
    assert.match(out, /x\\{1,2}u001b\[2J\\{1,2}u001b\]52;c;ZXZpbA==\\{1,2}u0007\\{1,2}u202ey/, format);
  }
  const json = JSON.parse((await rescored(["--rescore", reportFile(saved), "--format", "json"])).stdout);
  assert.equal(json.model, "x\\u001b[2J\\u001b]52;c;ZXZpbA==\\u0007\\u202ey");
  assert.equal(json.endpoint, "http://127.0.0.1/x\\u001b[2J\\u001b]52;c;ZXZpbA==\\u0007\\u202ey");
});

// SR-5: a run that ended without a reply fails every check again, whatever
// the saved report says it passed.
test("a saved pass on a run without a reply never counts", async () => {
  const failed = savedRun(2, { outcome: "failed", failure: "timed out after 300 s", text: "Looks OK.", checks: [{ name: "says-ok", pass: true, reason: "passed" }] });
  const unreachable = savedRun(1, { outcome: "unreachable", failure: "could not reach the endpoint", text: "OK", checks: [{ name: "says-ok", pass: true, reason: "passed" }] });
  const saved = savedReport();
  const kase = (saved["cases"] as Array<Record<string, unknown>>)[0] ?? {};
  kase["runs"] = [unreachable, failed];
  kase["checks"] = [{ name: "says-ok", passed: 2, runs: 2 }];
  const result = await rescored(["--rescore", reportFile(saved), "--format", "json"]);
  assert.equal(result.code, 0, result.stderr);
  const report = JSON.parse(result.stdout);
  assert.deepEqual(report.cases[0].checks, [{ name: "says-ok", passed: 0, runs: 2 }]);
  assert.deepEqual(report.cases[0].runs.map((run: { outcome: string; failure: string; checks: unknown[] }) => [run.outcome, run.failure, run.checks]), [
    ["unreachable", "could not reach the endpoint", [{ name: "says-ok", pass: false, reason: "the run failed: could not reach the endpoint" }]],
    ["failed", "timed out after 300 s", [{ name: "says-ok", pass: false, reason: "the run failed: timed out after 300 s" }]],
  ]);
});

// SR-6: a report a run wrote re-scores to itself. The reply has CRLF lines
// and holds the key, which the report saves escaped and redacted; the checks
// see both, so a run that judged the raw reply would disagree with its own
// re-score.
test("re-scoring a run's own report reproduces it, CRLF and a redacted key included", async () => {
  const root = cases({
    review: {
      ...reviewCase,
      "case.json": JSON.stringify({
        agent: "reviewer",
        task: "task.md",
        files: ["change.diff"],
        checks: [
          { kind: "matches", name: "says-ok", pattern: "\\bOK\\b" },
          { kind: "matches", name: "ends-a-line", pattern: "OK\\.$", flags: "m" },
          { kind: "not-matches", name: "no-key", pattern: "example-eval-key" },
        ],
      }),
    },
  });
  const env = { MILLENNIUM_EVAL_API_KEY: "example-eval-key-for-tests" };
  await withServer(answer("Looks OK.\r\nThe key is example-eval-key-for-tests\r\n"), async (server) => {
    const live = await harness(run(server, "--format", "json"), { casesRoot: root, env });
    assert.equal(live.code, 0, live.stderr);
    const saved = JSON.parse(live.stdout);
    assert.equal(saved.cases[0].runs[0].text, "Looks OK.\\u000d\nThe key is [redacted]\\u000d\n");
    assert.deepEqual(flags(saved), [[[true, false, true], [true, false, true]]]);
    const again = await rescored(["--rescore", reportFile(live.stdout), "--format", "json"], { casesRoot: root, env });
    assert.equal(again.code, 0, again.stderr);
    assert.equal(again.stdout, live.stdout);
  });
});

test("re-scoring a saved report with CRLF escapes and a redacted key reproduces its pass flags", async () => {
  const saved = savedReport();
  const text = "Looks OK.\\u000d\nsent with [redacted]\\u000d\n";
  const kase = (saved["cases"] as Array<Record<string, unknown>>)[0] ?? {};
  kase["runs"] = [savedRun(1, { text }), savedRun(2, { text: "Not yet.\\u000d\n", checks: [{ name: "says-ok", pass: false, reason: "no match for /\\bOK\\b/" }] })];
  kase["checks"] = [{ name: "says-ok", passed: 1, runs: 2 }];
  const file = reportFile(saved);
  const result = await rescored(["--rescore", file, "--format", "json"]);
  assert.equal(result.code, 0, result.stderr);
  assert.deepEqual(flags(JSON.parse(result.stdout)), [[[true], [false]]]);
  assert.deepEqual(JSON.parse(result.stdout), saved);
});

import assert from "node:assert/strict";
import { test } from "node:test";
import { chatURL, parseArgs, parseCommand, UsageError } from "./args.ts";

const minimal = ["--endpoint", "http://127.0.0.1:8080", "--model", "m"];

test("parseArgs applies the defaults", () => {
  assert.deepEqual(parseArgs(minimal), {
    help: false,
    endpoint: "http://127.0.0.1:8080",
    model: "m",
    caseGlob: "*",
    runs: 3,
    bodyExtraFile: undefined,
    format: "text",
    timeoutMs: 300_000,
  });
});

test("parseArgs reads every flag", () => {
  const args = [...minimal, "--case", "review-*", "--runs", "5", "--body-extra", "extra.json", "--format", "json", "--timeout", "0.25"];
  const options = parseArgs(args);
  assert.equal(options.caseGlob, "review-*");
  assert.equal(options.runs, 5);
  assert.equal(options.bodyExtraFile, "extra.json");
  assert.equal(options.format, "json");
  assert.equal(options.timeoutMs, 250);
});

test("--timeout takes hours, up to 24, for a slow model", () => {
  const cases: Array<[string, number]> = [
    ["0.001", 1],
    ["900", 900_000],
    ["14400", 14_400_000],
    ["86400", 86_400_000],
  ];
  for (const [value, ms] of cases) assert.equal(parseArgs([...minimal, "--timeout", value]).timeoutMs, ms, value);
  assert.throws(() => parseArgs([...minimal, "--timeout", "86400.001"]), /--timeout must be a number of seconds above 0, at most 86400/);
});

test("parseArgs answers --help whatever else is given", () => {
  assert.equal(parseArgs(["--help"]).help, true);
  assert.equal(parseArgs(["-h", "--bogus"]).help, true);
});

test("parseArgs refuses what it does not understand", () => {
  const cases: Array<[string[], RegExp]> = [
    [[], /--endpoint is required/],
    [["--endpoint", "http://x"], /--model is required/],
    [["--endpoint", ""], /--endpoint is required/],
    [[...minimal, "--key", "k"], /unknown argument "--key"/],
    [[...minimal, "extra"], /unknown argument "extra"/],
    [[...minimal, "--model", "n"], /--model is given twice/],
    [[...minimal, "--runs"], /--runs needs a value/],
    [[...minimal, "--runs", "--format"], /--runs needs a value/],
    [[...minimal, "--runs", "0"], /--runs must be/],
    [[...minimal, "--runs", "101"], /--runs must be/],
    [[...minimal, "--runs", "2.5"], /--runs must be/],
    [[...minimal, "--runs", "1e2"], /--runs must be/],
    [[...minimal, "--format", "yaml"], /--format must be text or json/],
    [[...minimal, "--timeout", "0"], /--timeout must be/],
    [[...minimal, "--timeout", "-1"], /--timeout must be/],
    [[...minimal, "--timeout", "90000"], /--timeout must be/],
    [[...minimal, "--timeout", "Infinity"], /--timeout must be/],
    [[...minimal, "--case", "../x"], /--case may hold only/],
    [[...minimal, "--case", "A*"], /--case may hold only/],
    [["--endpoint", "http://x", "--model", "has space"], /--model must be/],
    [["--endpoint", "http://x", "--model", "m\u001b[2J"], /--model must be/],
    [["--endpoint", "http://x", "--model", "m".repeat(201)], /--model must be/],
  ];
  for (const [args, want] of cases) assert.throws(() => parseArgs(args), want);
  assert.throws(() => parseArgs([]), (error: unknown) => error instanceof UsageError);
});

test("chatURL appends the chat completions path to the base URL", () => {
  assert.equal(chatURL("http://127.0.0.1:8080", undefined), "http://127.0.0.1:8080/v1/chat/completions");
  assert.equal(chatURL("http://127.0.0.1:8080/", undefined), "http://127.0.0.1:8080/v1/chat/completions");
  assert.equal(chatURL("https://models.example.com/llm//", "k"), "https://models.example.com/llm/v1/chat/completions");
  assert.equal(chatURL("http://192.168.1.20:8080", undefined), "http://192.168.1.20:8080/v1/chat/completions");
});

test("chatURL sends a key only over https or to a loopback host", () => {
  for (const loopback of ["http://127.0.0.1:1", "http://127.1.2.3", "http://127.1", "http://localhost:8080", "http://[::1]:8080"]) {
    assert.match(chatURL(loopback, "k"), /\/v1\/chat\/completions$/, loopback);
  }
  for (const remote of ["http://192.168.1.20:8080", "http://10.0.0.1", "http://models.example.com", "http://[::2]", "http://localhost.example.com"]) {
    assert.throws(() => chatURL(remote, "k"), /must be https or a loopback address/, remote);
  }
});

test("chatURL refuses other schemes, user info, queries and garbage without echoing the URL", () => {
  const cases: Array<[string, RegExp]> = [
    ["data:text/plain,hello", /must be an http: or https: URL/],
    ["file:///etc/passwd", /must be an http: or https: URL/],
    ["ftp://127.0.0.1/", /must be an http: or https: URL/],
    ["http://user:hunter2pass@127.0.0.1:8080", /must not hold a user name or password/],
    ["http://user@127.0.0.1:8080", /must not hold a user name or password/],
    ["http://127.0.0.1:8080/?model=x", /must not hold a query or a fragment/],
    ["http://127.0.0.1:8080/#x", /must not hold a query or a fragment/],
    ["not a url hunter2pass", /not a valid URL/],
  ];
  for (const [endpoint, want] of cases) {
    assert.throws(() => chatURL(endpoint, undefined), want, endpoint);
    try {
      chatURL(endpoint, undefined);
    } catch (error) {
      assert.doesNotMatch((error as Error).message, /hunter2pass/);
    }
  }
});

test("parseCommand reads a re-score: the report, and the format", () => {
  assert.deepEqual(parseCommand(["--rescore", "eval.json"]), { mode: "rescore", options: { file: "eval.json", format: "text" } });
  assert.deepEqual(parseCommand(["--format", "json", "--rescore", "eval.json"]), { mode: "rescore", options: { file: "eval.json", format: "json" } });
  assert.deepEqual(parseCommand(minimal), { mode: "run", options: parseArgs(minimal) });
  assert.deepEqual(parseCommand(["--rescore", "eval.json", "--help"]), { mode: "run", options: parseArgs(["--help"]) });
});

// SR-3: a re-score sends no request, so a flag that would shape one is a
// usage error rather than silently ignored.
test("parseCommand refuses --rescore beside any flag that shapes a request", () => {
  const combined: Array<[string, string]> = [
    ["--endpoint", "http://127.0.0.1:8080"],
    ["--model", "m"],
    ["--runs", "3"],
    ["--timeout", "60"],
    ["--body-extra", "extra.json"],
    ["--case", "lead-*"],
  ];
  for (const [flag, value] of combined) {
    for (const args of [["--rescore", "eval.json", flag, value], [flag, value, "--rescore", "eval.json"]]) {
      const want = `--rescore cannot be combined with ${flag}: a re-score judges a saved report and sends no request`;
      assert.throws(() => parseCommand(args), (error: unknown) => error instanceof UsageError && error.message === want, args.join(" "));
    }
  }
});

test("parseCommand refuses a re-score it does not understand", () => {
  const cases: Array<[string[], RegExp]> = [
    [["--rescore"], /--rescore needs a value/],
    [["--rescore", "--format", "json"], /--rescore needs a value/],
    [["--rescore", ""], /--rescore is required/],
    [["--rescore", "a.json", "--rescore", "b.json"], /--rescore is given twice/],
    [["--rescore", "a.json", "--format", "yaml"], /--format must be text or json/],
    [["--rescore", "a.json", "--bogus", "x"], /unknown argument "--bogus"/],
    [["--rescore", "a.json", "extra"], /unknown argument "extra"/],
  ];
  for (const [args, want] of cases) assert.throws(() => parseCommand(args), want, args.join(" "));
  assert.throws(() => parseArgs(["--rescore", "a.json"]), /unknown argument "--rescore"/);
});

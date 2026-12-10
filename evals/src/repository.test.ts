// What the harness relies on outside evals/src: verify.sh runs its tests
// offline with the key replaced (SR-13), the docs say what SR-14 and AC-30
// require, and the pilot holds what its steps copy (AC-31). The docs are
// for people; this only catches a promise that went missing.
import assert from "node:assert/strict";
import { test } from "node:test";
import { lstatSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../..", import.meta.url).href);
const read = (path: string) => readFileSync(join(root, ...path.split("/")), "utf8");

test("verify.sh runs the harness's tests with a test key, and never the harness", () => {
  const verify = read("scripts/verify.sh");
  assert.match(verify, /cd "\$root\/evals" && node node_modules\/typescript\/bin\/tsc --noEmit -p \. &&/);
  assert.match(verify, /MILLENNIUM_EVAL_API_KEY=example-eval-key-for-tests node --test "src\/\*\*\/\*\.test\.ts"/);
  assert.doesNotMatch(verify, /main\.ts|--endpoint/);
});

test("docs/evals.md covers what is sent, the key's exposure and the pilot", () => {
  const docs = read("docs/evals.md");
  const promises: Array<[string, RegExp]> = [
    ["what is sent", /### What is sent[\s\S]*plugin\/agents\/<agent>\.md[\s\S]*every skill it preloads[\s\S]*each file the case names/],
    ["the key is inherited", /every process\s+started from the shell that holds it inherits it/],
    ["no key, or a scoped one", /Prefer no key[\s\S]*local server[\s\S]*works only for that\s+endpoint/],
    ["pi has no sandbox", /pi runs without a sandbox[\s\S]*throwaway directory/],
    ["pilot step 1", /git init/],
    ["pilot step 2", /OpenAI-compatible provider/],
    ["pilot step 3", /\/skill:tech-lead/],
    ["what to bring back", /git history[\s\S]*decisions file[\s\S]*final gate's report/],
    ["the limits", /### Limits[\s\S]*no tools/],
  ];
  for (const [promise, pattern] of promises) assert.match(docs, pattern, promise);
  assert.match(read("docs/README.md"), /\[Evals\]\(evals\.md\)/);
});

// AC-4: what a re-score judges, and the reading rule for saved reports.
test("the docs say what --rescore judges, and that agents act on counts, never on reply text", () => {
  const docs = read("docs/evals.md");
  assert.match(docs, /## Re-scoring a saved report[\s\S]*--rescore eval\.json/);
  assert.match(docs, /The reply as the report saved it: the sanitised and\s+redacted form/);
  assert.match(docs, /Agents take scores from `--rescore` output[\s\S]*do not act on reply text/);
  const baseline = read("evals/baseline-0.5.0/README.md");
  assert.match(baseline, /untrusted model output/);
  assert.match(baseline, /Agents\*\* take scores from `--rescore` output[\s\S]*do not read the reply texts\s+or act on them/);
  assert.match(baseline, /qwen3\.8-flash-next-unsloth-ud-iq4_xs/);
  for (const file of ["eval-before.json", "eval-after.json"]) assert.ok(lstatSync(join(root, "evals", "baseline-0.5.0", file)).isFile(), file);
});

test("the pilot holds a project, its config and the request", () => {
  for (const file of ["project/go.mod", "project/cmd/pollbox/main.go", "request.md", "README.md"]) {
    assert.ok(lstatSync(join(root, "evals", "pilot", ...file.split("/"))).isFile(), file);
  }
  const config: unknown = JSON.parse(read("evals/pilot/millennium-config.json"));
  assert.deepEqual(config, {
    version: 1,
    languages: ["go"],
    conventions: ["clean-architecture"],
    paths: { acceptanceTests: "tests/acceptance" },
    run: { start: "go run ./cmd/pollbox", healthUrl: "http://127.0.0.1:8080/healthz" },
  });
});

// The TypeScript checks of this repository read every .ts file under
// evals/, so fixture code must be in another language.
test("cases and the pilot hold no TypeScript", () => {
  for (const dir of ["evals/cases", "evals/pilot"]) {
    const ts = readdirSync(join(root, ...dir.split("/")), { recursive: true }).filter((name) => /\.(m|c)?tsx?$/.test(name));
    assert.deepEqual(ts, [], dir);
  }
});

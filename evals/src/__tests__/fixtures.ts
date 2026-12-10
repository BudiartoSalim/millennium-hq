// Fixture trees for the tests, written to temporary directories that are
// removed after the test file: a small plugin (agents and skills) and cases.
// The harness itself writes no file; only its tests do, here.
import { after } from "node:test";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

const made: string[] = [];
after(() => {
  for (const dir of made) rmSync(dir, { recursive: true, force: true });
});

/** tempDir makes a temporary directory, removed after the test file. */
export function tempDir(): string {
  const dir = mkdtempSync(join(tmpdir(), "millennium-evals-"));
  made.push(dir);
  return dir;
}

/** writeTree writes files (path relative to root, '/'-separated) under root. */
export function writeTree(root: string, files: Record<string, string | Uint8Array>): string {
  for (const [path, content] of Object.entries(files)) {
    const full = join(root, ...path.split("/"));
    mkdirSync(dirname(full), { recursive: true });
    writeFileSync(full, content);
  }
  return root;
}

/** pluginFiles is a small plugin: one agent preloading two skills (one with CRLF lines), and a lead skill. */
export const pluginFiles: Record<string, string> = {
  "agents/reviewer.md": "---\nname: reviewer\ndescription: A test reviewer.\ntools: Read, Grep\nskills:\n  - millennium:protocol\n  - checklist\nmodel: inherit\n---\n\nYou are the reviewer.\n",
  "skills/protocol/SKILL.md": "---\nname: protocol\ndescription: The report format.\n---\n\n# Protocol\n\nReport in JSON.\n",
  "skills/checklist/SKILL.md": "---\r\nname: checklist\r\ndescription: What to check.\r\n---\r\n\r\n# Checklist\r\n\r\n- one\r\n",
  "skills/lead/SKILL.md": "---\nname: lead\nargument-hint: <task>\n---\n\n# Lead\n\nYou lead this change: $ARGUMENTS\n",
};

/** plugin writes the fixture plugin under a new temporary directory and returns its root. */
export function plugin(files: Record<string, string> = pluginFiles): string {
  return writeTree(join(tempDir(), "plugin"), files);
}

/** reviewCase is a valid case for the fixture reviewer. */
export const reviewCase: Record<string, string> = {
  "case.json": JSON.stringify({
    agent: "reviewer",
    task: "task.md",
    files: ["change.diff"],
    checks: [{ kind: "matches", name: "says-ok", pattern: "\\bOK\\b" }],
  }),
  "task.md": "Review the change below.\n",
  "change.diff": "--- a/x\n+++ b/x\n",
};

/** cases writes case directories under a new temporary directory and returns its root. */
export function cases(tree: Record<string, Record<string, string | Uint8Array>>): string {
  const root = tempDir();
  for (const [name, files] of Object.entries(tree)) writeTree(join(root, name), files);
  return root;
}

/** savedRun is one run of a saved report, as a run writes it: a reply that passed says-ok. */
export function savedRun(run: number, more: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    run,
    outcome: "reply",
    failure: null,
    durationMs: 1200,
    contentChars: 9,
    reasoningChars: 0,
    finishReason: "stop",
    promptTokens: 100,
    completionTokens: 20,
    checks: [{ name: "says-ok", pass: true, reason: "passed" }],
    text: "Looks OK.",
    ...more,
  };
}

/** savedReport is a report a --format json run of reviewCase wrote: two runs, both passing says-ok. */
export function savedReport(more: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    model: "test-model",
    endpoint: "http://127.0.0.1:8080/v1/chat/completions",
    runsPerCase: 2,
    timeoutSeconds: 300,
    bodyExtra: null,
    stopped: null,
    cases: [
      {
        name: "review",
        role: "agent reviewer",
        systemChars: 120,
        userChars: 40,
        checks: [{ name: "says-ok", passed: 2, runs: 2 }],
        runs: [savedRun(1), savedRun(2)],
      },
    ],
    ...more,
  };
}

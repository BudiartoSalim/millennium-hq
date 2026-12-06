// R3-CR-1: a prose abbreviation in a "Paths it may change" value lost its
// final dot and read as a path, so two disjoint packages that both wrote
// "(e.g. ...)" failed package-plan as overlapping at "e.g".
import assert from "node:assert/strict";
import { test } from "node:test";
import { evaluate, type Check } from "./checks.ts";
import { pathPatterns } from "./plan.ts";

const plan: Check = { kind: "package-plan", name: "package-plan", fields: ["Spec slice", "Paths it may change"], pathsField: "Paths it may change", minPackages: 2 };
const block = (id: string, paths: string) => `Package ${id}: x\nSpec slice: AC-1\nPaths it may change: ${paths}\n`;

test("prose abbreviations beside backticked paths are not paths", () => {
  assert.deepEqual(pathPatterns("`internal/poll/**` and its tests (e.g. `internal/poll/poll_test.go`)"), ["internal/poll/**", "internal/poll/poll_test.go"]);
});

test("two disjoint packages that both say e.g. do not overlap", () => {
  const reply = block("P1", "`internal/poll/**` (e.g. `internal/poll/a.go`)") + block("P2", "`cmd/**` (e.g. `cmd/main.go`)");
  assert.equal(evaluate(plan, reply).pass, true, evaluate(plan, reply).reason);
});

test("two packages that both say e.g. still overlap on a shared path", () => {
  const reply = block("P1", "`internal/poll/**` (e.g. `internal/poll/a.go`)") + block("P2", "`cmd/**` (e.g. `internal/poll/a.go`)");
  assert.equal(evaluate(plan, reply).reason, "P1 and P2 overlap at internal/poll/**");
});

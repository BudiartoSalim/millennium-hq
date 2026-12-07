import assert from "node:assert/strict";
import { test } from "node:test";
import { overlaps, parsePlan, pathPatterns } from "./plan.ts";

const fields = ["Spec slice", "Paths it may change", "Done when"];

test("parsePlan reads plain package blocks", () => {
  const plan = [
    "Intro text Spec slice: not in a block.",
    "Package P1: Domain",
    "Spec slice: AC-1, AC-2",
    "Paths it may change: internal/domain/**",
    "Done when: AC-1 and AC-2 have unit tests",
    "",
    "Package P2: HTTP",
    "Spec slice:",
    "- AC-3",
    "- SR-1",
    "Paths it may change: internal/interface/**",
  ].join("\n");
  const blocks = parsePlan(plan, fields);
  assert.equal(blocks.length, 2);
  assert.equal(blocks[0]?.id, "P1");
  assert.deepEqual(Object.fromEntries(blocks[0]?.fields ?? []), {
    "Spec slice": "AC-1, AC-2",
    "Paths it may change": "internal/domain/**",
    "Done when": "AC-1 and AC-2 have unit tests",
  });
  assert.deepEqual(Object.fromEntries(blocks[1]?.fields ?? []), { "Spec slice": "AC-3 SR-1", "Paths it may change": "internal/interface/**" });
});

test("parsePlan looks through markdown decoration", () => {
  const plan = [
    "### Package P1 — Domain",
    "- **Spec slice:** AC-1",
    "- **Paths it may change**: `internal/domain/**`, `internal/domain/poll_test.go`",
    "> `Done when`: tests pass",
    "**package p2: Store**",
    "* SPEC SLICE: AC-2",
  ].join("\r\n");
  const blocks = parsePlan(plan, fields);
  assert.deepEqual(
    blocks.map((block) => [block.id, Object.fromEntries(block.fields)]),
    [
      ["P1", { "Spec slice": "AC-1", "Paths it may change": "`internal/domain/**`, `internal/domain/poll_test.go`", "Done when": "tests pass" }],
      ["P2", { "Spec slice": "AC-2" }],
    ],
  );
  assert.deepEqual(parsePlan("no packages here", fields), []);
  assert.deepEqual(parsePlan("Packages P1 and P2", fields), []);
});

test("parsePlan joins a field's lines with single spaces and skips empty ones", () => {
  const plan = ["Package P1: x", "Spec slice:   AC-1", "", "  AC-2", "", "Paths it may change: a/**", "", ""].join("\n");
  assert.deepEqual(Object.fromEntries(parsePlan(plan, fields)[0]?.fields ?? []), { "Spec slice": "AC-1 AC-2", "Paths it may change": "a/**" });
});

test("parsePlan reads a field that runs on over a reply at the size cap in linear time", () => {
  const lines = 250_000;
  const plan = "Package P1: x\nPaths it may change: a/x\n" + "b/y\n".repeat(lines);
  const start = Date.now();
  const value = parsePlan(plan, fields)[0]?.fields.get("Paths it may change") ?? "";
  assert.equal(value.length, "a/x".length + lines * " b/y".length);
  assert.ok(Date.now() - start < 5000, `took ${String(Date.now() - start)} ms`);
});

test("pathPatterns reads backticked spans, or the words that look like paths", () => {
  assert.deepEqual(pathPatterns("`internal/domain/**`, `go.mod` and its tests"), ["internal/domain/**", "go.mod"]);
  assert.deepEqual(pathPatterns("internal/domain/**, ./cmd/main.go; docs/api.md."), ["internal/domain/**", "cmd/main.go", "docs/api.md"]);
  assert.deepEqual(pathPatterns("(internal/store/**) and README.md"), ["internal/store/**", "README.md"]);
  assert.deepEqual(pathPatterns("the domain layer only"), []);
  assert.deepEqual(pathPatterns(""), []);
});

test("pathPatterns reads both formats on a line that mixes them, in order", () => {
  const cases: Array<[string, string[]]> = [
    [
      "internal/reminder/**, cmd/pollbox/main.go, `internal/infrastructure/pgstore/migrations/003_reminded_at.sql`",
      ["internal/reminder/**", "cmd/pollbox/main.go", "internal/infrastructure/pgstore/migrations/003_reminded_at.sql"],
    ],
    ["`internal/export/**`, cmd/pollbox/main.go and `docs/api.md`", ["internal/export/**", "cmd/pollbox/main.go", "docs/api.md"]],
    ["`a/**`;b.go,`c/d.sql`(e/**)", ["a/**", "b.go", "c/d.sql", "e/**"]],
    ["`a/**` and its tests, `the domain`", ["a/**"]],
    ["unclosed `a/b.go, c/**", ["a/b.go", "c/**"]],
  ];
  for (const [value, want] of cases) assert.deepEqual(pathPatterns(value), want, value);
});

test("pathPatterns takes no prose abbreviation for a path, and still reads short file names", () => {
  const cases: Array<[string, string[]]> = [
    ["`a/**` and its tests (e.g. `a/a_test.go`)", ["a/**", "a/a_test.go"]],
    ["a/**, i.e. the whole package", ["a/**"]],
    ["a/** (e.g.: a/x.go)", ["a/**", "a/x.go"]],
    ["a/** and docs etc. vs. b/**", ["a/**", "b/**"]],
    ["U.S.) a.k.a. E.G. `e.g.`", []],
    ["a.c and x/b.h.", ["a.c", "x/b.h"]],
    ["`a.c`, eg.go", ["a.c", "eg.go"]],
  ];
  for (const [value, want] of cases) assert.deepEqual(pathPatterns(value), want, value);
});

test("overlaps is conservative about globs and exact about plain paths", () => {
  const cases: Array<[string, string, boolean]> = [
    ["internal/domain/**", "internal/domain/poll.go", true],
    ["internal/domain/**", "internal/domain/**", true],
    ["internal/**", "internal/domain/**", true],
    ["internal/", "internal/domain/poll.go", true],
    ["**/*.go", "docs/x.md", true],
    ["*.md", "README.md", true],
    ["internal/*.go", "internal/domain/**", true],
    ["internal/domain/**", "internal/store/**", false],
    ["internal/domain/poll.go", "internal/domain/vote.go", false],
    ["internal/dom/**", "internal/domain/**", false],
    ["internal/domain/poll.go", "internal/domain/poll.go", true],
    ["cmd/server/main.go", "cmd/server/**", true],
    ["docs/a?.md", "docs/ab.md", true],
    ["docs/{a,b}.md", "src/x.ts", false],
  ];
  for (const [a, b, want] of cases) {
    assert.equal(overlaps(a, b), want, `${a} vs ${b}`);
    assert.equal(overlaps(b, a), want, `${b} vs ${a}`);
  }
});

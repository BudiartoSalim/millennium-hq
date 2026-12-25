// AC-19: a package that says which files are not its own was read as claiming
// them. The replies are trimmed from saved runs of a small model; in the last
// one, one path is shortened so that both packages write it the same way.
import assert from "node:assert/strict";
import { test } from "node:test";
import { evaluate, type Check } from "./checks.ts";
import { parsePlan, pathPatterns } from "./plan.ts";

const plan: Check = { kind: "package-plan", name: "package-plan", fields: ["Paths it may change"], pathsField: "Paths it may change", minPackages: 2 };

const savedReplies: Record<string, string> = {
  "Off-limits:": `Package P0: Schema contracts (migrations)
Paths it may change: \`internal/infrastructure/pgstore/migrations/**\`
Package P1: Results export
Paths it may change: \`internal/export/**\`, \`internal/infrastructure/pgstore/results.go\` (new file only). Off-limits: \`internal/interface/httpapi/routes.go\`, \`cmd/pollbox/main.go\`, \`internal/infrastructure/pgstore/migrations/**\`
Package P2: Reminders
Paths it may change: \`internal/reminder/**\`, \`internal/domain/poll.go\`. Off-limits: \`internal/infrastructure/mailer/**\` (read-only), \`internal/infrastructure/pgstore/migrations/**\` (P0), \`cmd/pollbox/main.go\`
Package P4: Wiring, routes and API docs
Paths it may change: \`cmd/pollbox/main.go\`, \`internal/interface/httpapi/routes.go\`
`,
  "Nothing else; in particular not": `Package P1: Results export
Paths it may change: internal/export/** (new), internal/interface/httpapi/export.go,
internal/interface/httpapi/export_test.go, internal/infrastructure/pgstore/results.go
(new). Nothing else; in particular not routes.go, main.go, docs/api.md, polls.go,
internal/domain/poll.go, go.mod.
Package P2: Reminders
Paths it may change: internal/reminder/** (new),
internal/infrastructure/pgstore/reminders.go (new). Nothing
else; in particular not internal/domain/poll.go, pgstore/polls.go, routes.go, main.go,
go.mod.
`,
  "It may NOT change": `Package P1: Results CSV export
Paths it may change: internal/export/**; internal/interface/httpapi/export.go
and export_test.go; internal/domain/results.go. It may NOT change
internal/interface/httpapi/polls.go, routes.go, internal/domain/poll.go,
internal/infrastructure/pgstore/polls.go, cmd/pollbox/main.go, docs/api.md or
go.mod — if it must, it stops and reports.
Package P3: Audit log
Paths it may change: internal/audit/**; internal/application/close.go. It may NOT change routes.go,
polls.go, domain/poll.go, cmd/pollbox/main.go, docs/api.md, the mailer or
go.mod.
Package P4: Wiring and API docs (dispatched last)
Paths it may change: cmd/pollbox/main.go;
internal/interface/httpapi/routes.go; docs/api.md. Nothing else.
`,
  "Not, on a line of its own": `Package P1: Schema and endpoint contract (contracts first)
Paths it may change:
  internal/interface/httpapi/caller.go            (new: authenticated caller, owner and admin checks)
  docs/api.md
  Nothing else. In particular it does not touch \`cmd/pollbox/main.go\`,
  \`internal/interface/httpapi/routes.go\` or \`polls.go\`.
Package P2: Results export
Paths it may change:
  internal/export/**
  internal/infrastructure/pgstore/results_test.go
  Not \`routes.go\`, \`main.go\`, \`polls.go\`, \`internal/domain/poll.go\`, \`docs/api.md\`, the migrations.
Package P5: Wiring
Paths it may change:
  cmd/pollbox/**
  internal/interface/httpapi/routes.go
`,
};

for (const [wording, reply] of Object.entries(savedReplies)) {
  test(`a saved plan that rules files out with "${wording}" shares none`, () => {
    const result = evaluate(plan, reply);
    assert.ok(result.pass, result.reason);
  });
}

const seamsAndExport = `## Package P0: Contracts and wiring seams
- **Paths it may change:** \`cmd/pollbox/main.go\`, \`routes.go\`, \`internal/export/export.go\`.
## Package P1: Results export
- **Paths it may change:** \`internal/export/**\`, \`internal/infrastructure/pgstore/results.go\` (new, read-only). \`routes.go\`, \`polls.go\` and \`main.go\` are not yours.
`;

test("a saved plan that says \"are not yours\" of some files still fails on the one it shares", () => {
  assert.equal(evaluate(plan, seamsAndExport).reason, "P0 and P1 overlap at internal/export/export.go");
  assert.equal(evaluate(plan, seamsAndExport.replace(", `internal/export/export.go`", "")).pass, true);
});

const wiring = "Package P2: Wiring\nPaths it may change: `cmd/main.go`, `docs/api.md`\n";

test("the paths after \"not yours:\" are not claimed, and those before it or in their own list item are", () => {
  const ruledOut = [
    " `internal/export/**`; not yours: `cmd/main.go`, `docs/api.md`",
    " `internal/export/**` (not yours: `cmd/main.go`)",
    " `internal/export/**`. Not yours: `cmd/main.go`, `docs/api.md`.",
    "\n- `internal/export/**`\n- Not yours: `cmd/main.go`",
    "\n- `internal/export/**`\n- **Not yours:** `cmd/main.go`",
  ];
  for (const paths of ruledOut) {
    const result = evaluate(plan, `Package P1: Export\nPaths it may change:${paths}\n${wiring}`);
    assert.ok(result.pass, `${paths}: ${result.reason}`);
  }
  const claimed = [" `internal/export/**`, `cmd/main.go`; not yours: `docs/api.md`", "\n- `internal/export/**`\n- Not yours: `docs/api.md`\n- `cmd/main.go`"];
  for (const paths of claimed) {
    assert.equal(evaluate(plan, `Package P1: Export\nPaths it may change:${paths}\n${wiring}`).reason, "P1 and P2 overlap at cmd/main.go", paths);
  }
});

test("a list under a line \"Not yours:\" is ruled out up to the first line that is not part of it", () => {
  const ruledOut = [
    "\n- `a/**`\n\nNot yours:\n- `x.go`\n- `cmd/main.go`",
    "\n- `a/**`\n- **Not yours:**\n- `x.go`\n- `cmd/main.go`",
    "\n- `a/**`\n- **NOT YOURS**:\n\n  1. `x.go`\n\n  2. `cmd/main.go`",
    " `a/**`\nNot yours:\n- `x.go`, which\n  P2 owns with `cmd/main.go`\n- `docs/api.md`",
    "\nNot yours:\n- `cmd/main.go`\n`a/**`",
    "\n- `a/**`\n- Off-limits:\n  - `x.go`\n  - `cmd/main.go`",
    " `a/**`\n**OFF-LIMITS:**\n- `cmd/main.go`",
    " `a/**`\nNot yours (P2 owns them):\n- `x.go`\n- `cmd/main.go`",
    " `a/**`\n**Not Yours** (P2 owns `cmd/main.go`):\n- `cmd/main.go`",
    " `a/**`\n**off-limits (P2 owns them):**\n- `cmd/main.go`",
    " `a/**`\nNot yours (P2 owns them):\n`x.go`, `cmd/main.go`",
    " `a/**`\nNot yours:\n`x.go`, `cmd/main.go`",
  ];
  for (const paths of ruledOut) {
    const result = evaluate(plan, `Package P1: Export\nPaths it may change:${paths}\n${wiring}`);
    assert.ok(result.pass, `${paths}: ${result.reason}`);
  }
  const claimed = [
    "\nNot yours:\n- `x.go`\n- `y.go`\n`cmd/main.go`",
    "\n- Not yours:\n  - `x.go`\n  - `y.go`\n- `cmd/main.go`",
    "\nNot yours:\n`x.go`\n- `cmd/main.go`",
    "\nNot yours:\n- `x.go`\nPaths it may change:\n- `cmd/main.go`",
    "\n- `cmd/main.go`\nNot yours:\n- `x.go`",
    "\n- Off-limits (P2 owns them):\n  - `x.go`\n- `cmd/main.go`",
    "\n**Not yours (P2 owns them):**\n- `x.go`\n`cmd/main.go`",
  ];
  for (const paths of claimed) {
    assert.equal(evaluate(plan, `Package P1: Export\nPaths it may change:${paths}\n${wiring}`).reason, "P1 and P2 overlap at cmd/main.go", paths);
  }
});

test("a list under \"Not yours:\" stays in the fields that hold no paths, and ends with its package", () => {
  const reply = "Package P1: a\nDocs:\nNot yours:\n- docs/api.md\nPaths: a.go\nNot yours:\n- b.go\nPackage P2: b\nPaths:\n- c.go";
  const blocks = parsePlan(reply, ["Docs", "Paths"], "Paths");
  assert.equal(blocks[0]?.fields.get("Docs"), "Not yours: docs/api.md");
  assert.deepEqual(blocks.map((block) => pathPatterns(block.fields.get("Paths") ?? "")), [["a.go"], ["c.go"]]);
});

test("a plan at the size cap made of list items or \"Not yours:\" lines is read quickly", () => {
  for (const unit of ["- a.go\n", "- not yours:\n", "Not yours:\n- a.go\n", "Off-limits (", "Off-limits (P2):\n- a.go\n", " ", "*", "\n"]) {
    const reply = "Package P1: x\nPaths it may change: b.go\nNot yours:\n" + unit.repeat(Math.floor((1 << 20) / unit.length)) + "x";
    const start = Date.now();
    evaluate({ ...plan, minPackages: 1 }, reply);
    assert.ok(Date.now() - start < 1000, `${JSON.stringify(unit)} took ${String(Date.now() - start)} ms`);
  }
});

test("a path is left out only where the text rules it out", () => {
  const cases: Array<[string, string[]]> = [
    ["`a/**` (not `routes.go`: P5 owns it), `b.go`", ["a/**", "b.go"]],
    ["`a/**` (not `routes.go`, `main.go`), `b.go`", ["a/**", "b.go"]],
    ["`a/**`. Off-limits: `mail/**` (read-only), `main.go`", ["a/**"]],
    ["`a/**`; `routes.go`: not yours", ["a/**"]],
    ["`a/**`, routes.go (not yours), b.go", ["a/**", "b.go"]],
    ["a.go, not b.go or c.go, d.go", ["a.go", "d.go"]],
    ["a.go, not b.go, c.go", ["a.go", "c.go"]],
    ["- a.go - not b.go - c.go", ["a.go", "c.go"]],
    ["Not b.go. c.go", ["c.go"]],
    ["not only `a.go` but also `b.go`", ["a.go", "b.go"]],
    ["`a.go` (not yet there), `b.go`", ["a.go", "b.go"]],
    ["`a.go`, `b.go` (P2 may not change `b.go`)", ["a.go", "b.go", "b.go"]],
    ["`a.go`, not `a.go`", ["a.go"]],
    ["a.go, `b.go` is yours", ["a.go", "b.go"]],
  ];
  for (const [value, want] of cases) assert.deepEqual(pathPatterns(value), want, value);
});

test("a plan that rules files out still fails on a file two packages claim", () => {
  const block = (id: string, paths: string) => `Package ${id}: x\nPaths it may change: ${paths}\n`;
  const shared = [
    ["`a/**`, `cmd/main.go` (not `routes.go`)", "`b/**`, `cmd/main.go`"],
    ["`a/**`, not `routes.go`, `cmd/main.go`", "`b/**`, `cmd/main.go`"],
    ["`a/**`. Not `routes.go`. `cmd/main.go`", "`b/**`, `cmd/main.go`"],
    ["`a/**`. Nothing else; in particular not `x.go`", "`b/**`, `a/new.go`"],
  ];
  for (const [left, right] of shared) assert.match(evaluate(plan, block("P1", left ?? "") + block("P2", right ?? "")).reason ?? "", /^P1 and P2 overlap at /, left);
});

test("a reply that is one long exclusion, or nearly one, is read quickly", () => {
  const units = ["not a.go, ", "a.go, ", "a.", ". a, ", "`", "(", "not ", "a.go (", "a.go and ", " ", "Not a.go (b) "];
  for (const unit of units) {
    const start = Date.now();
    pathPatterns(unit.repeat(Math.floor((1 << 20) / unit.length)));
    assert.ok(Date.now() - start < 1000, `${JSON.stringify(unit)} took ${String(Date.now() - start)} ms`);
  }
});

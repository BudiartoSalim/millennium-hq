# Small models, phase 2: lean skills

Decisions and evidence: [small-model-phase-2.decisions.md](small-model-phase-2.decisions.md).

## Goal

millennium's agents ship correct, maintainable code with less slop, on small
models as well as large ones, in Claude Code and pi. Quality comes first;
fewer tokens should follow from doing the work right the first time.

## Acceptance criteria

### Tech lead (D1, D3, D4)

- AC-1: The tech-lead skill is at most 12,000 characters, so all of it
  survives a compaction in Claude Code
  ([E-1](small-model-phase-2.decisions.md)). A test fails when it grows past
  that.
- AC-2: Every rule of the 0.7.0 skill is in the new skill, or the decisions
  file says where it went or why it was dropped.
- AC-3: The skill makes the lead: hold the confirmed spec as the scope, with
  additions going to a follow-up by default; state an expected size in the
  spec and return to the user when the change passes it; give each file one
  owning package; send failed work back with findings and no merge command;
  keep a notes file; and hand wide searches to a subagent.
- AC-4: The lead asks for a pre-coding note only when a package adds a
  security mechanism or a new component, and answers it before coding starts.
- AC-5: The lead neither searches for nor lists reusable code. A package has
  no field for it.

### Engineer and conventions (D2)

- AC-6: The engineering-standards skill is the tested wording
  ([E-3](small-model-phase-2.decisions.md)): look, draft, attack, cut, gate,
  report. It sends the engineer to the places the convention's guide lists
  before writing each piece and, when a guide lists none, to where such code
  already lives.
- AC-7: Both built-in guides have a section "Where to look before you write"
  that maps what is being written to where it would already exist. It names
  kinds of code and layers, no project's functions.
- AC-8: `docs/conventions/writing-a-convention.md` tells authors to write that
  section and shows one.
- AC-9: The engineer's report names, for every acceptance criterion, the test
  that proves it.

### Reviewers (D6)

- AC-10: The correctness and maintainability reviews stay two reviewers, each
  with the lean text. QA still runs on every change; security and performance
  keep their triggers.
- AC-11: The maintainability review makes the reviewer search, for each new
  function, for existing code that already does its job.
- AC-12: A reviewer's test that proves a hang or a race has its own short
  time limit.

### pi

- AC-13: In pi, agents run through `pi-subagents`. `millennium_agent` and its
  process code are gone.
- AC-14: Without a supported `pi-subagents`, the extension says what to
  install and at which version. The gates and the guard still work.
- AC-15: Every child, in the foreground or background, resumed or nested, is
  guarded with its own role's rules. When the guard cannot be put into a
  child, the child does not start.
- AC-16: Installing millennium still installs no third-party code: the user
  installs `pi-subagents` themselves.

### Design and threat model

- AC-17: `solution-design`, `threat-model` and `security-research` say what
  to do without web access: work from the repository and the user, and mark
  what is unverified.
- AC-18: The threat-model skill has the modeler ask, for each value handed to
  a program as an argument, whether it can be read as an option.

### Feedback

- AC-21: A `feedback` skill records friction with millennium itself, for its
  future improvement: what happened, what it cost (quality, or tokens and
  time), the skill, agent or check involved, the millennium version, and a
  suggestion. It appends to `docs/millennium-feedback.md` in the project,
  adding to an existing entry when the same friction comes back.
- AC-22: The skill sends nothing anywhere, and its entries hold no source
  code, secrets or personal data. The user decides what to share.
- AC-23: The tech lead uses it once, at the end, when the change met friction
  worth recording, and writes nothing otherwise. Agents name friction in
  their report; only the lead or the user's session writes the file.

### Evals

- AC-19: The package-plan check does not count a path listed as "not yours"
  as shared, and the send-back check does not count a refusal to merge as a
  merge. Saved replies that showed each error are test cases.
- AC-20: New cases cover copied code in a review, scope growth, a send-back
  and a threat model without web access.
- AC-24: On `qwen4-q8`, no case passes fewer checks than with the 0.7.0
  skills over 3 runs each. A loss is fixed or brought to the user, whatever
  tokens it saves.

## Non-goals

- A general "lead" above the tech lead.
- An engine gate for scope, size or copied code.
- Support for a harness without subagents.
- The engine's other deferred findings.
- The pilot and its script: the user moves straight to the new release, and the
  feedback skill collects what real use shows.

## Constraints

- One pull request, one release (0.8.0). The guides are built into the
  engine, so the release has a new engine lock.
- Skill text gets shorter overall, never longer. A rule stays only if it
  prevents a failure we have seen or protects a gate.
- No new dependency in the repository. `pi-subagents` is installed by users
  and recorded in `docs/design.md`.
- Docs describe every user-facing change, including what a pi user must do
  when upgrading.

## Runtime

Claude Code; pi 1.5.2 with `pi-subagents` 0.91.0; Node 22.19 or newer; Go for
the engine; Linux, macOS, and Windows with Git Bash. Model for the evals:
`qwen4-q8`, 4 requests at once, replies cut at 4,096 tokens unless the request
sets a limit.

## Risk

Tier: `standard`. Permissions apply: the pi change replaces the code that
puts the guard into agents. The threat modeler covers AC-13 to AC-16 before
that package starts.

## Size

About 1,500 changed lines without generated files. The user set no limit for
this change.

## Approach

Seven packages, in this order. Each has its own commits, so a regression can be
traced inside the one pull request.

1. **Evals** (AC-19, AC-20): fix the scoring, add the cases, record the 0.7.0
   baseline.
2. **Tech lead** (AC-1 to AC-5).
3. **Engineer and guides** (AC-6 to AC-9).
4. **Reviewers, design and threat model** (AC-10 to AC-12, AC-17, AC-18).
5. **pi** (AC-13 to AC-16). It starts with the cases not yet tried: a resumed
   child, a nested child, and a guard file that fails to load. If one cannot
   be guarded, the lead brings it to the user before building.
6. **Feedback skill** (AC-21, AC-22, AC-23).
7. **Release** (AC-24): compare, record, then the lock, the
   version and the changelog.

Packages 2 to 4 and 6 can run side by side after 1. Shared docs (`docs/agents.md`,
`docs/design.md`) belong to package 7.

## Security requirements

Added by the threat model.

## Re-checks

- Skill, agent or guide text changed: that role's eval cases, 3 runs each.
- Files in `pi/` changed: a pi session with one foreground and one background
  agent, each trying a forbidden command.

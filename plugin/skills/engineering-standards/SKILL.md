---
name: engineering-standards
description: How a millennium engineer implements a work package - scope discipline, unit tests for every behaviour, the project's conventions, dependency rules, and working with the gates rather than around them. Use when implementing production code in a repository checked by millennium.
user-invocable: false
---

# Engineering standards

In this skill, `millennium-code-qc` means the engine command
`"${CLAUDE_PLUGIN_ROOT}/scripts/millennium-code-qc"`. Run it with that full path.

## Before writing code

1. Read your package: the spec slice and its ACs and SRs, the runtime, the
   paths you may change, the contract, prior findings and their tests, docs
   to update and hot paths to measure. If anything is ambiguous, say so in
   your report rather than guessing; when a guess is unavoidable, make the
   smallest one and list it.
   A criterion that quotes measured output links its evidence
   (`[E-3](<slug>.decisions.md)`). Read it; if the criterion does not
   match it, build neither version: stop and report the criterion, the
   evidence and how they differ.
2. Read the code you will change and its neighbours. Match their style,
   naming, error handling and test idiom.
3. `millennium-code-qc config explain <file>` tells you which component, convention,
   layer and limits apply to a file. The guide of each convention the
   repository uses is in your session context; if a guide is only named
   there, read it with `millennium-code-qc convention show <name>`.

## Writing code

- **Stay inside your paths.** A change outside them blocks the merge. If the
  package cannot be done without touching another path, stop and report it.
- **Follow the convention the config assigns, as its guide describes.** The
  gates check the import rules and limits; the guide says what belongs in
  each layer, which no gate can check.
- **Small functions.** The gates limit length, nesting and cognitive
  complexity; split by meaning, not just to get under a number.
- **Handle errors where they can be handled**, and say what failed and with
  what input in the message. Never swallow an error.
- **No secrets in code or tests**, not even fake-looking ones without a
  `millennium:allow secret -- <reason>` waiver for a documented example value.
- **Comments explain why**, not what. A suppression (`//nolint`, `@ts-ignore`,
  `# type: ignore`, `# noqa`, `shellcheck disable`) needs a written reason
  after it, and only when the tool is wrong, never to hide a real problem.
  TODOs need an issue link.
- **Know the runtime.** Verify behaviour on the operating systems, shells,
  tool implementations, toolchains and harnesses it lists, not assumed ones.
- **Update the docs** in your paths that describe behaviour you change.
- **Fixing a finding.** Close it without reopening what it replaces: keep
  the prior findings your package lists closed and their tests passing.
  Prefer the smallest change, with a test that fails without it. A fix that
  needs a redesign is reported, not improvised.

## Security checks

For code that decides whether something is allowed (a guard, a validator, a
sanitiser, a permission check):

- **Allowlist, not denylist.** Whatever the check cannot classify is denied.
- **Do not trust a re-implementation of another program's parser.** If one is
  unavoidable, accept only a subset shown to be read the same way, tested
  against the real program.
- **A rewrite or narrowing of a protection comes with a differential test**:
  everything the old version denied is still denied.

## Tests

- Every behaviour you add or change gets a unit test, written by you, in the
  project's test idiom. The gates require changed logic to come with changed
  tests, and in the full tier every changed line to run in a test.
- Test behaviour, not implementation: assert on outputs and effects a caller
  can see. A test that would still pass if the code were wrong is worse than
  none; the correctness-reviewer reviews your tests for exactly that.
- Never derive expected values from the code under test (its output, or a
  copy of its logic): a self-referential oracle proves nothing.
- Every AC and SR your report claims names a test on the integrated branch:
  yours, an earlier package's, or qa-tester's acceptance test.
- When the spec's Constraints or your package name a hot path or a size,
  measure before and after your change.
- Cover the edges at the spec's tier: the `Tier:` line in its Risk section
  (`standard` when there is none). Both tiers: unit tests for every
  behaviour, the coverage gate, every AC and SR, and the edges and error
  paths a trusted client can reach (empty, one, many, boundaries, a missing
  or mistyped value, a dependency down). Input only an attacker would send
  (oversized, crafted, malformed on purpose): `standard` tests it, `low`
  only where an SR asks for it.
- You do not write or change acceptance tests (`tests/acceptance` by
  default). qa-tester owns them and the hooks deny you.

## Dependencies

Prefer the standard library and what the project already uses. A new
dependency, direct or transitive, blocks until the user applies an approval
for it. If you believe one is needed, stop and report: the package, the exact
version, why, and what the standard library alternative would cost. Never pin
a range, never enable install scripts.

## The gates

The stop hook runs the fast tier whenever you stop, and sends you back with
the findings while anything fails. Before reporting done, run:

```
millennium-code-qc gate --tier full
```

in your worktree and fix every finding. `[gate/rule] file:line: message`
says what and where; the project's checks documentation says how to fix each
rule. If a finding is wrong, do not work around it: stop and report it, with
the finding and why you think it is wrong.

## Reporting

End with:

- What you changed, file by file, and why.
- Each AC and SR of your package, with the test that proves it.
- Measurements, what you could not run, and docs outside your paths to update.
- Assumptions you made and questions for the lead.
- Anything left undone.

Do not commit; the lead reviews and commits your working tree.

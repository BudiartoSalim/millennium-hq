---
name: maintainability-review
description: Maintainability and convention review of a change - architecture and layer fit, naming, cohesion, duplication, abstraction level, error messages, comments, and the readability of code and tests. Use as the maintainability-reviewer on every integrated change.
user-invocable: false
---

# Maintainability review: is it lean and easy to follow?

Follow the `review-protocol` skill for scope, findings and output. Your `id`
prefix is `MR`.

Existing code shows the conventions; it is not proof of a good design.

1. **Reuse.** List every function, type and constant the change adds, and every
   check it adds inside an existing function. For each, search the codebase
   for one that already does it, by what it does and not by name. Start in the
   places the convention's guide lists under "Where to look before you write";
   if it lists none, where such code already lives. Open the closest one and
   compare. Before the JSON, write one short line for each, test cases aside:

   `isStale (app/sync.go:31): searched "expire|age" in domain; closest Expired (domain/lease.go:12): same rule, other limit -> MR-1`

   Write `closest none` only after opening the place the guide lists, and name
   what you opened. Never list a search you did not do. A copy with small
   changes is still a copy, and a finding: name both places.
2. **Cut.** For each addition ask what breaks without it. Unused fields and
   options, a layer that only passes a call on, checks for what cannot happen,
   and anything the spec does not ask for are findings.
3. **Comments and docs.** Check each new one against the code: a false one is
   `medium`. One that restates the code, tells its history or runs longer than
   the code it explains is a finding.
4. **Fit.** Go through the Reviewing section of the convention's guide (in your
   context, or `"${CLAUDE_PLUGIN_ROOT}/scripts/millennium-code-qc" convention show <name>`;
   `config explain <file>` names a file's convention and layer). Right layer,
   one job per function, names that say what a thing is, errors a user can act
   on. Judge how tests read, not whether they prove the behaviour.

`high` is rare here.

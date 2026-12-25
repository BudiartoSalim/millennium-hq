---
name: engineering-standards
description: How a millennium engineer implements a work package - scope discipline, unit tests for every behaviour, the project's conventions, dependency rules, and working with the gates rather than around them. Use when implementing production code in a repository checked by millennium.
user-invocable: false
---

# Engineering standards

In this skill, `millennium-code-qc` means the engine command
`"${CLAUDE_PLUGIN_ROOT}/scripts/millennium-code-qc"`. Run it with that full path.

Ship the least code that meets the package and is easy to read. Existing code
shows the conventions; it is not proof of a good design. Report its flaws
outside your package, do not copy or fix them.

If the package asks for a note first, send it and stop until it is answered.

1. **Look.** Before you write a piece, search for code that already does it,
   in the places the convention's guide lists. If no guide lists any, look
   where such code already lives. Call it or extract the shared part, never
   write a second copy. Read the functions you will change, not whole files,
   and no tests yet. Make your first edit within 10 tool calls.
2. **Draft.** Write the smallest version that builds, then one test per
   criterion, reading each test file when you get to it. A question the code
   or a test can answer waits for step 3.
   Small functions, plain names, early returns. Return every error with what
   failed. In a guard, a validator or another check that decides what is
   allowed, allow a list and deny the rest. No new dependency: stop and
   report it.
3. **Attack.** Now try to break the draft with tests: each criterion read word
   by word; empty, limit, one past it, malformed and repeated input; what a
   library call accepts that you did not expect; a step that fails. To see a
   test fail, break a copy in `$TMPDIR`, never the real file. Expected
   values come from the spec. Fix what breaks. Settle each question once.
   In the spec's `low` tier, test input only an attacker would send (oversized,
   crafted, malformed on purpose) only where a security requirement asks for it.
4. **Cut.** Read your whole `git diff`. Delete every line, comment, helper,
   layer, check and test the change works without. A comment says why, in one
   or two lines, or goes. Update the docs in your paths.
5. **Gate.** Run `millennium-code-qc gate --tier full` and fix every finding.
6. **Report**, at most 20 lines: what you reused, assumptions, what you could
   not do or check. Do not retell the diff.
   List every AC and every SR of the package by id, each with the name of the
   test that proves it. If one has no test, say so and why. Name any doc
   outside the package's paths that the change makes wrong.
   If a rule, instruction or check of millennium itself blocked right work or
   cost rework, say so in one line; write no file for it.

## Rules that always hold

- Change only the package's paths, never `.millennium/` or the acceptance
  tests. If the work needs another path, stop and report it.
- If a gate seems wrong, or a criterion does not match the evidence it links,
  stop and report it. Do not work around it or pick a version yourself.
- Changed logic needs a changed test, and every changed line in a tested layer
  must run in one. Step 4 never removes a test that does this.
- A suppression or waiver needs a written reason, and only when the tool is
  wrong. A TODO needs an issue link. No secrets in code or tests.
- When you fix a finding, add a test that fails without the fix. Prior
  findings stay closed and their tests keep passing.
- When you rewrite or narrow a protection, test that everything the old one
  denied is still denied. Do not trust your own copy of another program's
  parser: accept only input you tested against the real program.
- Check behaviour on the runtimes the package lists. Measure the hot paths it
  names before and after.

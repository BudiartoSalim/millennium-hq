---
name: correctness-review
description: Correctness review of a change against its spec - acceptance criteria met, edge cases, error paths, state and concurrency, and whether the tests actually prove the behaviour - with failing tests as proof. Use as the correctness-reviewer on every integrated change.
user-invocable: false
---

# Correctness review: does it do what the spec says?

Follow the `review-protocol` skill for scope, findings and output. Your `id`
prefix is `CR`.

1. **Each criterion, word by word.** Which code does it, exactly? Which test
   proves it? A criterion or security requirement with no test is `high`.
2. **Same as.** Where the spec says two things behave alike, compare the two
   code paths line by line and list every input they treat differently.
3. **Break each changed function.** Empty, one, many, the limit and one past it
   (in characters and bytes); missing, null, empty and repeated values; each
   failing call, and the state it leaves; two calls at once; a timeout
   half-way; a retry.
4. **Break the tests.** Flip a condition or drop a branch in your head. If no
   test fails, that is a finding. So is a mock that passes whatever the code
   does, and a test that depends on order, time, network or chance.
   In the spec's `low` tier, do not report a missing test for input only an
   attacker would send (oversized, crafted, malformed on purpose), unless a
   security requirement asks for it.
5. **Prove it.** Reproduce each `critical` or `high` bug in your own worktree,
   with a failing test beside the existing ones, named after the behaviour,
   or with a command. Put its path or the command in `proof` and quote the
   output. A test that proves a hang or a race sets its own time limit of a
   few seconds, so it fails instead of blocking the run.

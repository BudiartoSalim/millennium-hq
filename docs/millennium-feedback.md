# millennium feedback

## Shortening a skill dropped conditions that no test noticed

- Seen: 1 time, last on 2026-12-25, millennium 0.7.0
- Part: the `tech-lead` skill
- What happened: The rewrite kept every rule but lost conditions inside
  them, such as staging deleted files and checking a remote's name before the
  fetch. Model runs passed; the reviewers and a second comparison found them.
- Cost: quality; two more fix rounds.
- Likely cause (a guess): the comparison listed rules, not their conditions,
  and the length limit was tighter than it needed to be.
- Suggestion: when a skill is rewritten, compare old and new condition by
  condition, and have a reviewer do the same.

## Checks that read prose by pattern kept misjudging replies

- Seen: 1 time, last on 2026-12-25, millennium 0.7.0
- Part: the eval cases of the `tech-lead` skill
- What happened: Patterns meant to tell a merge from a refusal to merge were
  extended several times and still failed right replies and passed wrong ones.
- Cost: quality of the measurement; three rounds on the same checks.
- Likely cause (a guess): each fix covered the wordings seen so far.
- Suggestion: ask for a fixed decision line and for commands in fenced
  blocks, and judge only those. 0.8.0 does this for three cases.

## One unreachable service blocks the whole self-audit

- Seen: 1 time, last on 2026-12-25, millennium 0.7.0
- Part: the `deps` gate, `deps/registry-failed`
- What happened: `api.osv.dev` could not be reached from the sandbox, so the
  audit blocked although every other check passed.
- Cost: time; the last step has to be run outside the sandbox.
- Likely cause (a guess): the sandbox's proxy; blocking is the intended
  behaviour.
- Suggestion: keep blocking, but say in the message that the check can be run
  elsewhere, and list the hosts it needs in the docs on sandboxes.

## `scope` always blocks a qa-tester's branch

- Seen: 1 time, last on 2026-12-25, millennium 0.7.0
- Part: the `scope` command, `scope/acceptance-test-changed`
- What happened: The lead checks every package with `scope`. A qa-tester's
  branch changes acceptance tests by design, so it always blocks, and the lead
  must judge each time that this is fine.
- Cost: a real out-of-scope finding is easy to miss among the expected ones.
- Likely cause (a guess): `scope` does not know whose branch it checks.
- Suggestion: a way to say that the branch is qa-tester's.

## The guard refuses harmless commands that mention a protected name

- Seen: 1 time, last on 2026-12-25, millennium 0.7.0
- Part: the shell guard
- What happened: It refused test code with a property whose name starts like
  the rules folder's, and commands that only quoted a protected path.
- Cost: time; agents reworded or split commands, and one dropped its own test
  tool.
- Likely cause (a guess): the guard matches names in a command's text.
- Suggestion: treat a dot after a word character as property access, not as
  the start of a path.

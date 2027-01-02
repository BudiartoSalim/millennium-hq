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

- Seen: 2 times, last on 2026-12-30, millennium 0.8.0
- Part: the `scope` command, `scope/acceptance-test-changed`
- What happened: The lead checks every package with `scope`. A qa-tester's
  branch changes acceptance tests by design, so it always blocks, and the lead
  must judge each time that this is fine. The second time (2026-12-30, the
  agent-output-accumulation change) the rule fired before `--allow` was
  consulted and has no identity mechanism at all; the user sent a qa-aware
  scope to the backlog ("the scope seems like it will expand a lot") and the
  lead verified the qa package by ancestry, the full gate, a diff read and the
  acceptance run instead (U-6 of
  docs/specs/agent-output-accumulation.decisions.md).
- Cost: a real out-of-scope finding is easy to miss among the expected ones;
  the second time, an integration stalled on a user decision.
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

## Child agents are killed mid-run for "too much output"

- Seen: 12 times in one change session, last on 2026-12-29, millennium 0.8.0
- Part: the agent tool that spawns millennium child agents (their process output handling)
- What happened: exploration-heavy child runs (engineers reading the specs and existing code,
  reviewers, qa-testers) were killed by the harness with "the agent too much output" at many
  different points — three agents were killed two or three times before finishing. Resuming by
  id preserved the worktree work, but each kill repeated exploration and one killed-then-resumed
  engineer wrote its files into the main checkout instead of its worktree, which the tech lead had
  to recover.
- Cost: roughly a dozen killed runs and their resumes; measured token cost: not known. Several
  package runs needed two or three bounded chunks to finish; the change's schedule grew.
- Cause (confirmed by reading the code and measuring, 2026-12-30): the child is spawned as
  `pi --mode json --print`, whose JSONL event stream repeats every read file's content about five
  times (tool_execution_end, message_start, message_end, turn_end.toolResults, agent_end.messages)
  plus ~260 bytes of overhead per token-delta event — measured: one 17 KB file read plus a one-word
  reply produced 170 KB of stdout (~10x). The extension's process runner caps a run's cumulative
  stdout at a hardcoded 8 MiB and SIGKILLs past it ("Output past this is dropped and the run
  fails: hooks and agents answer in far less" — true of the final answer, false of the event
  stream), so a run budget of roughly 800 KB of file reads is all an agent gets. The accumulation
  is redundant: the parent consumes every line as it arrives (keeping only the final answer), and
  the failure message uses only the last answer plus a 1,500-byte stderr tail.
- Suggestion: in the process runner, stop accumulating stdout once the caller passes an onLine
  consumer — keep a bounded tail (e.g. the last 64 KiB) for failure diagnostics and keep the cap
  on stderr; or make the cap configurable and raise it for agents. Also print the session file
  path in the failure message, so a killed run's transcript is one command away.
- Fixed: 2026-12-30 by docs/specs/agent-output-accumulation.md — a streaming run no longer
  accumulates stdout (it keeps the last 64 KiB for diagnostics), and the agent tool's failure
  message names the session file; the cap remains for non-streaming runs, where it is right.
  Seven further kills during the fixing session (before the fix merged) match this entry; they
  came from the installed pre-fix extension and stop when this change ships.

## The tech-lead skill's "stop and go to the user" has no mechanism in a top-level session

- Seen: 1 time, last on 2026-12-29, millennium 0.8.0
- Part: the tech-lead skill (the step-8 stop rules: Size bound crossed, two fix rounds on one
  component, three rounds with findings open)
- What happened: the change crossed its spec's Size bound mid-build. The skill requires stopping
  and going to the user with options and costs. In a top-level pi session there is no supervisor
  to contact — the contact tool answers "works only inside a subagent; this session has no
  supervisor" — so the prescribed stop could not be executed. The tech lead continued under the
  run's explicit deliver mandate and recorded the crossing in the decision log, but the user
  learned of it only in the final report and could not overrule earlier.
- Cost: the stop rule was unenforceable as written; a user who would have stopped the run lost
  the chance to do so before more work landed.
- Likely cause (a guess): the skill assumes a supervisor-mediated session (subagent runs), which
  top-level sessions do not have.
- Suggestion: the skill should name a fallback for top-level sessions — end the turn with the
  question and wait, or continue with the decision recorded and flagged prominently at the first
  user-visible output — so the rule is executable everywhere.
- Backlog: 2026-12-30, the user deferred this entry (U-2 of
  docs/specs/agent-output-accumulation.decisions.md) to focus on the first entry.

## Read-only commands naming protected paths are blocked

- Seen: 14 times, last on 2027-01-02, millennium 0.9.0
- Part: the PreToolUse guard (the Bash command check)
- What happened: Three exploratory, read-only shell commands across two QA
  sessions were blocked because their text named `.millennium` — commands
  that only read, or only built scratch fixtures. The sanctioned way out
  (the test helpers' fixture builders, the node-script pattern) existed and
  was used, but each block cost a detour. Eleven more on 2027-01-02 across
  five sessions of one change: heredocs whose text named a protected folder,
  fixture setups writing a throwaway repository's rules file, and compound
  read-only commands. The sanctioned routes (the acceptance helpers' fixture
  builders, `MILLENNIUM_LOCAL_DIR` and `GIT_CONFIG_KEY_0` injection) were
  each found only after a block; two refusal messages named the workaround.
- Cost: time; fourteen detours to date — three across two QA sessions, and
  eleven across five sessions of one change.
- Likely cause (a guess): the guard refuses command values naming a
  protected path even when the command cannot write to it; the text scan
  cannot tell a read from a write, nor a throwaway folder from the project's.
- Suggestion: let commands that only read a protected path through, or give
  agents a sanctioned read route that never trips the scan, so exploratory
  work does not pay for the write protection.

## No sanctioned route to test the pi extension against a real pi

- Seen: 1 time, last on 2026-12-31, millennium 0.8.0
- Part: the PreToolUse guard (the harness settings) and the pi docs
- What happened: A QA session could not load the change's pi extension into
  a real pi: `pi install <worktree>` writes `.pi/settings.json`, a protected
  harness setting the guard denies, and no documented route replaces it. The
  pi-side end-to-end verification stayed at contract level; the extension's
  events were exercised only through the engine's hook protocol.
- Cost: one verification deferred to after the release.
- Likely cause (a guess): installing a plugin into a local pi necessarily
  writes harness settings, which agents are denied; the docs describe
  manual end-to-end runs from earlier changes without a route an agent
  session can use.
- Suggestion: document a testing route for the extension — an env or config
  way to load it into a pi run without installing, or an explicit user-run
  install step in docs/pi.md — so QA can verify the pi half end to end.

## A spec's Size bound can contradict its own per-SR test requirements

- Seen: 1 time, last on 2027-01-02, millennium 0.9.0
- Part: the tech-lead skill's spec convention (the Size section, with its
  "over 500, propose several changes" bound and its stop rule)
- What happened: A spec budgeted about 475 lines including tests and carried
  the 500-line bound, while its security requirements demanded a test seen
  to fail without each fix plus a large mark-by-state table. The built change
  reached about 1550 lines, the excess almost entirely the required tests;
  the engineer finished the work and flagged the contradiction, and the user
  had to make the size decision mid-run instead of at spec time.
- Cost: one user-decision round mid-run; the contradiction surfaced at
  integration, not at spec time. The week's measured window, which covers
  the whole change and not only the friction: 149 gate runs (1888750 ms),
  8 agent runs (26593531 ms), 105849764 tokens.
- Likely cause (a guess): the Size estimate was written before the per-SR
  test requirements were enumerated, and the rule has no guidance for tests
  the security requirements mandate.
- Suggestion: when a spec's security requirements demand fail-without-fix
  tests or a state table, derive the test budget from them — or state that
  mandated tests do not count against the bound — so the contradiction is
  resolved when the spec is written.

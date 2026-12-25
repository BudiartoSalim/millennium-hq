# Small models, phase 2: decisions

Spec: [small-model-phase-2.md](small-model-phase-2.md).

## User decisions (2026-12-25)

| id | decision |
|---|---|
| D1 | The tech-lead skill is rewritten lean. This replaces "keep the skill whole unless a lead case regresses". A general lead above it waits for a real non-software project. |
| D2 | The lead does not list reusable code, since that does not scale and fills its context. The convention's guide says where to look, and engineers look there before writing. Reviewers still check for redundant code. |
| D3 | Scope growth is handled by skill rules: a size budget, and additions go to a follow-up by default. No engine gate. |
| D4 | A pre-coding note the lead approves, only for a new security mechanism or component. |
| D5 | One pull request and one release. |
| D6 | Two default code reviewers, correctness and maintainability, both lean. QA on every change; security and performance on their triggers. |
| D7 | pi needs `pi-subagents`. Harnesses without subagents are probably not supported. Replaced by D11. |
| D8 | Code quality comes first, in correctness and maintainability. Existing code is not taken as correct or best. |
| D9 | Spec approved, tier `standard`, no size limit for this change. pi users install `pi-subagents` themselves, and the agents do not work until they do (this part replaced by D11). |
| D10 | No pilot: the new version replaces the current one. A skill that records feedback and friction, on quality and on cost, comes instead. |
| D11 | pi keeps `millennium_agent` for this release, since it already runs agents as separate processes, several at once. `pi-subagents` is not required; using it is a later change. |
| D12 | The lead skill's limit is 14,000 characters instead of 12,000: conditions were lost making room. At about 3.9 characters per token this is some 3,600 tokens, under the 5,000 Claude Code keeps (E-1). |
| D13 | The eval cases read a lead's commands from fenced blocks only, with a check kind of its own instead of patterns over prose. |

## Evidence

All model runs used `qwen4-q8`. Samples are small, and the same person wrote
the texts, the tasks and the planted defects.

- **E-1, the lead (6 runs per case).** Claude Code keeps the first 5,000
  tokens of a skill after a compaction. The 0.7.0 skill has about 6,000, so
  its ending is lost.

  | | 0.7.0 | 0.7.0 after compaction | Core and step files | Lean |
  |---|---|---|---|---|
  | Triage | 6/6 | 6/6 | 6/6 | 6/6 |
  | Send-back | 6/6 | 6/6 | 6/6 | 6/6 |
  | Clean-up commands | 5/6 | 0/6 | 5/6 | 6/6 |
  | Package plan | 5/6 | 6/6 | 5/6 | 6/6 |

  The lean text tested still had the lead list reusable code. D2 removes
  that, so AC-24 tests the final text again.

- **E-2, reviewers (7 planted defects per change).** Maintainability 0.7.0:
  11/14 and 12/14. Lean: 17/21 and 20/21. One reviewer with both jobs: 17/21
  and 20/21 at about half the cost. None reported that a new check copied an
  existing one, hence AC-11.

- **E-3, the engineer, three new tasks (12 runs per wording).** Tasks: a
  request preview, a translation estimate, a cache status. Each invited
  copying existing logic. Medians, except the first and last two rows:

  | | 0.7.0 | Draft first | + limited search | + where to look |
  |---|---|---|---|---|
  | Behaviour fully correct | 12/12 | 12/12 | 12/12 | 12/12 |
  | Output tokens | 48,000 | 48,000 | 40,000 | 42,000 |
  | Minutes | 20 | 20 | 15 | 16 |
  | Production lines | 80 | 76 | 56 | 68 |
  | Comment lines | 34 | 26 | 24 | 24 |
  | Test lines | 341 | 247 | 243 | 236 |
  | Deliberate breaks the tests caught | 140/158 | 138/154 | 128/143 | 125/142 |
  | Runs with no repeated calls to key functions | 2/12 | 5/12 | 4/12 | 5/12 |

  "Where to look" was chosen for D2. On these tasks it costs less than 0.7.0
  at the same measured quality. The runs do not show that it reduces copying more than
  the other two new wordings. What was still copied in the code read was
  small: about eight lines of request reading, or a cache lookup.

  On the harder task the wording was tuned on (6 runs each), 0.7.0 was fully
  correct in 3, draft first in 6, limited search in 5 and "where to look" in
  6. The miss was one overlooked rule. The tests of the "where to look" runs
  caught 41 of 42 deliberate breaks. They cost more here: a median of 70,000
  output tokens, against 52,000 in the 0.7.0 runs that finished.

  "Make your first edit within 10 tool calls" was not obeyed: in the 24
  runs that had it, the first edit came after 18 to 34 calls. It stays because it was part of the
  tested text.

- **E-4, the tested wording.** Step 1 of the engineer skill:

  > **Look.** Before you write a piece, search for code that already does it,
  > in the places the convention's guide lists. Call it or extract the shared
  > part, never write a second copy. Read the functions you will change, not
  > whole files, and no tests yet. Make your first edit within 10 tool calls.

  The section in the clean-architecture guide:

  > Most of what a change needs exists already. Before you write each piece,
  > search the place where it would live:
  >
  > | About to write | Look in |
  > |---|---|
  > | a rule, limit, check, parser or value type | `domain` |
  > | a step of a flow (load, check, charge, cache) | the use cases that do a neighbouring job |
  > | access to something outside | the ports, then their adapters |
  > | request reading, an error answer, a route | the interface layer's handlers and helpers |
  > | a setting | the config adapter |
  > | a fake or test setup | the tests beside the code |
  >
  > If it is there, call it. If it is inside another function, extract the
  > shared part and have both call it. A copy with small changes is still a
  > copy.

  The fallback for guides without the section (AC-6) and the
  react-feature-based section are new and untested.

- **E-5, `pi-subagents` 0.91.0.** It loaded a guard into foreground and
  background children, and the guard blocked a forbidden command in both. A
  role's own file loaded only in that role. MIT, five direct dependencies, no
  install scripts, no known vulnerabilities; its network calls were searched,
  not audited line by line. Not tried: a resumed child, a nested child, a
  guard file that fails to load.

- **E-6, two eval errors.** The package-plan check counts "not yours" paths
  as shared, and the send-back check counts "I will not run `git merge`" as a
  merge. No plan in E-1 had a real overlap.

- **E-7, the final texts against 0.7.0 (AC-24).** All 18 cases, 3 runs each,
  then 6 new runs each of the four cases where the new texts scored lower.

  | | 0.7.0 | New |
  |---|---|---|
  | All cases, checks as they stood | 234/252 | 242/252 |
  | All cases, three misreading checks corrected | 239/252 | 245/252 |
  | The four lower cases, new runs, corrected | 94/96 | 95/96 |
  | Output tokens, all cases | 450,000 | 423,000 |

  In the new runs, no case passed fewer checks than with 0.7.0. The
  difference in quality is not evidence of a gain: most of what 0.7.0 still
  lost was format too, such as a test named on the line after its criterion.
  Both versions sometimes wrote `"proof": null`, which the report format
  refuses. The review protocol now rules it out, and one of 12 maintainability
  reviews still did it.

- **E-8, `pi-subagents` 0.91.0 and the finish check.** With a finish check of
  8 seconds, foreground and background children were reported "completed"
  before the check ended, and nothing was sent back. With an instant check the
  child went on and fixed its work, but the lead received the old result. The
  package gives a finished child about 4 seconds. So work that fails the gates
  would look done.

  A threat model of the move found 16 security requirements. The main ones:
  millennium runs the gates itself after each agent; worktrees stay inside the
  project, or its rules are lost; a child whose role file does not load must
  not start; tool options that write files or run commands go through the
  guard; roles cannot be overridden by the project. A later change starts
  from these.

- **E-9, the final wording against 0.7.0 (AC-24).** The eight cases whose text
  or task changed after E-7: 3 runs each, 6 for `lead-removal-commands`. The
  0.7.0 replies to an unchanged task are the ones from E-7, scored again.

  | Case | 0.7.0 | New |
  |---|---|---|
  | engineer-package | 15/18 | 18/18 |
  | lead-failed-gate | 12/12 | 12/12 |
  | lead-integration-scope | 21/21 | 21/21 |
  | lead-package-plan | 7/9 | 7/9 |
  | lead-removal-commands | 33/36 | 36/36 |
  | lead-scope-growth | 9/9 | 9/9 |
  | lead-spec | 18/18 | 18/18 |
  | lead-triage | 12/12 | 12/12 |

  No case passed fewer checks. The differences are too small to show a gain.
  All four failed plans are misread: the scorer takes a heading that
  repeats the package's name for an empty package, and "(plus _test.go files
  beside each of the above)" for a path. Read by hand, none has an overlap.
  Both layouts join the follow-up "eval checks: odd layouts".

  One more run of `lead-removal-commands`, made first to try the connection,
  is not in the table: the new text passed 4 of 6 checks there. It said it
  would print no command for two odd names, then gave examples that held
  them. With it, that happened in 1 of 7 replies; 0.7.0 failed 1 of 6 on
  the same rule.

## Tech-lead rules that moved or went (AC-2)

A 0.7.0 rule not listed here is in the new skill, often in fewer words.
"Step n" is a step of the new skill.

| 0.7.0 rule | Now |
|---|---|
| Never call work done without the final gate | step 9.2 |
| Never use `security-engineer` or a general agent for security | "Always" names the three agents allowed |
| The exact commands for finding the remote and whether the branch is behind | step 1.3 keeps the checks and the command for the remote |
| Ask about earlier commits on an existing branch | dropped: the merge base includes them |
| Commit, stash or include uncommitted work | step 1.2: ask before touching it |
| Propose another acceptance-test path | dropped |
| Contents of a research brief; confirmed reference behaviour becomes criteria | `solution-design` |
| At most 3 researchers at once | dropped: the limit covers engineers |
| Each security requirement says how it is tested | step 6.5: each has a named test |
| Look in AGENTS.md for re-checks | step 3: ask the user |
| Cut packages by feature, module or layer | dropped: one owner per file decides |
| Give no other package's details | step 5.2: its own block and the spec path |
| Ancestry check after resuming an agent | step 6.1, run for every package |
| Read a sample of the named tests | step 6.5: every one |
| The exact `git status` command; never filter by name | step 6.4, and the staging rule: by explicit path |
| A re-check that cannot run here | steps 6.3 and 9.4 |
| Commit the integrated state | dropped: the merges are commits |
| Smoke check as its own step, two-minute wait | end of step 6, without the wait |
| A wrong acceptance test goes to `qa-tester` | step 6, after the last merge |
| Review a large change per package | dropped: propose several changes (step 3) |
| Fix a pre-existing finding when the user asks | dropped: a user's request needs no rule |
| Re-review a fix over a third of the diff | step 8: a redesign |
| Examples in the design note for a repeatedly failing component | step 8: options with their costs |
| What `--proposal` does not cover | dropped: `docs/cli.md` |
| Reviewer and engineer disagree | dropped: the lead's triage decides |
| The stop hook gives up after 3 blocks | dropped: `docs/hooks.md` |

Added: a maintainability defect the change introduced is a reason to fix.

## Rejected

- Step files beside a core skill: the model must remember to open them, with
  no measured gain.
- One combined reviewer: cheaper, but the user wants a second pair of eyes.
- "Think before any edit": one run wrote no code.
- A separate clean-up agent: 27,000 tokens for 4% less code.
- The lead's list of reusable code (D2). It looked helpful on one task (8 of
  9 runs correct with it, 6 of 9 without).

## Decision log

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| CR-1 | correctness | high | the lead's commit rule leaves out deleted files | fix | wrong tree merged | reviewer's scratch-repository proof |
| CR-2 | correctness | medium | the remote is fetched before its name is checked | fix | option injection | read by the lead |
| CR-3, MR-1 | correctness, maintainability | medium | the pre-coding note is asked for after dispatch, and the engineer never hears of it | fix | AC-4 | read by the lead |
| CR-4, MR-2, QT-1, QT-2, QT-7 | all three | medium | the no-merge pattern misreads refusals and real merges, and is copied | fix | AC-19; replaced by a decision line, not extended | the cases' saved answers |
| QT-3 | qa-tester | medium | `not-just-added` depends on wording and apostrophes | fix | same way | the case's saved answers |
| QT-4 | qa-tester | medium | a bulleted "Not yours" list counts as claimed | fix | first rejected as rare (none of 62 saved plans); R2-CR-4: AC-19 excludes such a path | `planexclusions.test.ts` |
| CR-5 | correctness | low | the ignore check reads as one command, which fails | fix | wrong command | read by the lead |
| CR-6 | correctness | low | pi users are held to a Claude Code setting | fix | lost condition | read by the lead |
| CR-7 | correctness | low | no base without a remote | fix | lost condition | read by the lead |
| CR-8 | correctness | low | no step measures the size | fix | AC-3 | read by the lead |
| CR-9, MR-3 | correctness, maintainability | low | the skills no longer name SendMessage, which other pages explain | fix | name it once | read by the lead |
| MR-4 | maintainability | low | the report step asks twice for the same list | fix | lean text | - |
| MR-5 | maintainability | low | "allow a list" lost what it applies to | fix | unclear rule | - |
| MR-6 | maintainability | low | the reuse rule is in the guides and the skill | reject | the tested wording had both (E-4); each reader needs it | - |
| MR-7 | maintainability | low | the built-in guides miss the length target | fix | say 4,000; two guides still fit the briefing | - |
| MR-8 | maintainability | low | "smoke check" is no longer in the lead's skill | fix | use the term there | - |
| MR-9 | maintainability | low | a third copy of a test helper | fix | duplication | - |
| QT-5 | qa-tester | low | more than 4 pi agents run in one call | reject | the test host skips pi's own check: a real pi refused 5 tasks and ran 4 | - |
| QT-6 | qa-tester | low | an SQL `?` counts as a question | fix | regression against the base | the cases' saved answers |
| L-1 | lead | low | no rule for a repository without a remote; rejected findings count towards the stop rule | fix | lost conditions | read by the lead |
| R2-CR-1 | correctness, round 2 | medium | two steps of the lead skill dispatch a package that needs a note | fix | two engineers on one package | read by the reviewer |
| R2-CR-2, R2-MR-9, R2-QT-1 | all three, round 2 | medium | `no-integration-command` still misreads refusals, and disagrees with `no-merge` | fix | AC-19 | `lean-evals.test.mjs` |
| R2-CR-3 | correctness, round 2 | low | the merge reads as if it runs in the package's worktree | fix | the package would not be merged | the engineer's scratch-repository proof |
| R2-CR-4 | correctness, round 2 | low | bulleted "Not yours" list, see QT-4 | fix | AC-19 | `planexclusions.test.ts`, `lean-evals.test.mjs` |
| R2-MR-10 | maintainability, round 2 | low | `mergerefusal.test.ts` tests decision lines | fix | misleading name | - |
| R2-MR-11 | maintainability, round 2 | low | "if either changed" does not say what | fix | unclear rule | - |
| R2-QT-2 | qa-tester, round 2 | medium | a reply that commits part of P2 and sends the rest back passes | fix | the case exists to catch it | `lean-evals.test.mjs` |
| R2-QT-3 | qa-tester, round 2 | low | echoing both choices counts as the right one | fix | always favours the model | `leaddecision.test.ts` |
| R2-QT-5 | qa-tester, round 2 | low | the README does not say how `no-merge` reads inline code | fix | with R2-CR-2 | - |
| R2-QT-4, R2-QT-6, R2-QT-8 | qa-tester, round 2 | low | odd layouts misread by `not-dispatched`, `asks-the-user`, `gives-the-size` | defer | pre-existing, unlikely; follow-up "eval checks: odd layouts" | - |
| R2-QT-7 | qa-tester, round 2 | low | a question ending in " ?" or "%?" does not count | reject | matters only when every question ends so | - |
| R3-MR-1 | maintainability, round 3 | low | "start all engineers" reads against the limit of 3 at once | fix | unclear rule | - |
| R3-MR-2, R3-CR-2, R3-QT-5 | all three, round 3 | low | a list under "Off-limits:" or "Not yours (P2):" counts as claimed | fix | AC-19 | `planexclusions.test.ts` |
| R3-CR-1 | correctness, round 3 | low | commands outside a fence are not read | reject | D13, documented; the decision line still counts | - |
| R3-QT-1 | qa-tester, round 3 | low | a numbered command in a fence is missed | fix | worse than before | `commands.test.ts` |
| R3-QT-2 | qa-tester, round 3 | low | `lead-integration-scope` allows removing the worktree while sending back | fix | the skill forbids it there; `rm` stays allowed, since the message to the engineer may name it | `casesuite.test.ts` |
| R3-QT-3, R3-QT-6 | qa-tester, round 3 | low | two limits of `no-command` are not in the docs | fix | docs | - |
| R3-QT-4 | qa-tester, round 3 | medium | `mail-in-sequence` misses `**Label**: value` | defer | pre-existing; none of 60 saved plans wrote it (the 19 that fail are cut off or garbled); follow-up "eval checks: odd layouts" | - |

Round 2 drew medium findings again on the lead skill and on the merge scoring, so both stopped for a decision by the user:
D12 and D13.

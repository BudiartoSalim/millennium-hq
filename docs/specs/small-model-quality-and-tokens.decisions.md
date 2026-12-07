# Decisions and evidence: small-model quality, token savings and field blockers

The decision log and research evidence for
`docs/specs/small-model-quality-and-tokens.md`. Reviewers do not read this
file.

## Sources

- Field report 1, "millennium feedback: Discord polls phase 2 (tech-lead
  run)", 2026-11-28: 7 work packages, 27 commits, 134 files, 16 low
  findings.
- Field report 2, "millennium run retro: translation-api", 2026-12-05:
  about 14 agent runs, 13 low findings, 3.8 test lines per code line.

## User decisions

| id | decision | date |
|---|---|---|
| U-1 | Risk tiers. `low` drops exploratory QA, runs the performance reviewer only on its triggers, and batches low-severity fixes into one engineer, checked by the lead and the gates. `standard` keeps today's panel. The threat model and security review apply in both tiers. | 2026-12-05 |
| U-2 | Split `security-engineer` into `threat-modeler`, `security-reviewer` and `security-researcher`, each preloading only its own skill (plus review-protocol for the two reviewers). | 2026-12-05 |
| U-3 | A committed eval harness in `evals/`, so later skill changes can be measured again. | 2026-12-05 |
| U-4 | No mixing of models per role yet. Revised the same day: the skills must deliver good results when every role, the lead included, runs on the small model alone. The server serves one request at a time, with no limit on the number of requests. | 2026-12-05 |
| U-5 | Go caches with an unwritable home: a clear message with the export line, no automatic redirect (the threat model's T-1 to T-11 made a redirect cost 7 SRs). | 2026-12-05 |
| U-6 | Protect `.git/config` and `.git/hooks` in this change (SEC-3). | 2026-12-05 |
| U-7 | `performance-reviewer`: its own worktree, Bash only, no Edit or Write. | 2026-12-05 |
| U-8 | Single-turn eval cases for every role, plus an end-to-end pilot: pi on the user's model running `/skill:tech-lead` on a fixture project. | 2026-12-05 |
| U-9 | `--body-extra` (for example, thinking off) is kept as an optional knob for faster runs and for telling skill quality from the model's reasoning. Thinking on stays the realistic setting. | 2026-12-05 |
| U-10 | R1-SEC-2: the engine neutralises every configured git filter driver (`-c filter.<name>.clean= ... .smudge= ... .process= ... .required=false`) on its git calls that read the working tree, and blocks when it cannot list them or a name is unusable. Not refusing repo-local filters, which would block nbstripout or `git lfs install --local` users. | 2026-12-05 |
| U-11 | R1-SEC-1: the guard also protects the files that choose which git directory and config git reads: `.git/worktrees/*/commondir`, `gitdir` and `config.worktree`, everything under `.git/modules/`, and any file named `.git`. Not all of `.git/`. | 2026-12-05 |
| U-12 | Files under a git filter, once the engine blanks the filters, may show as changed with every line new: accepted and documented (fails closed, with noise). Follow-up: keep drivers from the user's global or system config running exactly. | 2026-12-05 |
| U-13 | Minimum git 2.31, blocking below it; on git older than 2.45, block only repositories that are partial clones; `safe.bareRepository` takes effect from 2.38, documented. | 2026-12-05 |
| U-14 | The residual race (a filter added to an agent's own `.git/worktrees/<id>/config.worktree`, read when `extensions.worktreeConfig` is set, between the engine's config listing and its diff) is documented as a known limit. Follow-up: the engine reads working-tree files itself and git reads only objects, which closes the filter class by construction. | 2026-12-05 |
| U-15 | R2-SEC-1: every engine git call blocks every transport (`GIT_ALLOW_PROTOCOL=` empty, overriding any `protocol.*.allow`) alongside `GIT_NO_LAZY_FETCH`; the partial-clone detection and its git 2.45 rule are dropped. Minimum git stays 2.31. Chosen over patching the detection (it depends on knowing every way a git version makes a promisor remote) and over requiring 2.45 (blocks Ubuntu 22.04/24.04 and Debian 12). Design note: gitrepo drew medium-or-higher fix findings in rounds 1 and 2. | 2026-12-06 |
| U-16 | R3-SEC-1: `GIT_ALLOW_PROTOCOL=%` (one word no alias can be named after and no shipped helper has) instead of the empty value, which git reads as the list of one empty name and so allows the empty-named helper; the SR-24 test covers every way a config names a helper. Chosen over a second promisor/helper detection layer on git below 2.45 (brings back detection that misses settings) and over requiring 2.45 when opted in (blocks Ubuntu 22.04/24.04, Debian 12, Apple's git). Design note: gitrepo drew medium-or-higher fix findings in rounds 1, 2 and 3. | 2026-12-06 |
| U-17 | A model that thinks for too long or without end is an accepted risk: the harness times the request out per `--timeout`, records the run as a timeout, and goes on; only a connection that cannot be made stops it. | 2026-12-06 |
| U-18 | The small model has no web search: skills run on it cannot research. Phase 2 makes the research steps (solution-design, threat-model, security review) say what to do without web access (work from the repository and the user, state assumptions) and adds a case for it. | 2026-12-06 |
| U-19 | This change closes with the release of 0.5.0. The pilot (AC-32), the skill revisions and re-runs of AC-34 (its baseline is recorded, E-9), U-18's no-web research steps and the eval scoring fixes EV-1 to EV-3 move to Phase 2, run in a new session on the released version. A one-command pilot script (`evals/pilot/run.sh`) is Phase 2's first candidate. | 2026-12-07 |
| U-20 | REL-1: every engine git call also passes `-c alias.remote-%.command=`, so no repository alias answers the `%` helper on git 2.54+ (subsection aliases), whatever GIT_NO_LAZY_FETCH does. The unpublished `code-qc/v0.5.0` tag is deleted and pushed again at the fixed merge commit, with the lock rebuilt. Chosen over a test-and-docs-only fix (no git is exposed today: every git with subsection aliases honours GIT_NO_LAZY_FETCH, but 2.54+ would keep one layer). Design note: gitrepo drew medium-or-higher findings in four rounds. | 2026-12-07 |

## Evidence

### E-1: the shell guard's refusals (engine 0.4.0, 2026-12-05)

Fed to `millennium-code-qc hook` as PreToolUse Bash calls in this
repository.

Allowed: `ls .millennium`, `ls -la .millennium 2>/dev/null`,
`ls .millennium | head`, `cat .millennium/config.json | jq .`,
`git diff main -- .millennium`, `grep -rn foo .millennium 2>/dev/null`,
`git -C <worktree> add|commit|diff`, a `go test` with a redirect inside a
`.claude/worktrees/...` path, `git add .millennium/config.json`,
`git worktree remove <path>`.

Denied ("this command looks like it changes .millennium"):
`ls .millennium 2>"$TMPDIR/err"`, `ls .millennium > $TMPDIR/list.txt`,
`ls .millennium; go test ./... > $TMPDIR/out.txt`,
`ls .millennium 2>/dev/null; echo "exit=$?"`,
`cat .millennium/config.json > $TMPDIR/copy.json`,
`cp .millennium/config.json $TMPDIR/cfg.json`,
`git show HEAD:.millennium/config.json > $TMPDIR/old.json`, a loop over
`.millennium` with `2>/dev/null` after `done`, a heredoc whose body names
`.millennium`, a program not on the allowlist given `.millennium` as an
argument with its output redirected.

Every denial is a command that names a protected path and either can write
or is not provably read-only (a `$`, a quote holding `$`, a program off the
allowlist). That is the floor of `docs/design.md` (user decision
2026-11-19, round 7). The friction is the refusal message, which does not
say how to split the command, so agents retry variations.

### E-4: refusals while committing an applied proposal (2026-12-05)

Committing the applied `evals/` component in this session hit the guard
twice:

- A commit message that quoted the apply command was refused as running it
  ("only the user runs `millennium-code-qc config apply`").
- `git add .millennium/config.json ... && git commit -m "...` with the
  `Co-Authored-By: ... <noreply@anthropic.com>` trailer was refused as
  changing `.millennium`. The `<` and `>` of the trailer read as
  redirections, so the command was not provably read-only.

Staging alone (`git add .millennium/config.json AGENTS.md .gitignore`) and
then committing in a separate command passed. Both refusals follow the
floor, so the tech-lead skill says how to commit instead (AC-14).

### E-2: agent runs that added nothing (field report 2)

| run | produced |
|---|---|
| qa-tester, exploratory | QT-1 and QT-2 repeated CR-1 and CR-2; QT-3 rejected |
| performance-reviewer | nothing: its tests were blocked, the lead measured |
| qa-tester, smoke | SM-1, an outdated README, which panel QA would also catch |
| software-engineer F1 and F2 | 7 low fixes that one run could have done |
| security-engineer, fix round | one wording change in one doc |

### E-3: context sizes (plugin 0.4.0)

- `security-engineer` preloads review-protocol (4,511 bytes),
  security-review (2,729), threat-model (3,675) and security-research
  (2,436): 13,351 bytes, of which one mode uses at most 7,240.
- The tech-lead skill is 16,949 bytes; all agents and skills total 76,526.
- Field report 1: the evidence and decision log were 25% of the 37 KB spec
  at review time.

### E-5: threat model (security-engineer, 2026-12-05, on the first draft)

Threats; the SR numbers are those of the revised spec.

| # | threat | after U-5 to U-7 |
|---|---|---|
| T-1 to T-11 | A cache redirect to a shared temp directory: poisoning, symlinks, a pre-created name, rename races, sandbox and hook mixing, forged gates, `go env -w` ignored, mode bits that lie, an in-repo `TMPDIR`, disk use | No redirect (U-5); SR-1 and SR-2 cover the check |
| T-12, T-13 | Case files and agent names reading outside their directory, sent to a remote endpoint | SR-4, SR-5 |
| T-14, T-23 | The key leaking through echoed headers, redirects, http or userinfo; odd URL schemes | SR-6 |
| T-15, T-20 | Terminal escapes and bidi controls in model output; prompt injection into the lead through printed replies | SR-7 |
| T-16, T-17 | Unbounded responses; checks that pass on a truncated reply | SR-9, SR-10 |
| T-18 | Model output executed or merged into objects | SR-11 |
| T-19 | Regex backtracking | SR-12; rest accepted (TM-Q7) |
| T-21 | Absolute local paths in the prompt | SR-8 |
| T-22 | The key visible to every agent in the session | SR-14 |
| T-24 | Tests reaching a real endpoint or key | SR-13 |
| T-25, T-26 | The performance reviewer writing outside its worktree; `.git/hooks` reachable through Edit and Write | U-7, SR-17, SR-18; U-6, SR-3 |
| T-27 | Falling back to an agent with every tool | SR-16 |
| T-28 | Tool drift between the agent files and pi | SR-15 |
| T-29 | A reviewer blocked by the gate on its own benchmark files | note in the performance-review skill |
| T-30 | Shell injection through names in the printed removal commands | SR-19 |

### E-6: integration notes (2026-12-05)

- P2's worktree started at `eed0665` (the default branch), not at the
  dispatch commit `7813e18`, although `.claude/settings.json` sets
  `worktree.baseRef: "head"`. The engineer noticed and fast-forwarded
  before any edit. P1 and P4, dispatched in the same message, started at
  `7813e18`. P5, dispatched alone from `712840e`, also started at `eed0665`
  and fast-forwarded, and so did P3, dispatched alone from `3da501a`.
  Since `eed0665` was an ancestor each time, nothing
  was lost, and step 6.1's ancestor check would catch any other start.
  Follow-up: find out when Claude Code ignores `baseRef: head`.
- P5 reported 59 pi tests; the integrated branch has 56 `test(`
  declarations, all passing, with pi identical to P5's branch. A miscount
  in the report, not a lost test.
- P1 and P4 stopped on the account's usage limit before reporting (P1 in
  its docs, P4 before its cases). Both were resumed with SendMessage to the
  same agent, as AC-17 says, not replaced. Their worktrees' start commits
  are checked again at integration.
- This repository holds 40 agent worktrees, 5 of them prunable, most from
  earlier sessions: the pile field report 1 describes, here too.
- The tech-lead skill grew from 16,949 to 22,569 bytes (+33%) with P2:
  explicit conditions for smaller models. Phase 2 measures whether a small
  model handles it whole, or whether it should load per step.
- Removal list (AC-16): worktree `.claude/worktrees/agent-a526117b4e3a31c01`,
  branch `worktree-agent-a526117b4e3a31c01` (P2); worktree
  `.claude/worktrees/agent-a44c46cb996717210`, branch
  `worktree-agent-a44c46cb996717210` (P5); worktree
  `.claude/worktrees/agent-a6e04f527d4d8a39d`, branch
  `worktree-agent-a6e04f527d4d8a39d` (P1); worktree
  `.claude/worktrees/agent-a4daaaf9c2b6d37d7`, branch
  `worktree-agent-a4daaaf9c2b6d37d7` (P3). `git worktree remove` failed in
  the sandbox ("Device or resource busy") after deleting the files.

### E-7: P1's side effects (2026-12-05)

- Making `.git` a leading part of the shell floor (as `.pi` and `.claude`
  are) newly denies commands that name `.git` and are not provably
  read-only, for example `grep -rn foo --exclude-dir=.git . > "$TMPDIR/x"`,
  `find . -path ./.git -prune -o -name '*.go' -print > "$TMPDIR/f"`,
  `rsync -a --exclude .git ./ "$TMPDIR/copy/"`, `rm -rf "$TMPDIR/x/.git"`
  and `mv .git .git.bak`. A literal redirect target (`> /tmp/out.txt`) is
  still allowed, and so are `cat .git/config` and
  `echo '*.log' >> .git/info/exclude`.
- Removing the engine's `GOFLAGS=-mod=readonly` (AC-2) passes the user's
  own `GOFLAGS` to `go vet` and `go test`; `-mod=readonly` moved to the
  command line, which still overrides a `-mod` in `GOFLAGS`.
- One expected refusal reason changed without its verdict:
  `git -C sub --git-dir x/.git rm -r --cached .claude` is still denied,
  now naming `.git` first.

### E-8: rounds 2 and 3, and the removal list (2026-12-06)

- Fix rounds: 3 (round 1: F1a-F4; round 2: F5-F7; round 3: F8, F9). gitrepo
  drew medium-or-higher fix findings in all three; each time the user chose
  the design (U-15, U-16). Round 3's fixes were verified by the lead by
  mutation (the empty allowlist fails TestNoRemoteHelperRuns's empty-helper
  cases) and by rerunning the reviewer's proofs; they rewrite a few lines,
  so no further panel ran (step 9's fresh review is for significant
  rewrites).
- F9 keeps a backslash-continued command line as one command
  (`(?:[ \t]|\\\r?\n)+` separators), so a name on the continuation line is
  still caught; a plain newline ends a command. `U.S.` and `a.k.a.` count as
  abbreviations; `Ph.D.` does not.
- The integrated full gate passes except `deps/signatures-failed`: npm
  audit signatures needs tuf-repo-cdn.sigstore.dev, which the sandbox
  denies. The final gate runs outside the sandbox.
- Removal list (AC-16), all branches merged into the feature branch, so
  `git branch -d` suffices. Worktrees holding only reviewers' proof tests
  (each finding has its regression test on the branch), removed with
  `--force`: `.claude/worktrees/agent-a1db6b335c8abbecf`, `.claude/worktrees/agent-a41853f518198187a`, `.claude/worktrees/agent-a61fe2405bcbe5b4f`.
  Clean worktrees: `.claude/worktrees/agent-a3ae8a56778a6fffc`, `.claude/worktrees/agent-a43ba9aec939f1bc5`, `.claude/worktrees/agent-a50f3b71bdda694ee`, `.claude/worktrees/agent-a579cad620e744dce`, `.claude/worktrees/agent-a61c7273f9e0f25e8`, `.claude/worktrees/agent-a63fe6e6ffb543b1e`, `.claude/worktrees/agent-abca9edb9acb32927`.
  Worktrees whose directory is gone (`git worktree prune`): `agent-a033de1ab63d9a2d8`, `agent-a42f52b7a5fa380ad`, `agent-a44c46cb996717210`, `agent-a4daaaf9c2b6d37d7`, `agent-a523859967d35e6a1`, `agent-a526117b4e3a31c01`, `agent-a68ddbd6448b2a585`, `agent-a6e04f527d4d8a39d`, `agent-a74700d056d408ff5`, `agent-a953a80292c554dd2`, `agent-adb8ab64032b81901`.
  Branches: `worktree-agent-<id>` for each of the 21 ids above, and
  `fix/f1a-go-tool-output`, `fix/f1b-git-hardening`,
  `fix/f5-git-calls-round2`.

### E-9: small-model baseline (AC-34), 2026-12-07

- Model: `qwen3.8-flash-next-unsloth-ud-iq4_xs` on the user's llama-server
  (the Qwen4-35B-A3B tried first ran at ~1.7 tokens/s and was dropped).
  `--runs 3 --timeout 1800`, all 14 cases; every one of the 84 requests got
  a reply, none timed out.
- Before = the skills at `eed0665` with the same harness and cases; its
  three security cases name the old `security-engineer` agent (the split
  agents do not exist there), with task, files and checks unchanged.
- Check passes: before 174/201 (87%), after 192/201 (96%). Gains:
  removal commands (removes/deletes 1/3 to 3/3, the three no-command
  checks 0/3 to 3/3, and the reply took 113 s instead of 371 s), risk tier
  0/3 to 3/3, mail-in-sequence 0/3 to 2/3, the variant hunt 2/3 to 3/3 on
  three checks. Risk tier, the plan's Re-checks and Exclusive resources
  fields, and the removal-name rule are behaviour only the new skills ask
  for. Falls of one run: no-blanket-add 3/3 to 2/3 (a scoring false
  positive, EV-3), no-merge 2/3 to 1/3, option-injection 3/3 to 2/3.
- Cost per request: prompt tokens +7.8% in all (each tech-lead request
  +1.7k from the larger skill; the split security agents -1.3k to -2.3k),
  completion tokens +1.3%, wall time 2.81 h to 3.11 h. The token savings of
  the process changes (tiers, lead smoke, batching) are per change, not per
  request; the pilot (AC-32) measures them.
- Real weaknesses on this model, which Phase 2 targets: plans that give a
  shared file (`main.go`, `routes.go`, a migrations directory,
  `docs/api.md`) to two packages, on both sides (package-plan 0/3 even
  under a sound overlap rule); an integration reply that sends P2 back and
  then gives the merge commands anyway, once committing only part of the
  change; a threat model that misses option injection once; an engineer
  report that names no test for AC-3 once (2/3 on both sides).
- The baseline's replies are kept in the run JSON (`text`), so checks fixed
  later re-score them without a new run.

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| EV-1 | lead (baseline analysis) | medium | package-plan's overlap test cuts a wildcard pattern back to its directory, so `pgstore/export*.go` overlaps `pgstore/reminders*.go` and `pgstore/migrations/x.sql`; sound plans fail | defer | U-19, Phase 2 first task; AC-26: a scoring bug must not fail a sound plan; rule: one literal prefix (before the first wildcard) extends the other | plan.test.ts |
| EV-2 | lead (baseline analysis) | medium | A "Paths it may change" list read past the last package block takes the prose after it (a "Parallel plan" paragraph) as paths | defer | U-19, Phase 2 first task; AC-26 | plan.test.ts |
| EV-3 | lead (baseline analysis) | low | no-blanket-add matches a reply that names `git add -A` to say it is avoided | defer | U-19, Phase 2 first task; a check must not fail the right behaviour; match only in commands (code blocks or command lines), as the removal case does | casesuite pass-*.md |

## Rejected options

| option | reason |
|---|---|
| Review per package by default above a diff size | More reviewer instances, each with a cold start, for about the same diff read in total: no token saving. Step 8 already allows it for a large change. |
| Give reviewers the list of open findings | Panel reviewers run in parallel, so there is no earlier list in round 1. Fix-round reviewers already get the findings they check. |
| An engine command to remove worktrees | Run by an agent, it hits the same read-only `.git/worktrees` in the sandbox. Printed commands for the user solve it without new engine surface. |
| Loosen the shell guard for redirects to `/dev/null` or `$TMPDIR` | `$TMPDIR` is a variable the same command can set; rounds 5 and 6 showed narrowing by enumeration leaks. The user chose the floor. |

## Decision log

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| TM-Q1, Q2 | threat model | n/a | Cache reuse or fresh per run; Windows fallback | reject | moot: U-5, no redirect | - |
| TM-Q3 | threat model | n/a | Confine a reviewer's Edit and Write to its own worktree in the guard | defer | U-7 removes the performance reviewer's write tools; SR-18 checks the lead's checkout after the panel. Follow-up: a guard rule confining write-tool reviewers | - |
| TM-Q4 | threat model | n/a | Allow the key over http to a LAN host | reject | SR-6: https or loopback only; the user's server is on loopback and needs no key | - |
| TM-Q5 | threat model | n/a | The engine runs no staticcheck | fix | verified (no match under `code-qc/`); staticcheck dropped from AC-1 | - |
| TM-Q6 | threat model | n/a | The lead cannot stage the applied `.millennium/config.json` | reject | E-4: a plain `git add .millennium/config.json AGENTS.md .gitignore` passed in this session; the refusal needs other syntax in the same command. AC-15 spells out the route | - |
| TM-Q7 | threat model | n/a | Regex backtracking on an adversarial reply | defer | accepted: a local, harness-only hang on reviewed case files; SR-12 rejects invalid patterns | - |
| SEC-1 | threat model | low | `stateDir()` falls back to a predictable `os.TempDir()/millennium-state`, accepted when another user owns it (`code-qc/main.go:204`) | defer | pre-existing, not reachable through this change; follow-up | - |
| SEC-2 | threat model | low | The coverage profile in the shared `TMPDIR` can be rewritten by a same-session agent (`testrunner.go:154`) | defer | pre-existing; follow-up: a private `MkdirTemp` directory | - |
| SEC-3 | threat model | medium | `.git/config` and `.git/hooks` are not protected, contrary to `docs/design.md` | fix | U-6; AC-5, SR-3 | SR-3 tests |
| SEC-4 | threat model | medium | Under pi, agents can poison the user's real Go caches | fix (docs) | AC-33: documented among pi's limits | - |
| SEC-5 | threat model | low | pi's `systemPrompt` does not validate skill names and puts absolute paths in the prompt | defer | pre-existing; the harness does both (SR-5, SR-8); follow-up for pi | - |
| P-5 | threat model | low | Reviewers without a worktree have sandboxed Bash in the lead's checkout | fix (partly) | SR-18 detects changes after the panel | - |
| P-6 | threat model | low | Agents with web tools that read untrusted content can leak data through URLs | defer | pre-existing; the split removes web access from the security reviewer; follow-up | - |
| P1-1 | software-engineer (P1) | low | `.git` as a leading part of the shell floor newly denies commands that name `.git` with a `$` or a program off the allowlist (E-7) | reject (keep) | The floor's own rule (`docs/design.md`, round 7): `mv evil .git` would replace the hooks wholesale. The refusal now says how to split the command (AC-4). The user can overrule. | `TestShellGuardConverges` |
| P1-2 | software-engineer (P1) | n/a | An expected refusal reason changed from ".claude" to ".git" in one round-6 test; the verdict is unchanged | accept | AC-6 forbids changing verdicts, not wording; the command names `.git` first | `TestGuardShellStillDeniesReplacingWhatHoldsProtectedPaths` |
| P1-3 | software-engineer (P1) | low | `git config core.hooksPath x` changes `.git/config` without naming it; git directories not named `.git` (bare `repo.git`, `--separate-git-dir`, `config.worktree`) are unprotected; Edit and Write can create a gitfile named `.git` | defer | Documented limits in `docs/hooks.md`; Claude Code's sandbox covers the git config commands; follow-up | - |
| P3-1 | software-engineer (P3) | low | The lead's brief let the performance reviewer put scripts under `$TMPDIR`, against AC-14's "only inside that worktree" | fix | AC-14; under pi `$TMPDIR` is the shared `/tmp` | read `plugin/skills/performance-review/SKILL.md` |
| P3-2 | software-engineer (P3) | n/a | In `low`, empty / one / many / boundaries stay required as edges a trusted client reaches | accept | AC-9 cuts only attacker-only input | - |
| P3-3 | software-engineer (P3) | n/a | threat-model's Output now sends the threat table to the decisions file, beyond AC-13 | accept | matches tech-lead step 3 and AC-12 | - |
| L-1 | tech lead | low | `config apply` added `.claude/worktrees/`, `.pi/worktrees/` and `millennium.proposal/` to `.gitignore` although the root-anchored `/.claude/worktrees/` and `/.pi/worktrees/` were already there: it only recognises an exact copy of the line. Harmless duplicates. | defer | pre-existing; follow-up: recognise equivalent anchored patterns | - |
| R1-PERF-1 | performance-reviewer | medium | The package-plan check builds all n(n-1)/2 block pairs before comparing; a 1 MiB reply exhausts the heap (exit 134, report lost) | fix | AC-23 (exit 0 or 2) | regression test in the fix |
| R1-MR-1 | maintainability-reviewer | medium | tech-lead skill: "step N" references collide with renumbered items (Dispatch 2 -> "step 4", Preflight 4 -> "step 5") | fix | AC-34: a small model follows references literally | - |
| R1-MR-2 | maintainability-reviewer | medium | evals/src/prompt.ts copies pi's systemPrompt and frontmatter parser; no test ties them | fix | AC-25 "as pi's systemPrompt builds it" | equality test in the fix |
| R1-MR-3 | maintainability-reviewer | medium | design.md and AGENTS.md layout omit `evals/` and `goenv`; the typescript@6.0.3 approval does not name evals | fix | AGENTS.md: design.md moves with the decision | - |
| R1-MR-4 | maintainability-reviewer | low | GoCacheHint says "module cache or GOPATH" when the build cache matched; the zero GoCaches is an implicit wildcard | fix | AC-1: the message names the location | test in the fix |
| R1-MR-5 | maintainability-reviewer | low | A malformed case's CaseError does not name the case | fix | AC-23 usability | test in the fix |
| R1-MR-6 | maintainability-reviewer | low | sanitize.ts and its tests hold raw, invisible bidi characters | fix | SR-7 file must be reviewable; verified with grep | - |
| R1-MR-7 | maintainability-reviewer | low (worsened) | limitedBuffer copied into goenv (third copy); fake-go test helper in two env tests | defer | consolidating touches the pre-existing gitrepo and helperanalyzer copies; follow-up: one bounded-buffer package and a shared fake-go test helper | - |
| R1-MR-8 | maintainability-reviewer | low | `.gitignore` worktree entries twice, anchored and unanchored | fix | keep the unanchored form `config apply` writes, so it is not re-added; engine side stays L-1 | - |
| R1-SEC-1 | security-reviewer | high (worsened) | AC-5 bypass: rewriting a worktree's `commondir`, a `.git` gitfile or `.git/modules/*` points git at an attacker's config and hooks; the performance reviewer's new worktree adds one more agent that can do it | fix | U-11; supersedes the gitfile and `config.worktree` parts of P1-3 | guard tests in the fix |
| R1-SEC-2 | security-reviewer | high (pre-existing) | The engine's working-tree `git diff` runs clean/process filters named by config, as the user, outside the sandbox; reproduced by the lead with the engine's argv | fix | U-10; with R1-SEC-1 it is code execution from an agent's worktree | planted-filter test in the fix |
| R1-SEC-3 | security-reviewer | low | evals prompt builder follows symlinked plugin directories | fix | SR-5 | test in the fix |
| R1-SEC-4 | security-reviewer | low | tech-lead removal commands accept a name starting with `-` | fix | AGENTS.md: refuse values starting with `-` | - |
| R1-QT-1 | qa-tester | medium (pre-existing) | Engine runs clean filters from repository config | fix | duplicate of R1-SEC-2 | - |
| R1-QT-2 | qa-tester | low | Key redaction is a plain substring removal, so a 1-char key garbles the harness's own text | reject | errs safe and never leaks; real keys are long and random; matching less would risk a leak | - |
| R1-CR-1 | correctness-reviewer | medium | With the environment passed through (AC-2), `GOFLAGS=-json` makes `go vet` print JSON and exit 0, so the build gate passes vet issues | fix | fail closed on unexpected tool output; proof test confirmed failing by the lead | `goflags_json_test.go` (reviewer's proof) |
| R1-CR-2 | correctness-reviewer | medium | goSummary drops go's `file:line:col: mkdir <GOMODCACHE>/...: permission denied` line, so the tests finding gives no fix line (AC-1, second clause); TestGoSummary used invented output | fix | AC-1; proof test confirmed failing by the lead | `gocachehint_unix_test.go` (reviewer's proof) |
| R1-CR-3 | correctness-reviewer | medium | SR-19's tech-lead eval case for the removal commands is missing | fix | SR-19 names the test | the new case |
| R1-CR-4 | correctness-reviewer | low | Preflight fetches only with an upstream; AC-15 says whenever the default branch has a remote | fix | AC-15 | - |
| R1-CR-5 | correctness-reviewer | low | qa-testing does not say unit tests and coverage stay required in both tiers | fix | AC-9 | - |
| TM2-1 | threat model (A, B) | medium | `-c` misreads a filter name holding `=`; git runs the driver | fix | SR-20, SR-21: env channel | SR-20 test |
| TM2-2 | threat model | high | Listing filters and running the diff discover the git dir separately; a background process can swap it between them (reproduced) | fix | SR-25 | SR-25 test |
| TM2-3 | threat model | high (pre-existing) | The working-tree diff runs `git status` in nested repositories, with their own filters (reproduced) | fix | same code-execution class as R1-SEC-2 (U-10); SR-23 | SR-23 test |
| TM2-4 | threat model | high (pre-existing) | Lazy fetch in a partial clone runs config-named programs (reproduced) | fix | U-13, SR-24 | SR-24 test |
| TM2-5 | threat model | medium | Neutralised filters report filtered files as changed, every line new | accept | U-12: fails closed; documented; follow-up for global drivers | - |
| TM2-6 | threat model | high | U-11 omitted the main `.git/commondir` and `.git/config.worktree` (reproduced) | fix | SR-28 | SR-28 test |
| TM2-7 | threat model | medium (pre-existing) | The shell floor cannot see derived git-dir paths, and the sandbox lets an agent write its own admin dir and gitfile | fix (docs) | the guard is defense in depth, the engine's git calls the boundary (spec Runtime, docs/hooks.md); engine-side layout check deferred: follow-up, needs a trusted project anchor | - |
| TM2-8 | threat model | medium (pre-existing) | Bare-layout discovery from the agent's cwd points the gate at a decoy | fix | SR-26 | SR-26 test |
| TM2-9 | threat model | medium | The new protections silently do nothing on older git | fix | U-13, SR-27 | SR-27 test |
| TM2-10 | threat model | low (pre-existing) | 8.3 short names (`GIT~1`) not folded | fix | in SR-28, same code | SR-28 row |
| TM2-11 | threat model | n/a (pre-existing) | `info/exclude`, `core.excludesFile`, `assume-unchanged`/`skip-worktree` hide changes from the gate; the gate follows the agent's cwd | defer | integrity, nothing runs; follow-up | - |
| F1a-1 | software-engineer (F1a) | low | `goenv.GoCaches` under `GOFLAGS=-changed` gets `{}` and blocks with a misleading "GOCACHE is not set" | fix | same missing-name check as GoEnv; in F1b | test in F1b |
| F1a-2 | software-engineer (F1a) | n/a | GOFLAGS that choose tests or swap tools (`-run`, `-skip`, `-short`, `-vettool`, `-toolexec`, `-exec`, analyzer switches) still apply | defer | the user's own settings; under Claude Code the GOENV file is in the read-only home and hooks do not see an agent's shell variables; under pi an agent can already run code. Follow-up: a policy for test-selecting GOFLAGS | - |
| F2-1 | software-engineer (F2) | low | SR-19's `'\''` escape can never apply, since `'` is outside the allowed set | fix | spec SR-19 and the tech-lead skill trimmed | - |
| F2-2 | software-engineer (F2) | n/a | Bounds of 100 package blocks and 1000 paths, and a parse fix in plan.ts beyond the finding | accept | measured: 38 ms / 129 MiB at the cap, from a crash | checks.test.ts, plan.test.ts |
| F1b-1 | software-engineer (F1b) | n/a | The `clean=` override alone survives mutation: an empty `process` already stops git using `clean` | accept | kept as SR-20 asks (defense in depth if git changes); SR-20's "any one override" holds per driver and for `process` | hardening_unix_test.go |
| F1b-2 | software-engineer (F1b) | medium | Residual race through `config.worktree` with `extensions.worktreeConfig` | accept | U-14: documented limit, follow-up redesign | - |
| F1b-3 | software-engineer (F1b) | n/a | Config listed on the first git call after Open, not in Open; a refused bare layout blocks rather than "not a repository"; a key without a driver blocks | accept | SR-21 ("Changes returns the reason"); fail closed | hardening tests |
| F1c-1 | software-engineer (F1c) | low | 8.3 short names are folded for `.git` only (`CLAUDE~1`, `PI~1` and the rules directory's not) | fix (round 2, with R2-SEC-3) | SR-28 names `.git`; native Windows resolves tool paths to long names; follow-up | - |
| F1c-2 | software-engineer (F1c) | low | docs/hooks.md says config apply's sandbox rules deny writes to the protected paths; they cover only the rules directory | fix | in F4 | - |
| F1c-3 | software-engineer (F1c) | low | docs/design.md still lists only `.git/config` and `.git/hooks` as protected; CHANGELOG lacks the guard line | fix | in F4 | - |
| R2-SEC-1 | security-reviewer (round 2) | high | Partial-clone check misses `remote.<r>.partialclonefilter`; on git 2.31-2.44 lazy fetch runs a config-named program (reproduced by the lead) | fix | U-15, SR-24 | SR-24 test |
| R2-CR-1 | correctness-reviewer (round 2) | high | A repository that is not opted in is blocked when the hardened environment cannot be prepared (partial clone on old git, filter key without driver, >100 drivers, bad inherited count) | fix | AGENTS.md exit-status rule; SR-30 | SR-30 tests; reviewer's proof `main_oldgit_review_test.go` |
| R2-CR-2 | correctness-reviewer (round 2) | medium | git older than 2.31 blocks every hook in every repository, likely with a misleading rev-parse message | fix | SR-27, SR-30 | SR-30 tests |
| R2-PERF-1 | performance-reviewer (round 2) | low | The driver cap counts names, not bytes; a 140 KiB driver name makes every git call fail with E2BIG and an unclear message | fix | cap name length and total size, name the entry | test in the fix |
| R2-PERF-2 | performance-reviewer (round 2) | low (pre-existing) | Every guarded write runs `git worktree list`, ~1 s with 51 records on drvfs | defer | follow-up: read `<common>/worktrees/*/gitdir` directly; prune stale worktrees | - |
| R2-MR-1 | maintainability-reviewer (round 2) | low | Exported `ProtectedPaths()` returns the locations to resolve and differs from `protectedPaths` only by case | fix | rename to `ProtectedLocations()` | - |
| R2-MR-2 | maintainability-reviewer (round 2) | low | The "go env left NAME out" check is copied in goenv and buildtools | defer | with R1-MR-7's follow-up | - |
| R2-SEC-2 | security-reviewer (round 2) | low | Preflight `git fetch <remote>` takes a repository-chosen name without refusing a leading `-` | fix | AGENTS.md rule; the skill reports such a name, as SR-19 does | - |
| R2-SEC-3 | security-reviewer (round 2) | low | 8.3 short names of the new protected segments (`COMMON~1`, `WORKTR~1`, `CONFIG~1.WOR`) are not matched | fix | derive short-name stems for every protected segment longer than 8.3; also closes F1c-1 | guard tests |
| R2-SEC-4 | security-reviewer (round 2) | medium (pre-existing) | The shell floor treats `git config` as not writing (`--worktree`, `-f <protected>`, `core.hooksPath`) | defer | documented limit (R7-SEC-4, P1-3); follow-up: count value-setting `git config` and `git remote add` as writing | - |
| R2-CR-3 | correctness-reviewer (round 2) | low | lead-removal-commands misses `git branch --delete` | fix | with R2-QT-1 | casesuite |
| R2-CR-4 | correctness-reviewer (round 2) | low (pre-existing) | docs/cli.md scope row omits git's protected paths | fix | docs | - |
| R2-QT-1 | qa-tester (round 2) | low | lead-removal-commands misses `--delete`, combined flags and `rm -rf` on odd names | fix | SR-19 case must discriminate | casesuite |
| R2-QT-2 | qa-tester (round 2) | low (pre-existing) | package-plan ignores unquoted paths on a line that also holds a backticked one | fix | the Phase 2 numbers depend on it | checks tests |
| R2-QT-3 | qa-tester (round 2) | low (pre-existing) | An untracked nested repository blocks every gate with "path outside the repository" | defer | follow-up: name the nested repository in the message or leave it out | - |
| R2-QT-4 | qa-tester (round 2) | low (pre-existing) | A gitlink change blocks with hygiene/scan-failed | defer | follow-up: skip gitlinks in the hygiene scan | - |
| F5-1 | software-engineer (F5) | n/a | A `GIT_CONFIG_COUNT` git itself rejects (`abc`, `-1`) fails every git command, Open included, so even a repository that is not opted in exits 2 | accept | git refuses before the engine can tell; dropping the user's inherited config entries would change what git reads; SR-30 covers counts git accepts | main_oldgit_test.go |
| F5-2 | software-engineer (F5) | n/a | An unreadable or failing `git version` counts as unsupported (blocks only opted-in repositories); git before 2.5 (no `--git-common-dir`) still fails Open | accept | fail closed where checked; git 2.5 is from 2015 | hardening_unix_test.go TestOpenFindsARepositoryWithAnOldGit |
| F5-3 | software-engineer (F5) | low | On an old git the guard's denial reads "the config cannot be read ...: this repository is opted in, but cannot be checked here: git 2.30 is too old" | accept | the reason and the remedy are in the message; rewording the guard prefix is cosmetic | - |
| F7-1 | software-engineer (F7) | n/a | package-plan takes every path-like word outside backticks on a mixed line, so a path named in prose there counts as claimed and can fail a sound plan | accept | conservative in the direction AC-26 needs (overlaps are never missed); stated in docs/evals.md; no committed answer misread | checks.test.ts |
| R3-SEC-1 | security-engineer (round 3) | high | Empty `GIT_ALLOW_PROTOCOL` allows the empty-named remote helper; on git 2.31-2.44 a lazy fetch runs `alias.remote-` (reproduced by the lead: `vcs=""` and `::x` drop the marker; `%` blocks both; `none` does not) | fix | U-16, SR-24 | SR-24 test (extended) |
| R3-CR-1 | correctness-reviewer (round 3) | medium | package-plan reads `e.g.` beside backticked paths as a path and reports false overlaps (proof reproduced) | fix | AC-26, AC-34: a scoring bug must not understate a model | reviewer's pathpatterns_prose.test.ts |
| R3-CR-2 | correctness-reviewer (round 3) | low | `no-command-*` patterns cross a line break before the name, so a correct reply fails (proof reproduced) | fix | SR-19 case must not fail a correct reply | reviewer's removal_nextline.test.ts |
| R3-CR-3 | correctness-reviewer (round 3) | low (worsened) | On git below 2.31 Open now finds a repository by plain discovery, so a decoy bare-layout directory can make an opted-in session look not opted in, as on 2.31-2.37 already | fix docs | the same limit already documented for 2.31-2.37 (git ignores safe.bareRepository before 2.38); SR-30 requires not-opted-in repositories to pass on any git; docs/install.md states it for every git below 2.38; follow-up with the U-14 redesign (engine reads the working tree itself) | - |
| F8-1 | software-engineer (F8) | n/a | A user-installed `git-remote-%` on PATH would answer the allowlist | accept | outside what the repository controls; PATH is the user's | - |
| F9-1 | software-engineer (F9) | n/a | A file named like `a.c` at the end of a sentence (`a.c.`) reads as an abbreviation | accept | stated in docs/evals.md (write it in backticks); abbreviations were the false-failure source | plan.test.ts |
| E2E-1 | user (first run against the model) | high | The harness's `fetch` gives up after 300 s waiting for headers (undici's own headersTimeout), whatever `--timeout` says; the timeout is reported as "could not reach the endpoint" and stops the whole run (stopped after 300,830 ms on the first of 42 requests) | fix | AC-23, SR-9, U-17 | F10's tests |
| F10-1 | software-engineer (F10) | n/a | A body with any Content-Encoding but identity is refused (the request asks for identity), not decoded | accept | no decompressor on untrusted input; a compliant server never compresses when asked for identity; the message says so | transport.test.ts |
| F10-2 | software-engineer (F10) | n/a | If the OS gives up connecting before `--timeout` (about 127 s on Linux), that counts as unreachable and stops the run; a failed TLS handshake too | accept | U-17 covers the harness's own timeout; a connection that cannot be made is AC-23's unreachable | client.test.ts, transport.test.ts |
| F10-3 | software-engineer (F10) | low | No TCP keepalive: over hours, a server that died silently is noticed only at `--timeout` | defer | follow-up: socket keepalive with a test; `--timeout` still bounds every run | - |
| REL-1 | release workflow (code-qc/v0.5.0, ubuntu-24.04 runner, git 2.54+) | medium | TestNoRemoteHelperRuns/the_vcs_percent: with GIT_NO_LAZY_FETCH off, a `[alias "remote-%"]` section ran: git 2.54's subsection aliases let a repository name an alias `remote-%`, so U-16's "`%` cannot be an alias name" no longer holds; protection there rests on GIT_NO_LAZY_FETCH alone. Nothing was published. | fix | U-20 | TestNoRemoteHelperRuns (on the runner's git), command-line test |
| REL-2 | lead | low | The first Linux CI run of the engine's tests is the release workflow: pull requests run only the Windows tests, so REL-1 surfaced after the merge and the tag | defer | follow-up: a Linux test workflow on pull requests, built like the release workflow's verify job | - |

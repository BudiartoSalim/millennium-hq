# Decisions and evidence: the gate sees the real change

For [gate-sees-real-change.md](gate-sees-real-change.md). Reviewers do not
read this file.

## User decisions (2027-01-02)

| id | decision |
|---|---|
| D1 | Files marked `skip-worktree` or `assume-unchanged` block `gate` and `scope`. Accepted cost: developers who mark local config on purpose must clear the mark or exclude the file. |
| D2 | Accepted and documented: with sparse checkout on, a marked file that was deleted is not reported. The index still holds it, so a commit keeps it. |
| D3 | The 0.9.1 release commit goes last on this branch. |
| D4 | One pull request at a time, each within the size limit; this one comes first. |

## Evidence

Run on an engine built from 185ec4f with git 2.53 on Linux, in throwaway
opted-in repositories, unless it says otherwise.

| id | evidence |
|---|---|
| E-1 | The base's commit or tree replaced by one holding a broken script: `gate --base` exits 0 with "changed files: 0". Without the replacement it exits 2. Plain `git diff` is empty too; `git --no-replace-objects diff` shows the file. |
| E-2 | A replacement made in a linked worktree does the same to the main checkout. |
| E-3 | A replaced blob leaves the file listed. From the code: the engine then reads the replaced content as the old version. |
| E-4 | Either mark on a file, then a breaking edit: exit 0, "changed files: 0". `skip-worktree` also hides a deletion without sparse checkout. |
| E-5 | With `GIT_NO_REPLACE_OBJECTS` in the environment (even "0"), E-1 blocks. An inherited `GIT_REPLACE_REF_BASE` works like a replacement. |
| E-6 | An inherited `GIT_INDEX_FILE` naming an index with a marked entry hides an edit. |
| E-7 | An ordinary sparse checkout passes. With it on, git 2.53 drops the mark of a file that is on disk, and the edit is seen. |
| E-8 | With default config, `--fsmonitor-valid` and a same-size edit with its old modification time hide nothing. |
| E-9 | `git ls-files -v -z` takes 4 ms on 20,000 files. |
| E-10 | The guard allows `git replace` and both `git update-index` marks. |
| E-11 | Read in the code, not run: `ChangedLines` has no `--text`, so a `-diff` attribute leaves it no lines, and the checks on changed lines skip the file. Auto mode blocked the run. |
| E-12 | Read in git's source by the threat modeller, not run: in 2.31 `core.useReplaceRefs=true` wins over the variable; 2.53 is not affected. |

## Threat table

From `millennium:threat-modeler`, which ran no experiments.

| id | threat | severity | disposition |
|---|---|---|---|
| T1 | replaced commit, tree or blob; inherited `GIT_REPLACE_REF_BASE` | high | this change, SR-1 |
| T2 | old git lets config switch replacement back on | medium | this change, SR-1 |
| T3 | files marked `assume-unchanged` or `skip-worktree` | high | this change, SR-3 |
| T4 | `core.trustctime` or `core.checkStat` weakened, then a same-size edit with its old time | medium | follow-up. The modeller put it in this change; the lead moved it out: it needs a protected config write, and its cost on Windows drives is unmeasured |
| T5 | a `-diff` attribute hides changed lines | high | this change, SR-2 |
| T6 | inherited `GIT_INDEX_FILE` | medium | this change, SR-4 |
| T7 | a file name run as shell text from the message | medium | this change, SR-5 |
| T8 | an agent clears a user's own mark and commits local secrets | medium | this change, SR-5 |
| T9 | one unmarked name with a backslash blocks the repository | medium | this change, SR-6 |
| T10 | thousands of marks flood the message | low | this change, SR-5 |
| T11 | a deletion hidden by sparse checkout | low to medium | accept, D2 |
| T12 | reviewers' plain `git diff` is deceived by a replacement | medium to high | first follow-up |
| T13 | a base given by name is moved; not run | high for names, none for a full id | first follow-up |
| T14 | Stop compares with `HEAD`, so it misses committed work | design limit | accept, stated in the Goal |
| T15 | file names read as git patterns | low | follow-up |
| T16 | `core.ignorecase` hides an untracked file that differs in case | low | accept |
| T17 | a mark set and cleared between two git calls | low | accept |
| T18 | config deleted and `HEAD` on an unborn branch reads as never opted in | medium | follow-up; the guard refuses the deletion |

Also accepted as low: a changed submodule entry that is both marked and
excluded no longer blocks inside a component.

## Rejected options

- Compare through a private copy of the index with the marks cleared: more
  code, temporary files, and marks would stay unnoticed.
- Block when the repository has replacements: tools that rewrite history leave
  them legitimately.
- List untracked files by `.gitignore` alone: every user's personal ignores
  would come under the gates.
- A guard rule against the commands: a command can build them when it runs.

## Decision log

Round 1 review (185ec4f..baf52a8), five reviewers. Fix round 2: one engineer
(SEC-1, MR-1..MR-6, PERF-1), one qa-tester (CR-1).
Round 2 re-reviews (610b9ce..8b72daa): security APPROVED (SEC-1 fixed, mutation
and black-box attack sim; no new findings); performance APPROVED (PERF-1
resolved: -10.5 s on the 20k-file sparse fixture; the +50 ms budget holds at
median +18.5 ms); maintainability CHANGES-REQUESTED (MR-7..MR-10 below).

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| QA-1 | acceptance suite (step 6 smoke) | high | sees AC-2 asserted exit 2 on the Stop hook; the hook protocol answers a block as exit 0 + {"decision":"block"} on stdout | fix (round 1, merged baf52a8) | engine right, test wrong: matches docs/hooks.md, hook.go and every existing hook test | fixed AC-2; fails on a pre-fix engine, passes on the fixed one |
| SEC-1 | security-reviewer | medium | `s` (skip-worktree + assume-unchanged, the only time git prints it) mapped to skip-worktree only: a doubly-marked file absent from disk under sparse checkout passes the gate - fail-open at the enforcement point | fix | AC-2 (assume-unchanged always blocks) wins over AC-3's sparse exemption for doubly-marked files; fail closed resolves the spec's AC conflict; git tag semantics verified by three reviewers | new mark-table rows (doubly-marked x present/absent x sparse on/off) + an end-to-end deletion test, each seen to fail without the fix |
| MR-3 | maintainability-reviewer | low | same root cause as SEC-1: the message's "run one of" under-guides a doubly-marked file | fix, folded into SEC-1's | one defect, one owner | covered by SEC-1's tests |
| MR-1 | maintainability-reviewer | medium | the pinned() comment and design.md credit git with reading the last duplicate env value; git reads the first - the real mechanism is os/exec's dedupEnv keeping the last | fix | a false mechanism note risks a maintainer silently breaking SR-4/AC-6 | comment fix; behaviour already pinned by tests |
| MR-2 | maintainability-reviewer | medium | design.md's "git tags a marked gitlink with the lower-case s" is false (a skip-worktree gitlink gets S; s = both marks); hidden.go's tag comment repeats the misreading | fix, folded into SEC-1's | factual error in doc and comments | tag-table tests pin the real semantics |
| MR-4 | maintainability-reviewer | medium | TestEveryParsedGitOutputIsBounded misses the change's two new parsed git calls (ls-files -v -z; config --bool) | fix | the repo's own exhaustiveness property would regress silently | two new table rows, each seen to fail when its bound is removed |
| MR-5 | maintainability-reviewer | low | five hand-written slice-equality helpers where the package's tests use slices.Equal | fix | stdlib, trivial | existing tests pass unchanged |
| MR-6 | maintainability-reviewer | low | elevenHiddenNames re-derives the names elevenHidden builds | fix | SR-5's test could check the wrong names | SR-5's test passes unchanged |
| CR-1 | correctness-reviewer | low | the AC-6 acceptance test cannot fail on the bug it names: the correct path (todo finding) and the broken path (marks error from the injected index) both satisfy blocked() | fix | acceptance coverage that cannot fail is a defect this change introduced; the unit test does distinguish | strengthened AC-6 test, seen to fail when the GIT_INDEX_FILE pin is removed |
| PERF-1 | performance-reviewer | medium | with sparse checkout on, every Stop serially Lstats every skip-worktree path: +40 s per Stop at 19,900 excluded files on a WSL drive; ~270k excluded files would exceed the 540 s Stop budget | fix | introduced by this change; the spec names WSL drives as a runtime; bounded concurrency keeps behaviour identical | behaviour-identical unit table; before/after measurement on a sparse fixture |

Notes (no code change):

- The spec's AC-2 says "exit 2" for the Stop hooks; they answer through the
  hook protocol (exit 0 + {"decision":"block"}, the reason naming the file).
  The behaviour AC-2 asks for - block and name the file - is met and tested;
  the wording reads the hook's exit status as the block, which the protocol
  does not use. Recorded here; the ACs stay as written.
- The spec's Approach sentence "S or s skip-worktree - git tags a marked
  gitlink with the lower-case s" misstates git's get_tag (MR-2, SEC-1).
  SEC-1's fix makes the assume-unchanged bit win for `s`; the spec's sentence
  is corrected with the fix lands, this record is the decision.
- The branch history carries duplicated commits from merged parallel lines
  (identical trees); cosmetic, noted by the correctness reviewer.
- Round 2 (re-reviews of the fix):

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| MR-7 | maintainability-reviewer, round 2 | medium | checkOnDisk copies toolpath.EachInParallel - the repo's only bounded-parallel helper, already used by the worktree-records walk - with a second unexplained bound (8 vs MaxInFlight 16) and none of the helper's boundedness coverage | fix, pending the user's decision (see the stop rule note below) | the helper's contract fits the closure; a later MaxInFlight tuning or helper fix would not reach the copy | delegating restores the helper's bound test; TestDiskCheckFailureBlocksAndNamesTheFirst pins the fail-closed error order |
| MR-8 | maintainability-reviewer, round 2 (+ the security reviewer's observation) | low | sparseIfMarked reads core.sparseCheckout for entries that never take the sparse exemption ('s'-only): one extra git call per Stop, and an unparseable value fails with the sparse-read error instead of the actionable mark error | fix | read the setting exactly when an entry can take the exemption | existing unreadable-setting tests cover the plain-S path; add an 's'-only row |
| MR-9 | maintainability-reviewer, round 2 | low | "Both builders use it" names a second builder that does not exist | fix | comment accuracy | - |
| MR-10 | maintainability-reviewer, round 2 | low | "the first call whose output passes the lowered limit" reads opposite to the row's point | fix | comment clarity | - |
| PERF-2 | performance-reviewer, round 2 | low | the domain guard timing tests exceed their 6 s cap under -race on a loaded machine (guardshellgit_test.go, last touched 9ce50cf) | defer, with a follow-up | pre-existing: this change does not touch the file; it passes without -race | follow-up: a headroom multiplier or running them outside -race |
| OBS-1 | security-reviewer observation, round 2 | low | the CHANGELOG 0.9.1 D2 sentence ("a marked file that is gone from disk is not reported") is incomplete for the doubly-marked exception; checks.md carries it | fix | user-facing doc consistency | docs |

- Stop rule note: code-qc drew medium findings to fix in two consecutive
  rounds (round 1: SEC-1, PERF-1; round 2: MR-7, against the fix's own new
  code). The skill says to stop and go to the user with options and costs;
  asked, with the recommendation to run one more small fix round.
- Round 3 (the user chose the fix round): MR-7 fixed by delegating to
  `toolpath.EachInParallel` (the helper's bound, MaxInFlight 16, and its
  boundedness coverage now reach the path), MR-8/9/10 and OBS-1 fixed; a
  fresh maintainability reviewer APPROVED the fix with no new findings. The
  spec's Approach sentence carried the tag misreading ("`S` or `s` means
  skip-worktree"); corrected with the fix, this record is the decision.
  All reviewers have now approved; no findings are open.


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

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|

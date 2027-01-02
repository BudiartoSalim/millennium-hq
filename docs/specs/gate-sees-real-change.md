# The gate sees the real change

Status: approved by the user on 2027-01-02, ready to build. Design, spec and
threat model are done; the work starts at the package below. Decisions,
evidence and the threat table are in
[gate-sees-real-change.decisions.md](gate-sees-real-change.decisions.md).

## Goal

`gate` and `scope` judge the changed files and lines that git reports.
Ordinary git commands that the guard allows can empty or falsify that report.
This change closes the ways listed here.

It does not make Stop hooks see committed work (they compare with `HEAD`; the
final `gate --base <commit id>` covers that), and it does not protect a base
given by name, which a tag or a moved branch can redirect.

## Acceptance criteria

- **AC-1**: With the base's commit, tree or a blob replaced (`git replace`), in
  any worktree, `gate --base` and `scope --base` report the same as without the
  replacement ([E-1, E-2, E-3](gate-sees-real-change.decisions.md)). An
  inherited `GIT_REPLACE_REF_BASE`, or `core.useReplaceRefs=true` in the
  repository's config, changes nothing.
- **AC-2**: `gate`, the Stop hooks and `scope` exit 2 and name the file when a
  tracked file is marked `assume-unchanged`.
- **AC-3**: The same for `skip-worktree`, unless `core.sparseCheckout` is true
  and nothing is on disk at that path. An ordinary sparse checkout passes.
- **AC-4**: A marked file that the config excludes does not block `gate`. It
  does block `scope`.
- **AC-5**: A `-diff` attribute on a changed file hides no finding.
- **AC-6**: `gate` and `scope` use the worktree's own index, whatever
  `GIT_INDEX_FILE` says in their environment.
- **AC-7**: `docs/checks.md` explains the new message, its fix and the limits
  (D2, a base given by name, `core.ignoreStat` setting marks again).
  `CHANGELOG.md` calls D1 a behaviour change.

## Non-goals

Follow-ups, in this order:

1. Reviewers' own `git diff` is still fooled by a replacement: use
   `git --no-replace-objects` in the review skills. Recommend full commit ids
   for `--base` in the docs.
2. A worktree's `.git` file or `commondir` pointed at another git directory
   (TM2-7): the next engine change.
3. Git's file-time settings (`core.trustctime`, `core.checkStat`): they need a
   write to protected config, and forcing them may slow Windows drives.
4. File names git reads as patterns (`GIT_LITERAL_PATHSPECS`), and an opted-in
   repository made to look new (config deleted and `HEAD` on an unborn branch).

Left alone:

- Personal ignore files (`.git/info/exclude`, `core.excludesFile`): a file they
  hide reaches no commit unless it is added, and then the gate sees it.
- Hand-written index or object files: the planned change in which the engine
  reads the working tree itself (U-14 in `docs/design.md`).
- A mark set and cleared between two of the engine's git calls.
- New guard rules: the guard reads command text only.

## Constraints

- A fast gate with no changes takes at most 50 ms longer than before.
- No new dependency and no config field.
- A repository that is not opted in behaves as today.

## Runtime

Linux, macOS and Windows (Git Bash); git 2.31 and later; Claude Code with its
sandbox, pi without one; repositories on Windows drives under WSL.

- Older gits keep `skip-worktree` on a file that is on disk even in a sparse
  checkout, so the engine looks at the disk itself.
- Git 2.31 reads `core.useReplaceRefs` after `GIT_NO_REPLACE_OBJECTS`.
- Claude Code's sandbox can put a device at a path whose file is absent.
- The engine may be started from a git hook that sets `GIT_INDEX_FILE`.

## Risk

Tier: `standard`. The gate is an enforcement point and reads a repository
agents write. Applies: input, permissions, hot path (every Stop).

## Size

About 160 production, 270 test and 45 doc lines, the acceptance tests
included. This spec, its decisions file and the release commit's generated
lines do not count. At 500, stop and ask the user.

## Approach

- `gitrepo/repository.go`: every git call gets `GIT_NO_REPLACE_OBJECTS=1` and
  `-c core.useReplaceRefs=false`. Calls after Open also get
  `GIT_INDEX_FILE=<gitDir>/index`.
- `gitrepo/source.go`: `--text` on the `ChangedLines` diff.
- New `gitrepo/hidden.go`: one `git ls-files -v -z`. Git's tags mark the bits
  an entry carries on the cached tag: `h` assume-unchanged, `S`
  skip-worktree, `s` both (a skip-worktree gitlink gets `S`). Only marked
  paths are validated. A file carrying both marks is always hidden, since the
  assume-unchanged bit hides whatever sparse checkout says. If any plain `S`
  exists, read `core.sparseCheckout`: when it is off, every `S` is hidden;
  when on, only those with something on disk, where a directory counts as
  present and a sandbox device as absent.
- `domain.ChangeSet.Hidden`, filled by `Repository.Changes` and refused by a
  new use-case check beside `checkLeftOut`, which `RunGates` and `CheckScope`
  call. It is an error, not a finding, so no config can switch it off.

## Security requirements

Each test must be seen to fail without its fix.

- **SR-1**: `Changes`, `ReadAt` and `ChangedLines` ignore replacements. Test:
  real git; and that both the variable and the `-c` option are on every git
  call, since a current git cannot prove the 2.31 case.
- **SR-2**: `ChangedLines` returns the same lines with and without `-diff`.
  Test: real git, through `.gitattributes`. Write this test first: the gap was
  found by reading the code and has not been run.
- **SR-3**: An unknown tag or an unreadable sparse setting is an error. Test: a
  table of each mark, with the path present, absent, a directory and a device,
  sparse checkout on and off, and a submodule entry.
- **SR-4**: An index named by `GIT_INDEX_FILE` is ignored, in the main checkout
  and in a linked worktree. Test: real git.
- **SR-5**: The message names at most 10 files and counts the rest. A file name
  never appears inside a command to paste: it shows a fixed command with
  `<file>`. It says that the mark may be the user's own: ask before clearing
  it, and do not commit that file. Test: names holding `$(x)`, a backtick and a
  newline, and 11 marks.
- **SR-6**: An unmarked tracked file with a backslash in its name does not
  block. Test: Unix only.
- **SR-7**: A repository that is not opted in is never refused for marks or
  replacements. Test: use case with a fake.

## Re-checks

- Any change: `bash scripts/verify.sh` and `bash tests/acceptance/run.sh`, with
  the setup `AGENTS.md` describes.
- After the user pushes: the Linux and Windows CI runs. They go on the final
  checklist.

## Work

One package, because every part meets in `Changes`. It adds a security check,
so the engineer sends a short note on the approach before coding.

```
Package P1: the gate sees the real change
Spec slice: AC-1 to AC-7, SR-1 to SR-7
Runtime: as above
Paths it may change: code-qc/internal/infrastructure/gitrepo/**,
  code-qc/internal/domain/change*.go,
  code-qc/internal/application/usecase/{hidden,rungates,scope}*.go,
  code-qc/internal/application/port/port.go,
  docs/checks.md, docs/design.md, CHANGELOG.md
Contract it builds against: none
Prior findings: TM2-11 in small-model-quality-and-tokens.decisions.md
Docs to update: docs/checks.md, docs/design.md, CHANGELOG.md
Hot paths to measure: the fast gate on this repository with no changes
Re-checks: as above
Exclusive resources: none
Done when: every criterion met with unit tests; fast gate clean
```

- In parallel, `millennium:qa-tester` writes acceptance tests for AC-1 to AC-6
  in `tests/acceptance/`, at most 120 lines. `scope` always blocks that branch
  (a known limit): check it by ancestry, the full gate and reading the diff.
- Reviewers: correctness, maintainability, security, performance and QA.
- Last commit, after the final gate passes: the 0.9.1 release commit (D3), as
  `docs/releasing.md` describes. Run the final gate again after it.
- Do not push, tag or merge. The branch goes back to the planning session for a
  final review against this spec.

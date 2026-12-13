# Eval scoring, Linux CI and engine hardening

## Goal

millennium 0.5.0 left three kinds of follow-up that the skills work in the
next session depends on, and that are best reviewed apart from it
([U-1](eval-scoring-and-hardening.decisions.md)):

1. **Trustworthy eval scores.** Three scoring bugs (EV-1 to EV-3) fail sound
   replies, so the 0.5.0 baseline overstates some weaknesses. Fix them, add a
   mode that re-scores saved replies without the model, and re-score both
   baseline files.
2. **Linux CI on pull requests (REL-2).** The engine's Linux tests first ran
   on GitHub in the release workflow, after the merge and the tag (REL-1).
3. **Engine hardening.** Close the deferred findings that need no new design
   ([U-2](eval-scoring-and-hardening.decisions.md)), and L-2, found while
   planning this change: the TypeScript helper loads a `typescript` package
   from folders above the repository.

Phase 1's spec is `docs/specs/small-model-quality-and-tokens.md`; the finding
ids below are rows of its decisions file unless this change's decisions file
defines them.

## Acceptance criteria

Engine, pi and eval criteria are checked by named tests; the CI criterion by
reading the workflow at the head commit and its run on the pull request.

### Eval harness (`evals/`)

- AC-1 (EV-1): The package-plan check finds two path patterns in different
  packages overlapping only when one pattern's literal prefix (its text up to
  the first `*`, `?` or `[`, or the whole pattern when it has none) starts
  with the other's. `pgstore/export*.go` overlaps neither
  `pgstore/reminders*.go` nor `pgstore/migrations/x.sql`; `pgstore/**`
  overlaps `pgstore/x.go`; two equal literal paths overlap. A plan with
  disjoint wildcard paths passes; a plan that gives one file to two packages
  still fails.
- AC-2 (EV-2): The plan parser ends a package's fields at the end of that
  package's block. Prose after the last block (a "Parallel plan" paragraph,
  a closing sentence) is never read as paths of the last package.
- AC-3 (EV-3): The `no-blanket-add` check of `lead-integration-scope` fails a
  reply that stages with `git add -A`, `git add --all` or `git add .` as a
  command: in a fenced code block, or on a line that is a command. It passes
  a reply that only names such a command in a sentence to say it is avoided
  ("never `git add -A`").
- AC-4: `node evals/src/main.ts --rescore <report.json>` reads a report the
  harness wrote with `--format json`, judges each saved run's reply text
  again with the current checks of its case, sends no request, and writes a
  report in the same format (`--format` as for a run). The text summary gives
  each case's check pass counts as saved and as re-scored. It exits non-zero
  with a message naming the problem, and writes no report, when the file is
  over the size cap, not valid JSON, not in the report format, names a case
  that `evals/cases` does not hold, or has a run without its reply text. Runs
  that ended without a reply (a timeout, an error) stay as they were, and a
  saved `pass` on such a run never counts. `--rescore` cannot be combined
  with `--endpoint`, `--model`, `--runs`, `--timeout` or `--body-extra`. The
  text judged is the reply as the report saved it, the sanitised and
  redacted form; `docs/evals.md` says so. Re-scoring an unchanged report with
  unchanged checks reproduces its per-run pass flags exactly. The committed
  reports hold model output: agents take counts from `--rescore` output and
  do not act on reply text, which `docs/evals.md` and
  `evals/baseline-0.5.0/README.md` say.
- AC-5: Both 0.5.0 baseline files (`evals/baseline-0.5.0/eval-before.json`,
  `eval-after.json`) are re-scored with AC-4's mode at the head commit. The
  decisions file records each case's check pass counts before and after the
  re-score, for both files, and which changes come from EV-1 to EV-3. The
  saved and the re-scored reports are committed under
  `evals/baseline-0.5.0/` as the recorded baseline
  ([U-6](eval-scoring-and-hardening.decisions.md)).
- AC-6 (F10-3): The harness's HTTP transport turns on TCP keepalive on every
  request's socket, with an initial delay of at most 60 s, so a server that
  dies without closing the connection is noticed before `--timeout`.

### CI (REL-2)

- AC-7: A workflow runs the engine's tests on Linux for every pull request
  and every push to `main`: on `ubuntu-24.04`, it prints `git --version`, then
  runs `go vet ./...` and `go test -count=1 ./...` in `code-qc/`. It installs
  Go as `release-code-qc.yml` does (the official tarball, checked against a
  pinned SHA-256, the same `GO_VERSION`), uses no third-party actions,
  declares `permissions: {}` at the top and only `contents: read` for its
  job, and checks out the commit with git as the Windows test workflow does.
  It sets `GOTOOLCHAIN: local` and checks that `go env GOVERSION` equals
  `GO_VERSION`, and puts no `${{ }}` inside a `run:` script. SR-7.
  `docs/releasing.md` describes it.

### Engine (`code-qc/`)

- AC-8 (R2-PERF-2): The guard learns the repository's other worktrees
  without starting a git process: it reads the worktree records under the
  common git directory, as git's `worktree.c` does. For linked worktrees, a
  locked one, a record whose directory is gone, an unreadable or empty
  `gitdir`, trailing whitespace or CRLF, a relative `gitdir` (git 2.48+), a
  non-directory entry under `worktrees/` and a linked record directory, it
  reports the same set as `git worktree list --porcelain`. A `gitdir` that
  is not a regular file is never opened (a FIFO would hang), and the call
  blocks naming the record and the fix. A common git directory not named
  `.git` falls back to `git worktree list`. SR-8 to SR-12.
- AC-9 (R2-SEC-4, part of P1-3): The guard counts a git command that changes
  git's configuration as writing the repository's git config, a protected
  path, and refuses it with a message saying why and what to do (for an
  identity in a scratch repository: `git -c user.name=... commit` or
  `GIT_AUTHOR_*`). `git config` (also as `git-config`) passes only in a
  provable reading form: `--get`, `--get-all`, `--get-regexp`, `--list`,
  `-l`, the `get` and `list` subcommands, or one name with known-arity read
  options and no value. Anything else is a write: a value, `-e`, an
  abbreviated or `--no-` option, grouped short options, `--comment`, an
  unknown option, or a word computed at run time. `git remote` passes only
  bare, with `-v`/`--verbose`, `show` or `get-url`. Also counted as writes:
  a git command whose subcommand is not a built-in, run with config injected
  in the same command (`-c alias.*`, `--config-env`, `--exec-path`,
  `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT`/`KEY_n`, `GIT_CONFIG_GLOBAL`,
  `GIT_CONFIG`, `GIT_EXEC_PATH`); `git init` or `git clone` with
  `--template`, or naming `GIT_TEMPLATE_DIR` (writes `.git/hooks`);
  `git sparse-checkout init`/`set`/`add` and `git maintenance
  register`/`start` (write config). Branch, push and submodule upstream
  settings stay documented residuals in `docs/hooks.md`
  ([U-7](eval-scoring-and-hardening.decisions.md)). SR-13 to SR-18.
- AC-10 (R2-QT-3): An untracked nested repository (a real directory, listed
  by git with a trailing `/`, holding a `.git` directory or file) outside
  every component directory and every Go module or TypeScript project the
  gates build no longer blocks: the gate leaves it out, runs no git inside
  it and reads none of its files, and its text report names each one left
  out, with the reason. One inside a component or a built module or project
  still blocks, with a message saying to move it or gitignore it; so do
  symlinks, a `.git` that is a link or FIFO, and any other unexpected
  entry ([U-7](eval-scoring-and-hardening.decisions.md)). SR-19 to SR-21.
- AC-11 (R2-QT-4): A changed gitlink (git's new-side mode 160000, and a
  directory on disk) no longer blocks with `hygiene/scan-failed`: the
  hygiene gate leaves it out and the report names it. A type change from a
  gitlink to a file is scanned. SR-21, SR-22.
- AC-12 (F1a-2): Before it runs any Go tool, the engine reads GOFLAGS from
  the environment and from `go env -json GOFLAGS`, and keeps only an
  allowlist: `-mod=readonly`, `-mod=vendor`, `-tags=` with letters, digits,
  `_`, `.` and `,`, `-trimpath`, `-buildvcs=false`, `-buildvcs=auto`,
  `-modcacherw`, `-count=N`, `-p=N`, `-a` and `-timeout=D`, in `-` or `--`
  form, bools with or without `=true|false`. Anything else (every other test
  flag, `-race`, `-toolexec`, `-vettool`, `-exec`, `-overlay`, `-modfile`,
  `-ldflags`, `-gcflags`, `-buildvcs`/`=true`, `-o`, an unknown flag, a word
  not starting with `-`, a quote) blocks before any Go tool runs, with a
  finding naming the flag (escaped), where it was set (the environment, or
  the `GOENV` file) and the fix. `docs/checks.md` lists the allowlist
  ([U-7](eval-scoring-and-hardening.decisions.md)). SR-23 to SR-26.
- AC-13 (SEC-1): When the engine's state folder falls back to the shared
  temporary directory (no `MILLENNIUM_STATE_DIR`, no `CLAUDE_PLUGIN_DATA`, no
  user cache directory), the engine creates it owner-only and works through
  the opened directory. On Linux and macOS it blocks, naming the folder and
  the fix (`MILLENNIUM_STATE_DIR`), when the final component is a link, not
  a directory, owned by another user, or writable by group or others; on a
  file system that reports 0777 for everything (drvfs) the fallback blocks
  with the same message. On Windows the fallback always blocks with that
  message ([U-7](eval-scoring-and-hardening.decisions.md)). SR-27 to SR-29.
- AC-14 (SEC-2): Each Go coverage profile and Python test report is written
  in a directory the engine creates for that run under a base agents cannot
  write when one exists (`CLAUDE_PLUGIN_DATA`, else the user cache
  directory when writable, else the temporary directory), and removed on
  every return path. It is read only when it is a regular file, without
  following a link, opened without blocking, at most 256 MiB; anything else
  blocks the gate. `docs/checks.md` states the residual: a same-user process
  that can write that base, or Go's own work directory, can forge coverage.
  SR-30 to SR-32.
- AC-15 (L-1): `millennium-code-qc config apply` does not add a worktree
  directory line to `.gitignore` when an equivalent pattern is already there:
  a root-anchored `/.claude/worktrees/` counts as `.claude/worktrees/`, with
  or without the trailing slash. A pattern that does not cover the
  directory, or one under a different path, still gets the line added, and
  the last matching line decides, as in git: a later negation (`!`) of the
  directory means it is not ignored, so the line is added (T37).
- AC-16 (L-2): The TypeScript helper loads `typescript` only from a
  `node_modules` folder inside the repository. When the nearest `typescript`
  is outside it (a `node_modules` in a folder above the repository), or there
  is none inside it, the analysis fails closed with a message naming where
  it looked and how to install the project's dependencies. A `node_modules`
  inside the repository that links elsewhere (pnpm's layout, this
  repository's own test fixture) counts as inside: the place is judged
  before links are followed. The helper never requires a bare `typescript`,
  so neither `NODE_PATH` nor Node's global folders are searched. The
  helper's tests pass whatever `node_modules` folders exist above their
  temporary directories. SR-33. This does not address that the repository's
  own `node_modules/typescript` is agent-writable (T34,
  [U-8](eval-scoring-and-hardening.decisions.md)).
- AC-18 (R1-MR-7, R2-MR-2): The engine's copies of the bounded output buffer
  become one, with two typed modes: refuse on overflow, or keep the head.
  Every parsed output (git, `go env`) uses refuse, so an overflow is an
  error and never a truncated parse. The two copies of the `go env` reading
  become one, as do the fake-go test helpers. SR-35.

### pi (`pi/`)

- AC-17 (SEC-5): Building an agent's system prompt refuses a skill name from
  the agent's file that is not a plain name (after an optional `millennium:`
  prefix: lower-case letters, digits and `-`, starting with a letter, at most
  64 characters), or whose `SKILL.md` is not a regular file inside
  `plugin/skills/`, or is over the size cap. The agent is not started, and
  the error names the agent file and the escaped name. Absolute skill paths
  stay in the prompt, since the agent opens a skill's references by them;
  `docs/pi.md` says so. SR-34.

## Non-goals

- The design-level findings TM2-7, TM2-11, TM-Q3, TM-Q7 and P1-3's git
  directories not named `.git`: they wait for a design session (the backlog
  handover). P-6 moves to the skills session.
- Skill revisions, the pilot script and new eval cases: the skills session.
- Running the pi extension's or the eval harness's tests in CI. AC-7 covers
  the engine, which is what REL-1 showed missing.
- Any new rule that loosens a guard or a gate.
- The pre-existing threats the threat model found beyond this scope: T34
  (the repository's own `node_modules/typescript` run outside the sandbox),
  P2 to P8 and T28. Each is a row of the decision log.
- Tagging and publishing the release. The user does that, following
  `docs/releasing.md`, after the merge.

## Constraints

- No third-party dependencies: the engine uses the Go standard library, the
  harness and the pi extension use Node's.
- The guard runs on every tool call: AC-8 must not make a guarded write
  slower, and AC-9 adds only work linear in the command's length.
- The allowlist of AC-12 must keep working the GOFLAGS that users need for
  ordinary builds (vendoring, build tags, reproducible builds).
- A re-score (AC-4) handles a report of 14 cases x 3 runs (about 0.4 MB)
  within the harness's existing 1 MiB-per-reply bound; the report file
  itself is read with a size cap of at most 64 MiB.
- Every changed engine behaviour is documented in `docs/` in the same change.

## Runtime

- Engine: Linux, macOS and Windows; WSL2 on an NTFS drive (drvfs shows every
  file as the user's, mode 0777); Claude Code's sandbox (bubblewrap on Linux,
  Seatbelt on macOS) with a read-only home and a per-session writable
  `TMPDIR` that other sessions of the same user share
  ([E-4](eval-scoring-and-hardening.decisions.md)). Hooks run outside the
  sandbox. Go as installed, `GOTOOLCHAIN=local` in this repository's checks.
  Minimum git 2.31; the dev machine has git 2.53, GitHub's `ubuntu-24.04`
  runner git 2.54 or newer.
- Harnesses: Claude Code (agents from `plugin/agents`, worktree isolation)
  and pi 1.5.2 (no sandbox; the guard is the only protection).
- Eval harness: Node 24.2 or newer (type stripping), run outside the sandbox
  against the user's llama-server, which is off by default. The re-score
  mode needs no server and runs in the sandbox.
- CI: GitHub-hosted `ubuntu-24.04`, Go `GO_VERSION` from the release
  workflow. For `pull_request`, `github.sha` is the merge commit; a fork's
  pull request gets a read-only token, and runs the workflow file from its
  own head.
- Go reads GOFLAGS with `quoted.Split` (space, tab, `\n`, `\r` separate; a
  quote counts only at a word's start), accepts `-flag` and `--flag`, takes a
  bare bool as true, and applies a flag to every command that defines it,
  `go test`'s test flags and `go env`'s own (`-json`, `-u`, `-w`,
  `-changed`) included. `go test` stamps VCS only when `-buildvcs` or
  `=true` is explicit, and stamping runs git in the repository without
  `core.fsmonitor=false`. `go test -race` needs `-covermode=atomic`; the
  engine passes `set`. The engine module is `go 1.25` (`os.Root` exists).
- Windows: `Lstat` reports a junction as `ModeIrregular` (Go 1.23+);
  `os.Mkdir` ignores permission bits and reported modes are made up.
- git builds `git worktree list` from `<common dir>/worktrees/*/gitdir`:
  every entry, no type check, the whole file read following links, skipped
  when empty or unreadable, trailing whitespace and `/.git` removed; a
  relative path (git 2.48+ `worktree.useRelativePaths`) is joined to the
  record directory and resolved. A FIFO there makes git block. Windows git
  writes `D:/...` and WSL git `/mnt/d/...` into the same records when both
  are used.
- git's `config` subcommands (`set`, `get`, `list`, `unset`,
  `rename-section`, `remove-section`, `edit`) exist from git 2.46.
  parse-options accepts unambiguous long-option abbreviations, `--no-`
  forms and grouped short options; dashed forms (`git-config`) live in
  `git --exec-path`.
- Node's `require('typescript')` searches every ancestor `node_modules`,
  then `$HOME/.node_modules`, `$HOME/.node_libraries` and
  `$PREFIX/lib/node`, with or without `NODE_PATH`.
- State and temporary files: Claude Code's hooks get `CLAUDE_PLUGIN_DATA`,
  which the sandbox cannot write (nor `~/.cache`); pi sets
  `MILLENNIUM_STATE_DIR` to `<agentDir>/millennium/state`, which pi agents
  can write. Whether hook processes inherit the sandbox's `TMPDIR` is not
  verified. The sandbox lets a linked worktree's agent write its own
  `.git/worktrees/<id>/`. On macOS `/tmp` links to `/private/tmp` and
  `TMPDIR` is a per-user 0700 folder.

## Risk

Tier: `standard`
([U-3](eval-scoring-and-hardening.decisions.md)). The change edits the
guard (AC-8, AC-9), the engine's state folder (AC-13), its temporary files
(AC-14), what code the engine loads (AC-16) and which tools it runs (AC-12):
trust boundaries in an engine that runs from hooks on repositories agents
modify.

Applies: input (repository files, git output, GOFLAGS, saved eval reports),
permissions (state folder, temporary files), concurrency (other sessions
sharing `TMPDIR`), hot paths (the guard on every tool call).

## Approach

- **Eval harness.** EV-1 changes `overlaps` in `evals/src/plan.ts` to compare
  literal prefixes; EV-2 bounds `parsePlan` at a package block's end; EV-3
  tightens the case's pattern or adds a command-only match, whichever keeps
  the check kinds simplest. The re-score mode reuses the run's reporting
  path, with a source of replies read from the saved report instead of the
  transport. Keepalive is set on the socket in `transport.ts`.
- **CI.** A new `.github/workflows/test-code-qc-linux.yml`, built from the
  release workflow's verify job and the Windows workflow's checkout.
- **Guard.** R2-PERF-2 reads `<common git dir>/worktrees/*/gitdir` with
  bounded reads, in `gitrepo`, keeping today's port. R2-SEC-4 extends the
  shell floor's reading of git commands in `domain`, beside `gitReplaces`.
- **Gate.** R2-QT-3 and R2-QT-4 change how changed files are listed and how
  hygiene treats a gitlink; both stay fail closed for anything else
  unexpected.
- **GOFLAGS.** The allowlist and its check live in `domain`, next to the
  existing GOFLAGS supply-chain rule in `supply.go`; adapters only read the
  value.
- **State and temp files.** SEC-1 in the composition root's `stateDir` and
  `statestore`; SEC-2 in `testrunner`.
- **Duplication (AC-18).** One bounded-buffer helper with a typed mode and
  one `go env` reader, shared by `gitrepo`, `goenv`, `buildtools` and
  `helperanalyzer`, and one fake-go test helper.
- **L-2.** The helper checks `<d>/node_modules/typescript/package.json`
  lexically for each folder from the project up to the repository root, and
  requires the package folder it finds by absolute path.

## Security requirements

From the threat model ([E-6](eval-scoring-and-hardening.decisions.md)).
Each names its test.

### Re-score (AC-4)

- SR-1: `--rescore` reads only a regular file: `lstat`, open, `fstat`, the
  two compared; at most 64 MiB, read bounded. A link, FIFO, directory or
  larger file exits non-zero with stdout empty. Test: `main.test.ts`, each
  case, a sparse 64 MiB + 1 file included; exit code, empty stdout, stderr
  message.
- SR-2: The report is parsed strictly: an unknown field, a wrong type, an
  `outcome` outside its enum, a duplicate case, a case name that is not
  exactly one of `selectCases()`'s names (never joined into a path), a run
  text over 1 MiB, or more runs than the harness maximum is an error. Test:
  `../lead-spec`, a `__proto__` key, an unknown field, a duplicate, an
  oversized text; each non-zero, no report.
- SR-3: In re-score mode the transport is never called; `--rescore` with
  `--endpoint`, `--model`, `--runs`, `--timeout` or `--body-extra` is a
  usage error. Test: a transport fake that throws; each combination.
- SR-4: Every string carried from the saved report goes through
  `printable()` and redaction again, in text and JSON output. Test: ESC,
  OSC 52 and U+202E in `model` and `endpoint` come out escaped.
- SR-5: A run without a reply keeps its outcome and gets the checks a live
  run records for it; a saved `pass:true` there never counts. Test: such a
  run with `pass:true` adds nothing.
- SR-6: Re-scoring an unchanged report with unchanged checks reproduces its
  per-run pass flags, texts with sanitiser escapes included. Test: a fixture
  report with CRLF and a redacted key.

### CI (AC-7)

- SR-7: The workflow triggers only on `pull_request` and `push` to `main`;
  `permissions: {}` at the top, `contents: read` for its job; no `uses:`; no
  `${{ }}` inside a `run:` script (values through `env`); the token only in
  the checkout step, only through `GIT_CONFIG_COUNT`, never in `.git/config`
  or `GITHUB_ENV`; `GOTOOLCHAIN: local` and `go env GOVERSION` checked equal
  to `GO_VERSION`; Go fetched with `curl --proto '=https'` and checked with
  `sha256sum -c` against the release workflow's value; `git --version`
  printed. Test: acceptance, reading the workflow at the head commit; its
  run on the pull request.

### Worktree records (AC-8)

- SR-8: The reader returns the same set as `git worktree list --porcelain`
  for: linked, locked, directory gone, unreadable `gitdir` (chmod 000 on
  POSIX), empty `gitdir`, trailing whitespace or CRLF, a relative `gitdir`
  (hand-written when the local git is older than 2.48), a non-directory
  entry under `worktrees/`, a linked record directory. Test: `gitrepo`, real
  git in `t.TempDir()`.
- SR-9: A `gitdir` that is a FIFO, directory, device or link is never
  opened; the call blocks naming the record and the fix (`git worktree
  remove`/`prune`). Test: with a FIFO, an error in under 1 s.
- SR-10: A `gitdir` over 64 KiB, more than 10,000 records, or a `gitdir`
  holding a NUL byte blocks. Test: unit.
- SR-11: A relative `gitdir` is joined to its record directory and resolved
  with links, as git does; a remainder that cannot be resolved without `..`
  blocks. On Windows a rooted path with no drive (`/mnt/d/x`) blocks as
  today. Test: unit, Windows path rules included.
- SR-12: The main worktree is `realpath(commonDir)` without `/.git`; a
  common directory not named `.git` falls back to `git worktree list`. Test:
  unit.

### git config writes (AC-9)

- SR-13: `git config`, `git-config` (name compared case-insensitively) pass
  only in a provable reading form; every other form counts as writing
  `.git/config`. Test: domain table, every form in AC-9 plus
  `--bool core.fsmonitor x`, `--type bool a.b c`, `--uns a.b`, `-le`,
  `-f .gitmodules a.b c`, `$C core.x y` denied; each reading form allowed.
- SR-14: The rule applies to every `git` among a simple command's words and
  in nested scripts: `env git config`, `xargs git config`,
  `find -exec git config`, `sh -c '...'`, after `-C`, `--git-dir`,
  `--work-tree`. Test: unit.
- SR-15: A git command whose subcommand is not a built-in counts as a config
  write when config is injected in the same command (AC-9's list). Test:
  `GIT_CONFIG_PARAMETERS="'alias.x=config'" git x core.fsmonitor y` denied.
- SR-16: `git init`/`git clone` with `--template`, or a command naming
  `GIT_TEMPLATE_DIR`, count as writing `.git/hooks`; `git sparse-checkout
  init`/`set`/`add` and `git maintenance register`/`start` as writing
  `.git/config`. Test: unit.
- SR-17: `git remote` passes only bare, with `-v`/`--verbose`, `show` or
  `get-url`; every other subcommand, unknown ones included, is denied.
  Test: unit.
- SR-18: The added work is linear in the command's length. Test: a 1 MiB
  command of repeated `git config --get a.b` within a fixed time bound.

### Nested repositories and gitlinks (AC-10, AC-11)

- SR-19: An entry is left out only when git lists it with a trailing `/`,
  `Lstat` shows a real directory, and `Lstat(<dir>/.git)` a directory or
  regular file; any other entry with a trailing `/` blocks. No git process
  runs inside it and none of its files is read. Test: real git; the nested
  repository's `core.fsmonitor` script never creates its marker; a link to
  a directory, a `.git` link and a `.git` FIFO each block.
- SR-20: A nested repository inside a component directory, or inside a Go
  module or TypeScript project the gates build, blocks with a message to
  move it or gitignore it. Test: unit. Since U-9 (IF-1), every Go module
  and TypeScript project the gates build lies inside a component: a Go file
  whose `go.mod` lies above its component blocks with
  `build/go-module-outside-component`, and a TypeScript file without a
  `tsconfig.json` inside its component with `tsconfig-missing`. So the
  module and project cases reduce to the component case. Test (acceptance,
  AC-10, since it spans the build gate and the left-out check, each
  unit-tested on its own): a nested
  repository beside a Go component inside a module above it gets the block
  for the module, and once the component is widened to the module's
  folder, the move-or-gitignore block.
- SR-21: The text report names every nested repository and gitlink left
  out, with its reason, paths escaped (`%q`). Test: a name holding `\n` and
  ESC.
- SR-22: Hygiene leaves a gitlink out only when git's new-side mode is
  160000 (raw diff) and `Lstat` shows a directory; a type change, or a
  former gitlink that is now a file, is scanned. Test: real git.

### GOFLAGS (AC-12)

- SR-23: The value checked is the union of the environment's and
  `go env -json GOFLAGS` (in the module directory, with the tools'
  environment), split on whitespace; an entry that does not start with `-`,
  starts with `---` or `-=`, or holds `'` or `"` blocks; the name is read
  with one or two dashes removed and cut at `=`; values are checked against
  AC-12's allowlist. Test: domain table, every flag in `-` and `--` forms;
  `-buildvcs`, `-buildvcs=true`, `-race`, `-tags=a\v-toolexec=x` and
  `'-toolexec=x'` block.
- SR-24: A refused GOFLAGS stops the run before go vet or go test starts.
  Test: a fake runner records zero build calls.
- SR-25: The `go env` call always passes `-json`, so a GOFLAGS of `-u` or
  `-w` cannot make it write. Test: real go, `GOENV` a temp file,
  byte-identical afterwards, and the engine blocks.
- SR-26: The finding prints the flag escaped (`%q`), says where it was set,
  and gives the fix (`unset GOFLAGS`, `go env -u GOFLAGS`, or
  `go env -w GOFLAGS=<kept>`); `integrity-weakened` still fires for
  `-mod=mod` and `--mod=mod`. Test: unit.

### State folder (AC-13)

- SR-27 (POSIX): The fallback folder is created with `Mkdir` 0700 and opened
  with `os.OpenRoot`; the handle's `Stat(".")` must show a directory owned by
  `Geteuid` with `mode&0o022 == 0`, and `Lstat` that the final component is
  not a link; parents are not checked; later file work goes through the
  handle. A wrong owner, link, regular file or 0777 folder blocks. Test:
  Unix, an owner-lookup seam for another user (no skipped test); chmod 0777,
  a link to the user's own directory, a regular file.
- SR-28 (Windows): The fallback blocks with the `MILLENNIUM_STATE_DIR`
  message; mode bits are never consulted. Test: unit, run in the Windows
  workflow.
- SR-29: On a file system that reports 0777 for everything (drvfs), the
  fallback blocks with that message; the other folders behave as today.
  Test: unit, fake stat.

### Test reports (AC-14)

- SR-30: Each Go and Python test run gets its own `os.MkdirTemp` directory
  under the private base, removed with `os.RemoveAll` on every return path.
  Test: gone after a pass, a failure and an error.
- SR-31: The profile or report is read only if `Lstat` shows a regular
  file, opened with `O_NOFOLLOW|O_NONBLOCK` (POSIX), `os.SameFile` matching
  the `fstat`, read bounded at 256 MiB; otherwise the gate blocks. Test: a
  fake `go` leaving a FIFO, a link or an oversized file; each blocks in
  under 1 s.
- SR-32: `docs/checks.md` states the same-user residual. Test: docs review.

### TypeScript loading (AC-16)

- SR-33: The helper never requires a bare `typescript`; it checks each
  folder from the project up to the repository root lexically and requires
  the package folder by absolute path; folders above the root, `NODE_PATH`
  and Node's global folders are never reached; a linked `node_modules`
  inside still loads; the error names the folders searched. Test: typescript
  planted only above the temp repository and in a fake `HOME/.node_modules`
  fails closed; a linked `node_modules` inside loads.

### pi skills (AC-17)

- SR-34: After an optional `millennium:` prefix, the name matches
  `^[a-z][a-z0-9-]*$`, at most 64 characters; another prefix is refused;
  `SKILL.md` is a regular file (not a link) inside `<pluginRoot>/skills`,
  under a size cap as in `evals/src/prompt.ts`. Test: `agents.test.ts`:
  `../x`, `..\x`, `/abs`, `a/b`, `A`, `x"><y`, `millennium:../x`,
  `other:foo`, empty, 65 characters, a linked skill directory.

### Bounded buffer (AC-18)

- SR-35: Every parsed stdout (git, `go env`) uses the refuse mode; overflow
  is an error, never a truncated parse. Test: per caller.

## Re-checks

- Changed `evals/src/` or `evals/cases/` -> re-score both baseline files:
  `node evals/src/main.ts --rescore evals/baseline-0.5.0/eval-before.json --format json`
  and the same for `eval-after.json` (once AC-4 exists; no model server).
- Changed `code-qc/`, `pi/`, `scripts/` or `plugin/` -> `bash scripts/verify.sh`,
  in the sandbox with `MILLENNIUM_FIXTURES`, `GOCACHE`, `GOMODCACHE`,
  `GOPATH` and the npm cache under `$TMPDIR`
  ([U-4](eval-scoring-and-hardening.decisions.md)).
- Changed `.github/workflows/` -> the workflow's run on the pull request,
  which the user opens.

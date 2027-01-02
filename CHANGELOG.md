# Changelog

User-facing changes to millennium and its engine, `millennium-code-qc`.
Releases of the engine are tagged `code-qc/vX.Y.Z` (see docs/releasing.md).

## 0.9.1

### The gate sees the real change

`gate`, the Stop hooks and `scope` judge the files and lines git reports,
and ordinary git commands the guard allows could empty or falsify that
report. The engine now closes those ways
(`docs/specs/gate-sees-real-change.md`):

- **Replacements are refused.** `git replace` rewrites what a base, tree or
  blob resolves to; every git call now runs with `GIT_NO_REPLACE_OBJECTS=1`
  and `-c core.useReplaceRefs=false`, so the gates read the real objects.
  An inherited `GIT_REPLACE_REF_BASE`, or `core.useReplaceRefs=true` in the
  repository's config, changes nothing.
- **Hidden files block — a behaviour change (user decision D1).** A tracked
  file marked `assume-unchanged` or `skip-worktree` (`git update-index`)
  hides its changes from every diff; `gate`, the Stop hooks and `scope` now
  exit 2 naming the file, with the fixed commands to clear the mark. The
  check is an error, not a finding, so no config switches it off: a
  developer who marks a file on purpose must clear the mark or exclude the
  path in the config (the gates then pass it; `scope`, which checks every
  changed path, refuses every marked file). An ordinary sparse checkout
  passes: with sparse checkout on, a marked file that is gone from disk is
  not reported (D2), unless it carries both marks, which is always
  reported.
- **The `-diff` attribute hides nothing.** The changed-lines diff runs with
  `--text`, so a `.gitattributes` marking a file `-diff` can no longer skip
  its changed lines.
- **The worktree's own index is used.** An inherited `GIT_INDEX_FILE` — a
  git hook sets one — no longer points the engine at an index an agent
  prepared.
- **A repository that is not opted in behaves as before:** its marks are
  never read and no replacement can reach it.

## 0.9.0

Loop measurements: the engine measures where the development loop spends time
and tokens, and reports it with a new `stats` command. The spec is
`docs/specs/loop-measurements.md`. The measurement is local only: records
live in the engine's plugin data directory, hold no content — no prompts, no
tool arguments, no tool results — and nothing is ever sent anywhere. Every
write is best-effort: a store that cannot be written changes no verdict, no
report and no exit status.

### What is measured

- **Gate runs**, with each gate's own time: every `gate` run and every
  Stop hook records one.
- **Tool calls**: a new `PostToolUse` hook records every successful tool
  completion in every opted-in repository, with its duration.
- **Subagent runs**: Claude Code's `Agent`/`Task` result counters, and in
  pi the `millennium_agent` tool's agents' summed token usage, with
  duration and token counts.
- **Token usage in pi**: the extension records each assistant message's
  model and token counts.

### New command

- **`millennium-code-qc stats`** aggregates the records: counts and
  durations by kind, a per-gate time table and token totals, over the last
  30 days by default (`--project`, `--days`, `--format json`). See
  docs/cli.md.

### The feedback skill cites measurements

- **`/millennium:feedback`** quotes the `stats` numbers in Cost when the
  data covers the friction.

## 0.8.0

Shorter skills, for less code to review and good results on small models. The
spec is `docs/specs/small-model-phase-2.md`; its decisions and evidence are in
`docs/specs/small-model-phase-2.decisions.md`.

### Agents and skills

- **New skill: `/millennium:feedback`** records friction with millennium
  itself in `docs/millennium-feedback.md` in your project. It sends nothing.
  The tech lead uses it at the end of a change that met some. See
  docs/agents.md.
- **The tech lead holds the scope.** The spec states an expected size, and the
  lead comes back to you when the change passes it. Additions become
  follow-ups unless you accept them.
- **The tech lead's skill is short enough to survive a compaction whole**, and
  the lead keeps a notes file outside the repository.
- **Engineers look for existing code before writing more**, then draft, try to
  break the draft with tests, and cut what is not needed. For a new security
  mechanism or component, the lead first answers a short note on the approach.
- **The maintainability reviewer shows its search** for existing code, for
  each function, type, constant and check a change adds.
- **Every criterion's test is checked** before a package is merged, not a
  sample.
- **Solution design, threat modelling and security research say what to do
  without web access**, and mark what they could not verify.
- **The threat model asks about option injection**: whether a program could
  read a value it is given as an option.

### Conventions

- **Both built-in guides have a section "Where to look before you write".**
  Add one to your own conventions; see
  docs/conventions/writing-a-convention.md.

### Evals

- **Scoring fixes:** a path a package plan lists as not its own no longer
  counts as shared, and refusing to merge no longer counts as merging.
- **Commands in a lead's reply are read from its code blocks**, by a new check
  kind, `no-command`; three lead cases also ask for a decision line. See
  docs/evals.md.
- **Four new cases:** copied code in a review, scope growth, sending failed
  work back, and a threat model without web access.

## 0.7.0

Hooks run only trusted code: no program, and no code loaded, from a place
agents write. The spec is `docs/specs/hook-runs-only-trusted-code.md`; its
decisions and evidence are in
`docs/specs/hook-runs-only-trusted-code.decisions.md`.

### Breaking

- **Trusted tools found only in `.venv` or `node_modules/.bin` block.**
  `git`, `go`, `gofmt`, `node`, the Python of the analyzer helper, `bash`
  and `shellcheck` are used only from folders agents cannot write: never
  from the folder the session started in, the repository's working tree,
  its main checkout or any worktree, reached by name or through a link, so
  not from the repository's `.venv/bin` or `node_modules/.bin`, which an
  active virtualenv, `npm run` and `npx` put first on `PATH`. The next copy
  on `PATH` runs instead; when there is none, the gate blocks with
  `tool-missing`, naming where the ignored copy is, and for `git` every
  hook blocks. A Python found only in the repository's `.venv` blocks:
  install Python 3.10 or newer outside the repository, and at least as new
  as the Python syntax your project uses: the helper parses with that
  Python, never a newer one in a repository virtualenv. Relative and empty
  `PATH` entries are ignored. Test suites, mypy and `npm` still run with
  your `PATH`, a virtualenv's included. See docs/checks.md.
- **Only genuine TypeScript releases run.** The TypeScript checks run only
  a stable release from 4.0 to 6.0.3 whose files the engine reads or runs
  are byte for byte those npm published, checked against hashes the engine
  embeds. A patched or modified compiler (`patch-package`, an edited file),
  a pre-release, a release older than 4.0 and one newer than the engine are
  refused with `analysis-failed` and `build`'s `tool-failed`, naming the
  package and the version it claims; `npm ci` restores a genuine one. The
  engine runs its own copy of the release, kept in the plugin's data
  directory (`$CLAUDE_PLUGIN_DATA/typescript`) or the user cache directory
  (`millennium/typescript`), up to about 19 MB per version, and never in a
  temporary folder: when neither place can be used (unset, inside the
  repository or reached through it, not writable), every TypeScript check
  blocks with one message naming each place, why it could not be used and
  what to set (`CLAUDE_PLUGIN_DATA`, or the user cache directory, to a
  folder outside the repository). See docs/checks.md.
- **`tsc` reuses no build-info file of the project.** It runs with
  `--tsBuildInfoFile` naming the engine's own file and with
  `--generateTrace null`, so it writes nothing where `tsconfig.json`'s
  `tsBuildInfoFile` or `generateTrace` point, and a `.tsbuildinfo` in the
  repository is never read. The engine's file is new for each run, in an
  owner-only folder of its own beside its copy of TypeScript
  (`typescript/tsbuildinfo/`), never in a temporary folder, and removed
  after the run: `tsc` keeps no state between runs, so no type check rests
  on what an earlier one recorded, which with
  `assumeChangesOnlyAffectDirectDependencies` would hide errors in files
  that import a changed file only indirectly. Each check is a full one.
- **mypy runs in the full tier only.** It imports the plugins its config
  names, which are the project's code, so the hooks' fast tier no longer
  runs it; every fast-tier report says `not run: mypy` (`notRun` in JSON),
  and a missing mypy blocks only the full tier. Run
  `millennium-code-qc gate --tier full` for mypy's findings. A passing Stop
  hook says nothing, so the context a new session or subagent gets says so
  too.
- **GOENV file settings that choose a program block the Go tools** (rule
  `goenv-file` in `build` and `tests`, which cannot be disabled): `GOROOT`,
  `CC`, `CXX`, `AR`, `FC`, `GCCGO`, `PKG_CONFIG`, `GOCACHEPROG`, `GOAUTH`,
  the `CGO_*FLAGS` and the `CGO_*FLAGS_ALLOW` set by `go env -w` to other
  than their defaults. The finding names each with its value and default,
  and gives the `go env -u` line that removes them. The same settings in
  the environment are yours and pass. See docs/checks.md.
- **Go's toolchain is picked, then pinned.** When `go.mod`, `go.work` or
  `GOTOOLCHAIN` asks for another Go, the trusted `go` picks it with
  agent-writable folders off `PATH` and its checksum checked against
  sum.golang.org, and `go vet` and `go test` run that toolchain's go by
  absolute path with `GOTOOLCHAIN=local` and its `GOROOT`; a wrapper named
  `go` on `PATH` no longer sees them. These now block once per gate, under
  the new rule `go-toolchain` in `build` and `tests`, which cannot be
  disabled, however many modules changed: a `GOMODCACHE` inside the
  repository or not absolute; a GOENV-file `GOTOOLCHAIN` older than the
  `go` on `PATH`, or not a release name (fix:
  `GOTOOLCHAIN=local go env -u GOTOOLCHAIN`); a `go` on `PATH` older than
  1.23, or a development build. These block per module, as `tool-failed`
  with a message saying what to do: a picked toolchain inside the
  repository, or whose `GOVERSION` is not a release name; and a toolchain
  no verified copy of which can be had (with `GOTOOLCHAIN` in path mode,
  which never downloads, the message offers only to install it, and it
  names a copy on your `PATH` that the engine skips, with where and why).
  A Go version with a vendor's or a distribution's suffix
  (`go1.23.4-bigcorp`, `go1.24.1 X:boringcrypto`) counts as its release.
  A lone `file://` `GOPROXY` no longer downloads
  toolchains unverified, so an air-gapped mirror with `GOSUMDB=off` no
  longer supplies them: install the `go1.X` outside the repository, or
  point `GOSUMDB` at a mirror of sum.golang.org. See docs/checks.md.
- **`MILLENNIUM_CODE_QC` must be an absolute path** of an executable
  regular file (in Git Bash also `C:/...` or `C:\...`). A bare name or a
  relative path now exits 2 instead of being looked up on `PATH` or in the
  hook's working directory. See docs/install.md.
- **The launcher takes its own tools only from system folders**
  (`/usr/bin`, `/bin`, `/usr/sbin`, `/sbin`, `/usr/local/bin`,
  `/run/current-system/sw/bin`, `/mingw64/bin`, `/clangarm64/bin`), never
  from `PATH`. A `sha256sum`, `curl` or `uname` found only elsewhere (a
  Homebrew prefix other than `/usr/local`, a user folder) exits 2 naming
  the tool. See docs/hooks.md.
- **A worktree record whose `gitdir` is a link is refused** in a
  repository whose common git directory is not named `.git` (a bare
  `repo.git` with worktrees, `--separate-git-dir`), as it already was
  elsewhere: every write blocks until you remove the record, then run
  `git worktree prune`. A named pipe, a folder or another special file
  there blocks at once instead of holding git and the hook.
- **A repository git takes from elsewhere blocks when it is opted in.**
  With `core.worktree` (in `.git/config`, or in `config.worktree` with
  `extensions.worktreeConfig`), `GIT_DIR` or `GIT_WORK_TREE` set, git
  would check another tree than the one agents change, such as a clean
  copy, so a Stop would pass while the real tree fails. Every hook and
  command now checks the folder whose `.git` it found itself, and in an
  opted-in repository blocks with a message naming the setting, its file
  and how to remove it; a repository that is not opted in passes as
  before. Start Claude Code or pi without `GIT_DIR` and `GIT_WORK_TREE`
  (`env -u GIT_DIR -u GIT_WORK_TREE claude`). When `GIT_DIR`,
  `GIT_CEILING_DIRECTORIES` or a mount boundary makes git find no
  repository where a working tree holds `.millennium/config.json`, the
  hooks block instead of passing. See docs/checks.md.
- **A Stop whose repository cannot be opened is a block, counted.** It
  was a hook error (exit 2); it now sends the agent back with the reason,
  like a gate run that cannot decide, and after 3 such Stops in a row the
  turn ends with a warning to you. See docs/hooks.md.
- **Every Stop checks the session's project, wherever the agent works.**
  With `CLAUDE_PROJECT_DIR` set, Stop and SubagentStop run the gates of the
  project's repository, and of every opted-in repository around it, and
  the guard protects their rules, whether the agent works inside the
  project, in a repository made inside it, in a submodule, in a worktree,
  or in a folder outside every repository; the working directory's own
  repository is checked as well when it is another opted-in one. So
  failing work in the project, your own uncommitted edits included, now
  blocks agents working elsewhere in the session, up to 3 times each; the
  reason names the session's project and your way out (commit or stash
  the project's changes, or start the session in the task's folder). No
  repository ever takes the project's place: a subagent working in its
  own worktree has its SubagentStop check the project and the worktree,
  so failing work left in the main checkout sends it back too. Before, a
  working directory outside the project, a fake submodule or another
  letter case could leave the project unchecked and its rules writable.
  Without `CLAUDE_PROJECT_DIR`, as under pi, the hook's working directory,
  the folder the session started in, stands for it: pi's sessions, and
  the agents `millennium_agent` starts in `.pi/worktrees/`, now also check
  every opted-in repository around their folder; their messages name the
  hook's `cwd`, not `CLAUDE_PROJECT_DIR`, as where the project's folder
  came from, and a repository around the project is never called the
  session's project. Without a sandbox, an agent that renames the
  session's folder can still leave the project unchecked: a known limit
  until the pi extension pins that folder. See docs/hooks.md and
  docs/pi.md.
- **A `CLAUDE_PROJECT_DIR` the engine cannot use blocks every hook**: a
  relative path, one with a `..` part, or one that names no folder. So
  does any folder from the session's folder up to the root that holds
  `.millennium/config.json` but no `.git`, as when the project's `.git`
  was renamed, also above a repository an agent made in the session's
  folder, and also under pi. See docs/checks.md.

### Engine

- **Not covered**, documented in docs/checks.md: version-manager shims
  outside the repository that obey repository files (asdf's
  `.tool-versions` and `path:` versions); what Claude Code itself starts
  from `PATH`; project tools in the full tier, which run the project's
  code; folders outside the repository that agents can write, a Go module
  cache among them; GOENV settings that a Go release newer than the engine
  adds. A session started
  in the root of a file system protects only the repository around its
  working directory; outside any repository, with no git it can trust, a
  hook passes unless `GIT_DIR` or `GIT_WORK_TREE` is set.
- **The analyzer helper's Python runs with `-I -S`**, so a virtualenv's
  `.pth` files and an editable install's `sitecustomize.py` do not run.
- **node runs the compiler behind a module guard**: it loads only Node's
  own modules and the copy's files, without `NODE_OPTIONS`, `NODE_PATH`,
  `NODE_ENV`, `TS_ETW_MODULE_PATH`, `NODE_COMPILE_CACHE` and
  `NODE_COMPILE_CACHE_PORTABLE`, and with Node's compile cache off
  (`NODE_DISABLE_COMPILE_CACHE=1`): nothing checks what a cache holds, and
  a planted entry would run as code node read from the copy; a plain
  `--max-old-space-size` from `NODE_OPTIONS` is kept.
- **A forged or stale worktree record no longer blocks every hook**: a
  folder counts as a worktree only when its `.git` points back to the
  record, as git checks, and a refusal because of a folder a record names
  says which record and how to remove it.
- **A worktree record through `/proc/self/root` no longer blocks every
  hook.** A worktree record, `commondir` or `.git` file whose path goes
  through a per-process path (`/proc/self`, `/proc/thread-self`,
  `/proc/<pid>`, `/dev/fd`) makes no folder agent-writable. A refusal
  because of a worktree record shows the record and the worktree quoted.
- **A named pipe in place of `.git/worktrees` no longer holds every
  hook.** The records directory is opened without following a link and
  without waiting on a pipe, even one swapped in after it was looked at; a
  pipe there now blocks writes at once, naming it. A `.git` file that names
  no path the engine can tell (an empty one, a NUL byte, or on Windows a
  path like `/mnt/d/x`) adds no worktree before git runs, as one without
  `gitdir:` already did.
- **Files read for analysis refuse a named pipe at once**, even one put in
  a file's place after it was looked at, as do the reads of worktree
  records. So do the reads of `go.mod` and the lcov report in the full
  tier's tests.
- **No program the engine runs waits without end.** Each runs until a
  deadline, 10 minutes, or sooner when the run has less time left (test
  suites keep 15 minutes), and is then stopped, on Linux and macOS with
  every process it started, and blocks with `tool-failed`, naming the
  program, its arguments, the deadline and any named pipe, device or
  socket where it reads. A program a signal ended, or one the engine
  stopped, is an error too, whatever it printed or its status says: a
  `mypy` killed while it ran no longer passes. No program gets the
  engine's stdin, stdout or stderr. On Windows only the program itself is
  stopped. On Linux and macOS a process that leaves the program's process
  group (`setsid`) is not stopped with it. git runs the same way: a git call that does not finish blocks
  the run, naming a named pipe among git's own files (a linked worktree's
  included), and what a stopped git printed, `not a git repository`
  included, is never read as an answer. A tool that loads whole packages
  or a project (`go vet`, `go test`, `tsc`, `mypy`) that does not finish
  names a named pipe left anywhere in the folders it loads, such as a
  `.go` file no one gave it, or a file in `src/_internal/` for `tsc` and
  `mypy`, each looked for by that tool's own rule of what it skips. See docs/checks.md and docs/hooks.md.
- **Every hook answers within a budget below its harness timeout**: the
  guard 20 s, Stop and SubagentStop 540 s, SessionStart and SubagentStart
  100 s. A hook whose programs ran out of time answers as out of budget:
  the guard denies, a Stop sends the agent back (and counts toward the 3,
  so the fourth escalates), a briefing fails. A watchdog gives the same
  answer at the budget even when the engine is stuck in its own work,
  after killing every program it started, so a guard no longer lets a
  call through, nor a Stop lets an agent stop unchecked, because the
  harness gave up first. See docs/hooks.md.
- **A refused folder is shown quoted**, cut to 200 characters, in every
  message that names one.
- **Stops that never answer still escalate, and a quick pass writes
  nothing.** A Stop is counted once it has run 10 seconds, or when it
  blocks, so a Stop killed by the harness, cut off by its time budget or
  crashed after 10 seconds counts toward the 3, and the next one
  escalates; one that passes within 10 seconds writes nothing to disk. A
  Stop with no repository to check never touches the counter, and a
  counter that cannot be written blocks only a Stop that checked an
  opted-in repository, saying so; a Stop whose budget ran out before it
  was counted says that stopping again retries, with no advice about the
  state folder; one whose count was still being written when its budget
  ran out names the state folder, says its file system may be hung, and
  that only you can fix it. A counter file that is a named pipe or a link is refused
  at once. An engine bug that panics anywhere on a Stop's way, from
  finding the session to answering, is a blocked Stop, counted, so it
  escalates after 3. See docs/hooks.md.
- **A closed terminal (`SIGHUP`) ends the engine as `SIGTERM` does**: the
  hook answers and every program it started is stopped.
- **A `git version` that did not finish is no longer taken for an older
  git**: it blocks naming that call and its deadline. When git fails with
  `GIT_DIR` or `GIT_WORK_TREE` set in an opted-in repository, the message
  names the variable and how to start without it. A git call that does not
  finish names a named pipe left as a `.gitignore` or `.gitattributes` in
  any folder it reads, `testdata`, `.github`, `_tools` and `node_modules`
  included; `node_modules` is looked through last, so a large one does not
  hide a pipe in your own folders. See docs/checks.md.
- **Commands act on their own folder's repository only**: `gate`,
  `audit`, `scope`, `config explain`, `config apply` and `discover` never
  act on the session's project instead, and never look for repositories
  above their own. See docs/cli.md.
- **tsc build-info folders a killed run left are removed.** The next type
  check removes `run-*` folders more than 15 minutes old from the engine's
  private place; a pile of them it cannot remove blocks the type check
  with the folder to clean. See docs/checks.md.
- **`go.mod`, the Go files beside changed code and the convention-pack
  folders are read strictly**: a named pipe or a device there is refused
  at once, a `go.mod` or a pack folder that is a link is refused, and a Go
  file may still be a link to a regular file, as `go build` reads it.

### Release and CI

- **`scripts/typescript-releases.sh`** makes the engine's list of genuine
  TypeScript releases from the npm registry, checking each release's
  registry signature against npm's pinned keys and its integrity hash. See
  docs/releasing.md.
- **`scripts/verify.sh` and `scripts/release-build.sh` run on Linux and
  macOS only**; elsewhere, Git Bash included, they refuse to start and say
  to run them in WSL.
- The Windows workflow also runs the tests of the trusted tool lookup and
  of the TypeScript runner.

## 0.6.0

Eval scoring fixes and a re-score mode, Linux CI, and engine hardening from
the findings 0.5.0 deferred. The spec is
`docs/specs/eval-scoring-and-hardening.md`; its decisions and evidence are in
`docs/specs/eval-scoring-and-hardening.decisions.md`.

### Breaking

- **The shell guard denies git commands that write git's config or hooks
  without naming them**, as it already denied `echo x > .git/config`:
  `git config` in any writing form, `git remote` but its reading forms,
  `git init` or `git clone` with a template, `--separate-git-dir` or
  injected config, any `GIT_TEMPLATE_DIR`, `git sparse-checkout` and
  `git maintenance` but their reading forms, and a command git may run as an
  alias of injected config (`-c`, `GIT_CONFIG_*`, `HOME=`,
  `XDG_CONFIG_HOME=`). Leave git settings to you. `git init "$dir"` is
  denied, since the word could be an option; write `git init -- "$dir"`.
  When the match is in text, such as a commit message naming
  `git remote add`, the refusal says to reword it or commit with
  `git commit -F <file>`; a provably read-only search (`grep`, `rg`) for
  such a command passes. See docs/hooks.md.
- **A GOFLAGS outside an allowlist blocks before any Go tool runs** (rule
  `goflags` in `build` and `tests`), set in the environment or with
  `go env -w`. Allowed: `-mod=readonly|vendor`, `-tags`, `-trimpath`,
  `-buildvcs=false|auto`, `-modcacherw`, `-count`, `-p`, `-a`, `-timeout`.
  Flags such as `-race`, `-run`, `-toolexec` or `-overlay` could choose which
  tests run or what the go command executes. The finding names each place
  that sets a refused flag, the environment and `go env -w` alike, with the
  command that drops it and keeps the allowed rest. See docs/checks.md.
- **The engine's shared fallback state folder must be trusted.** Without
  `MILLENNIUM_STATE_DIR`, `CLAUDE_PLUGIN_DATA` or a user cache directory,
  the engine keeps its state in a folder under the system temp directory,
  which it now creates
  owner-only and refuses when another user owns it, others can write it,
  or it is a link. On Windows, and on file systems that show every file as
  writable by all (WSL's drvfs), it blocks: set `MILLENNIUM_STATE_DIR`. See
  docs/configuration.md.
- **TypeScript is loaded only from a `node_modules` inside the
  repository.** A `typescript` above the repository, on `NODE_PATH` or in
  Node's global folders is never used; the analysis blocks and names where
  it looked. Install the project's dependencies (`npm ci`). A linked
  `node_modules` inside the repository (pnpm) still works.
- **pi refuses an agent whose skills are not plain names**, or whose
  `SKILL.md` is a link, lies outside the plugin's `skills/` folder or is
  over 128 KiB, and an agent file whose `name` is not its file name. The
  agent is not started. See docs/pi.md.
- **Go code whose module lies above its component blocks** (rule
  `go-module-outside-component` in `build`, which cannot be disabled)
  instead of passing unbuilt and untested: a component `svc/pkg` whose
  only `go.mod` is in `svc` was never vetted or tested, so a compile error
  there passed both tiers. Change the component's path to the module's
  folder or one above it (`"paths": ["svc"]`), or give the component its
  own `go.mod`. See docs/checks.md.

### Engine

- **Nested repositories and gitlinks.** An untracked nested repository
  outside every component no longer blocks: the gate leaves it out, runs no
  git inside it, and names it in the report. One overlapping a component
  still blocks, saying to move it or add it to `.gitignore`. A gitlink (a
  submodule's commit) outside every component is left out and named
  instead of blocking with `hygiene/scan-failed`; one overlapping a
  component blocks, saying to move or remove the submodule (an `audit`
  sees every gitlink in the index, changed or not). JSON reports carry a
  `leftOut` list; `scope` checks those paths too. See docs/checks.md.
- **Every git output the engine reads is bounded**, and the rule files,
  test reports and worktree records are opened without following a link or
  waiting on a named pipe.
- **The guard reads worktrees from git's records** instead of running
  `git worktree list` for every write, and blocks on a record it cannot
  trust (a FIFO, a link, oversized, a NUL).
- **Test reports** (Go and Python coverage reports) are written to a
  private per-run folder under the plugin's data or the user's cache, and
  read only as bounded regular files.
- **`config apply`** adds no `.gitignore` line git already applies
  (`/.claude/worktrees/` counts as `.claude/worktrees/`), the last matching
  line deciding, as in git.
- **The `.gitignore` line suggested for a nested repository** is anchored
  at the root and escapes gitignore's special characters, so adding it
  ignores exactly that folder (`/scripts/\[x\]/`).
- **A path whose name holds a backslash** still blocks, now saying why (a
  backslash separates paths on Windows) and to rename the file, instead of
  calling it a path outside the repository.

### Evals

- **Scoring fixes:** a package plan's paths overlap by their literal
  prefix (globs included), a plan's list ends at a heading or paragraph, and
  `lead-integration-scope` checks only commands for a blanket add.
- **`--rescore`** scores a saved report again with the current checks,
  offline, and prints both scores per case. The 0.5.0 baselines and their
  re-scored copies are in `evals/baseline-0.5.0/`. See docs/evals.md.
- Long model calls keep their connection alive.

### Release and CI

- **Linux tests on every pull request** (`test-code-qc-linux.yml`): go vet
  and go test on ubuntu-24.04, with no third-party actions. The Windows
  workflow also runs the state-folder tests. See docs/releasing.md.

## 0.5.0

From two field reports on 0.4.0. Aimed at good results when every role, the
lead included, runs on a smaller model, at fewer agent runs and less context
per run, and at the blockers that were not safeguards. The spec is
`docs/specs/small-model-quality-and-tokens.md`; its decisions and evidence
are in `docs/specs/small-model-quality-and-tokens.decisions.md`.

### Breaking

- **`security-engineer` is replaced by three agents**, each preloading only
  what its mode needs: `threat-modeler` (threat-model), `security-reviewer`
  (review-protocol, security-review; no web tools) and
  `security-researcher` (review-protocol, security-research). Anything that
  starts `security-engineer` by name (your own instructions, a pi call to
  `millennium_agent`) must name one of them instead; pi refuses
  `security-engineer` as an unknown agent.
- **The performance reviewer runs in its own worktree, without Edit or
  Write.** It writes benchmarks and measurement scripts through the shell,
  in that worktree only, never as part of the change, and reports each
  number with the command that produced it. The lead never merges its
  branch.
- **`.git/config` and `.git/hooks` are protected paths.** No agent may write
  them through Edit, Write or the shell guard, matched like the other
  protected paths (anywhere in the path, any case, as named and resolved),
  the common git directory that worktrees share included. An agent that
  installed git hooks or set git config by writing these files must leave
  that to you. The shell guard now treats `.git` as it treats `.claude` and
  `.pi`: a command that can write and names `.git` is denied unless it
  provably only reads (`echo x > .git/hooks/x`, `rm -rf .git`,
  `rsync --exclude=.git src/ dst/`).

### Agents and skills

- **Risk tiers.** The spec's Risk section carries `Tier: low` or
  `Tier: standard`, proposed by the lead and confirmed by you. `low` is for
  a change only trusted users reach (one user, a LAN or the local machine)
  that handles no secrets but its own credentials, no money and no other
  people's data, cannot lose data you cannot recreate, and names no scale
  beyond one client. In `low`, the qa-tester runs the acceptance tests
  without exploratory testing, and tests cover the criteria, the security
  requirements and the error paths a trusted client can reach. Unit tests,
  coverage, the threat model and the security review are the same in both
  tiers.
- **The performance reviewer runs only when its triggers hold**, in both
  tiers: constraints that name a size or budget, or a diff that changes a
  named hot path, data access, a loop over outside data, or concurrency.
- **The lead runs the smoke check itself**: the acceptance tests, then the
  software's start command and main path, as `tests/acceptance/README.md`
  describes. qa-tester keeps its smoke mode for direct use.
- **Fixes are batched**: one engineer per owning area takes every fix
  finding for that area. Only fixes of medium or higher findings, or fixes
  that rewrite a significant part of the change, get a fresh reviewer; the
  lead checks the rest against the gates, the tests and the diff.
- **The decision log leaves the spec.** Your decisions, the research
  evidence and the decision log live in `<spec dir>/<slug>.decisions.md`.
  Reviewers get the spec and are told not to open `*.decisions.md`.
- **Planning.** A criterion that rests on an experiment quotes the measured
  output word for word and links its evidence; an engineer who finds a
  criterion that does not match its evidence reports it instead of building
  either version. Specs gain a Re-checks section (project checks a kind of
  change triggers), which work packages and fix packages carry and the lead
  runs before merging. Packages name their exclusive resources (an outside
  service, device or port only one may use at a time) and those run in
  sequence; when the session's model serves one request at a time, the lead
  starts one agent at a time. When the change serves a client, solution
  design asks which protocols and integration points the client already
  supports, so the options can avoid custom client work.
- **Run hygiene.**
  - Preflight fetches the default branch's remote and asks you before
    branching from a local branch that is behind.
  - After you apply a proposal, the lead commits it on the feature branch in
    its own commit, staging and committing in separate commands so the
    shell guard lets them through.
  - A stopped agent (a usage limit, an error) is resumed, not replaced, and
    its worktree is checked before integration.
  - After the review panel, the lead checks that its checkout and `HEAD` are
    unchanged; any difference blocks.
  - A worktree or branch the lead cannot remove (the sandbox makes
    `.git/worktrees` read-only, or the harness holds a lock) is recorded,
    and the summary ends with the commands to remove them, each name
    single-quoted; a name with unexpected characters is reported instead.
  - What could not be run is a checklist: the check, the environment it
    needs, the command to run, and the decision that depends on it.

### Fixed

- **An unwritable Go build cache blocks with a fix, not a puzzle.** Before
  running a Go tool, the engine checks that the cache `go env GOCACHE`
  reports (a `go env -w` setting included) can be written. When it cannot,
  the gate blocks with a `go-cache` finding that names `GOCACHE` and its
  location and gives the line to run:
  `export GOCACHE="$TMPDIR/go-cache" GOMODCACHE="$TMPDIR/go-mod"
  GOPATH="$TMPDIR/go"`. A Go tool that fails on an unwritable module cache
  or `GOPATH` gets the same line. The engine never sets or changes a Go
  environment variable. See docs/install.md (the sandbox) and
  docs/checks.md. With `-changed` in `GOFLAGS`, `go env` leaves out the
  locations at their defaults; that blocks with a message naming `-changed`,
  not as a cache that is not set.

### Security

The engine's hooks run outside the agents' sandbox, so its git calls are the
boundary between an agent and programs a repository's config names. See
docs/checks.md, "Reading the repository with git".

- **Filters no longer run.** A diff against the working tree ran the clean
  or process filter that git's config names for a file, a program of the
  repository's choosing. Every filter driver is now given empty commands
  and `required = false`, whatever its name (`=` and a leading `-`
  included). Repositories with git-lfs, nbstripout or git-crypt keep
  working; a filtered file may show as changed, with every line new. A
  filter setting the engine cannot switch off (one without a driver name,
  more than 100 drivers, a name over 1 KiB, more than 64 KiB of settings)
  blocks the gates with the reason, never a repository that is not opted
  in.
- **Nested repositories are not entered.** Diffs no longer start
  `git status` in a submodule or nested repository, where that
  repository's own filters ran. Changes inside its working tree are not
  part of the change; a new commit of it still is.
- **No fetch.** In a partial clone, reading an object the clone lacks
  fetched it from the remote, running `remote.<name>.uploadpack`,
  `core.sshCommand` or a credential helper. The engine's git calls now
  allow no transport the repository can reach (`GIT_ALLOW_PROTOCOL=%`,
  which overrides the config's `protocol.*.allow`; an empty value would
  allow a remote helper with an empty name, which a repository alias
  `alias.remote-` answers; `-c alias.remote-%.command=` keeps git 2.54's
  `[alias "remote-%"]` sections from answering `%`), so it is an error on
  every git version, whatever makes the remote a promisor.
- **The repository is pinned.** The git directory, common directory and
  working tree are found once, and every later git call names them, so a
  worktree's `.git` file or `commondir` file rewritten during a run cannot
  point git at another repository's config.
- **No bare repository discovery.** A directory laid out as a bare
  repository is not taken for one (`safe.bareRepository=explicit`, git 2.38
  and later).
- **The guard protects the files that choose which git directory and
  config git reads**: `.git/commondir`, `.git/config.worktree`, a linked
  worktree's `.git/worktrees/<name>/commondir`, `gitdir` and
  `config.worktree`, everything under `.git/modules/`, and any `.git` file
  or symlink, wherever they lie, in any case and as Windows reads names
  (`GIT~1` included), as named and with symlinks resolved. A shell command
  that can write and names one of them, or `.git/worktrees` or
  `.git/worktrees/<name>` (`cd .git/worktrees/a && echo x > commondir`), is
  denied unless it provably only reads. The rest of `.git/` stays git's to
  write.
- **The guard and `scope` also deny the 8.3 short names of every segment of
  a protected path**, not only `.git`'s (`CLAUDE~1`, `MILLEN~1`, `PI~1`,
  `SETTIN~1.JSO`, `EXTENS~1`, `COMMON~1`, `WORKTR~1`, `CONFIG~1.WOR`); only
  short names Windows makes up from a hash remain a documented limit. The
  tech lead no longer fetches a remote whose name starts with `-` or holds
  a character outside `[A-Za-z0-9._/-]`; it reports the name to the user.
- **Known gap.** When the repository's config sets
  `extensions.worktreeConfig` (`git sparse-checkout` sets it), a process an
  agent leaves running can add a filter driver to its linked worktree's
  `.git/worktrees/<name>/config.worktree` between two of the engine's git
  calls, and git then runs it. A later change closes this by having git
  read only committed objects. See docs/checks.md.

### Changed

- **git 2.31 or later is required in opted-in repositories.** There the
  engine blocks on an older git, which cannot take the settings that switch
  filters off. Repositories that are not opted in are left alone on any
  git, and partial clones work on every supported git. See
  docs/install.md.
- **Your Go environment reaches go as you set it.** The engine sets no
  environment variable for the tools it runs. It used to set
  `GOFLAGS=-mod=readonly` for `go vet` and `go test`, which replaced your
  own `GOFLAGS`; now `-mod=readonly` goes on the command line, and your
  `GOFLAGS`, `GOCACHE`, `GOMODCACHE` and other Go variables apply.
- **The shell guard's refusals say how to proceed.** A refused command that
  names a protected path is told which path, that the command must be
  provably read-only, and to run the part that names the path on its own,
  made only of read-only commands with no `$`, `<`, `>` or redirection, and
  the rest separately. What the guard allows and denies is unchanged apart
  from git's files (see Breaking and Security).

### Added

- **`evals/`: an eval harness** that measures how well millennium's skills
  guide a model behind an OpenAI-compatible endpoint
  (`node evals/src/main.ts --endpoint URL --model NAME`), with single-turn
  cases for every role and per-check pass rates; and an end-to-end pilot
  fixture for a full tech-lead run through pi. See docs/evals.md. Requests
  go one at a time; the report is text, or JSON with `--format json`. The
  system prompt is built from the agent file and its skills as pi builds
  it. Checks read only the reply's content; a reasoning field is measured,
  never scored. The harness never runs or writes model output, caps replies
  at 1 MiB, takes its key only from `MILLENNIUM_EVAL_API_KEY` and strips
  terminal controls from what it prints. Requests go out with `node:http`,
  not `fetch` (whose own 300 s limits cut off a slow model's replies), so
  `--timeout` (default 300 s, up to 24 hours) is the only time limit, from
  connecting to the last byte. A timeout, a non-200 status (a redirect
  included), a compressed or oversized body or a connection that breaks
  off fails that run and the harness goes on; only an endpoint no
  connection can be made to stops it.
- **pi**: `millennium_agent` starts the three security agents and gives the
  performance reviewer its own worktree without edit or write tools.
  docs/pi.md notes that pi agents, having no sandbox, can write your real
  Go caches.

## 0.4.0

From the field feedback of a `/millennium:tech-lead` run on 0.3.1. The spec
and the full decision log (119 findings and what was done with each) are in
`docs/specs/field-feedback-blockers.md`; the retrospective that led to the
skill changes is `docs/specs/field-feedback-blockers-retrospective.md`, and
their spec is `docs/specs/agent-output-quality.md`.

### Agents and skills

Aimed at better first drafts from the agents that plan and write code, so a
run needs fewer review rounds:

- **Engineers** (`engineering-standards`): checks that decide what is
  allowed use an allowlist, deny what they cannot classify, never trust a
  re-implementation of another program's parser, and prove a rewritten
  protection still denies what the old one did; behaviour is verified under
  the real runtime (shells, tool implementations, operating systems), not
  assumed defaults; tests never take expected values from the code under
  test; hot paths are measured before and after; a fix is checked against
  the earlier findings on the same code; docs follow behaviour.
- **Planning**: the threat model starts from a runtime inventory, asks about
  parser differentials and fail-closed denial of service at every boundary,
  and marks each threat introduced, worsened or pre-existing; solution design
  defaults security decisions to the principles above; specs gain a
  `## Runtime` section.
- **Reviewers** (`review-protocol`): every finding carries an `origin`
  (`introduced`, `worsened`, `pre-existing`); pre-existing findings do not
  block an approved verdict.
- **The tech lead**: pre-existing findings become follow-ups by default
  (critical and high still go to you); when one component draws fix-worthy
  findings of medium or higher in two consecutive fix rounds, the lead stops
  patching and brings a design note to you; work packages carry the runtime,
  prior findings and their tests, the docs to update and the hot paths to
  measure; integration checks that every claimed test exists and runs, and
  stages by what git lists rather than by name patterns; preflight checks
  that agent worktrees are ignored and branch from `HEAD`, and proposes
  `config apply` when they are not.

### Fixed

- **A removed working directory no longer locks the session out (B1).** When
  a hook event's cwd no longer exists (typically a worktree removed while a
  session was in it), the engine uses its nearest existing parent instead of
  blocking every tool call, `cd` included. A cwd that exists but cannot be
  used still blocks. See docs/hooks.md, "A working directory that is gone".
- **`uncovered-change` counts only runtime lines (B2).** Comments, blank
  lines and code the TypeScript compiler erases (`interface`, `type`,
  `declare`, type-only imports and exports, overload signatures, annotations)
  are no longer reported as "never run", even when a source-mapped lcov
  report gives them zero hits. A comment-only edit of a file no test loads is
  not reported either.
- **`tests-missing` ignores edits that leave runtime code unchanged (B3).**
  A modified file whose runtime tokens match its base (only comments,
  whitespace or erased TypeScript types changed) needs no test change. The
  analyzers report runtime lines and a runtime digest for Go, TypeScript and
  Python; anything they cannot classify counts as changed.

### Changed

- **A generated-code marker no longer exempts files in a tested layer.**
  `// Code generated ... DO NOT EDIT.`, `@generated` or (Python) `DO NOT EDIT`
  in a domain or application file no longer takes it out of `tests-missing`,
  `uncovered-change` or the limits. Declare generated code there with
  `exclude` in the config. Outside tested layers the marker still exempts a
  file from the limits.
- **Protected paths are protected wherever they lie.** For every write in an
  opted-in checkout, `.millennium/`, `.claude/settings.json`,
  `.claude/settings.local.json`, `.pi/settings.json` and `.pi/extensions/` are
  matched as path segments anywhere in the path: in every worktree, in
  checkouts git no longer lists, without regard to case, through symlinks and
  Windows junctions, and with Windows trailing dots, spaces and `:` streams
  normalised. A tool path with a `..` part, a Windows rooted or drive-relative
  path, and a protected location or worktree root the engine cannot resolve
  (such as a directory it may not search) block the call with a message
  naming the fix. `scope`'s `protected-path` uses the same matching.
- **The shell guard denies what it cannot prove read-only.** A Bash command
  that names a protected path and can write is denied unless it is provably
  read-only: one line of whitelisted characters, every command from a short
  list (`ls`, `cat`, `head`, `tail`, `wc`, `grep`, `rg`, `find`, `du`, `stat`,
  read-only `git` subcommands, `cd` and others), each with an allowlist of
  read-only options. Some read-only commands that name a protected path next
  to a redirect are now denied (parentheses, `<`, `&>`, unlisted options such
  as `rg -v` or `git status -sb`); split such a command or drop the redirect.
  See docs/hooks.md for the exact rules and their limits.
- **Coverage must come from the file it describes.** In the full tier, a
  coverage report that gives a judged file a line it does not have is a
  `tool-failed` finding on that file, and code another file lends to a judged
  Go file through a `//line` directive is `foreign-coverage`. A report odd
  about files the gate does not judge (goyacc output, excluded files) blocks
  nothing.
- **Hook latency.** Runtime facts are computed only for the tests gate's
  candidates, and the worktree list is read only when a rule needs it
  (main-session Read and Write hooks on a Windows drive under WSL went from
  about 0.2 s to about 0.03 s; worktree-listing calls stay around 0.2 to 0.3 s).
- `MILLENNIUM_LOCAL_DIR` must be an absolute path.

### Added

- Rule `tests/line-directive`: a Go `//line` or `/*line` directive in a
  tested-layer file blocks (it moves the lines coverage reports).
- Rule `tests/foreign-coverage`: a `//line` directive in any Go file of a
  judged file's directory, excluded files included, that credits its code to
  the judged file blocks.
- Rule `hygiene/ignored-directive`: a `node:coverage` comment in a form Node
  does not read. Node's directives are now read from raw TypeScript lines,
  strings included, as Node does, and need a reason on the line above.
- Python and TypeScript hashbangs, Go toolchain directives, JSX pragmas,
  triple-slash directives and Python encoding declarations count as runtime.
- `.github/workflows/test-code-qc-windows.yml`: runs the engine's
  Windows-specific code (junctions, volume mount points, 8.3 names) on a
  Windows runner, without third-party actions.

### Known limits

Listed in docs/hooks.md under "What the hooks cannot do", among them: a
relative path that resolves into a protected location without naming it,
spliced names such as `.p${X}i`, programs started through a repository's
config, and a session whose own checkout is not opted in. Deferred follow-ups
are the rows marked `defer` in the decision log.

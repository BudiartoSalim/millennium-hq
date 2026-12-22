# Hooks run only trusted code

## Goal

Hooks run the engine outside Claude Code's sandbox, with the user's rights.
The engine then starts programs, and some of them are files an agent, or a
dependency's install script, could have written
([E-1](hook-runs-only-trusted-code.decisions.md)). Such a file escapes the
sandbox, and a planted checker can also report a pass it did not earn.

After this change, a hook starts no program, and loads no code, that comes
from a place agents write: the repository and its worktrees
([U-1](hook-runs-only-trusted-code.decisions.md)). Nor does it write a file at
a place an agent's file names. The change closes T34, the two `PATH` findings
made while researching it (PATH-1, PATH-2), mypy's plugins and TM-P2, and
takes the small follow-ups F2-1 and VER-1
([U-2](hook-runs-only-trusted-code.decisions.md)).

## Terms

- **Trusted tools**: every program the engine starts to read or check code in
  any tier: `git`, `go vet`, `go env`, `gofmt`, `node`, the Python of the
  analyzer helper, `bash`, `shellcheck`, and what those start through `PATH`.
- **Project tools**: programs that run the project's own code by purpose: the
  test suites, mypy and `npm`. They run in the full tier only. `go test` runs
  the trusted `go` with the user's `PATH`.
- **Agent-writable folders**: the folder the session started in, the
  repository's working tree, its main checkout and every other worktree,
  reached by name or through any link.

## Acceptance criteria

### TypeScript (T34)

- AC-1: The engine runs a project's TypeScript (the analyzer's compiler API,
  `tsc --noEmit`, `tsc --showConfig`), in every tier, only when every file it
  runs or reads from the package is byte for byte that of a listed release.
  A changed, missing, linked or special file among them blocks with a finding
  that names the package folder, the version it claims (quoted and shortened)
  and the fix (`npm ci`). Other files in the package are ignored, since
  nothing reads them. `package.json` is read for its version only, so it need
  not match and is not part of the copy. None of the package's code runs.
- AC-2: What runs is the engine's own copy of exactly those files, in the
  first usable of `CLAUDE_PLUGIN_DATA` and the user cache directory, never in
  an agent-writable folder and never in a temporary folder (U-16): when
  neither can be used, the TypeScript checks block with a finding that names
  each place, why it could not be used and what to set. The copy is
  checked before each run. The compiler loads no module but its own files and
  Node's built-in ones, whatever the environment says.
- AC-3: The list holds every stable TypeScript release from 4.0 to 6.0. A
  version not on it (a pre-release, a patched compiler, a release newer than
  the engine) blocks with a finding that says so and names the newest listed
  version. TypeScript 7 keeps its own message. The version is read from
  `package.json` as data; no package is loaded to find it.
- AC-4: For a project with a listed release, findings are the same as before
  this change: type errors, `tsconfig-weakened`, imports, function limits. An
  error in a compiler library file is reported under the project's
  `node_modules/typescript` path, as before.
- AC-5: The list is data, made by a script in `scripts/` that takes each
  release from the npm registry and checks its integrity hash and registry
  signature. It accepts npm's expired signing key only for releases published
  before its expiry. `docs/releasing.md` says when and how to run it.
- AC-6 (T-4, T-5): `tsc`, run by the engine, writes no file at a place
  `tsconfig.json` names and trusts no build-info file from the repository. A
  `tsBuildInfoFile` or `generateTrace` path outside the repository is not
  created, and a forged build-info file does not hide a type error
  ([E-7](hook-runs-only-trusted-code.decisions.md)).

### Programs on `PATH` (PATH-1, PATH-2)

- AC-7: The engine uses a trusted tool only when neither its `PATH` folder
  nor any link on the way to the file is in an agent-writable folder. It
  ignores relative and empty entries, and gives trusted tools a `PATH` of the
  remaining folders. This holds for the first git call, and when the event's
  `cwd` is outside the repository. With the repository's `.venv/bin` first on
  `PATH`, holding a planted `git`, a planted `go1.99.9` that `go.mod` asks for
  and a virtualenv whose `.pth` file runs code, none of them runs in the
  guard, the Stop hook or `gate --tier fast`, and the checks run with the next
  tool on `PATH`.
- AC-8: When the only copy of a trusted tool is in an agent-writable folder,
  the gate blocks with `tool-missing`, and the message says where the ignored
  copy is and why it is not used. For `git`, every hook blocks with the same
  explanation. For Python, the message says to install 3.10 or newer outside
  the repository.
- AC-9: Project tools are found on and given the user's `PATH`: a full-tier
  run in an active repository virtualenv still runs the Python suite with that
  interpreter.
- AC-10: The launcher takes its own tools only from a fixed list of system
  folders, never from `PATH`; a missing tool exits 2 and says which. It passes
  the user's `PATH` on to the engine unchanged. `MILLENNIUM_CODE_QC` must be
  the absolute path of an executable regular file; anything else exits 2 and
  says so, and is never looked up on `PATH`.

### mypy ([U-3](hook-runs-only-trusted-code.decisions.md))

- AC-11: With `"typeCheck": "mypy"`, mypy runs in the full tier only. The
  fast tier's report says that mypy was not run and that the full gate runs
  it, so a pass there is never read as type-checked. A missing mypy is
  reported in the full tier only. A passing Stop hook says nothing, so the
  context the session-start hook gives the agent says that the hooks do not
  run mypy and that the full gate does (CR-2).

### Go settings that choose programs (TM-P2)

- AC-12: Before `go vet` or `go test` runs, the engine blocks when the GOENV
  file (`go env -w`) sets `GOROOT`, `CC`, `CXX`, `AR`, `FC`, `GCCGO`,
  `PKG_CONFIG`, `GOCACHEPROG`, `GOAUTH`, a `CGO_*FLAGS` or a
  `CGO_*FLAGS_ALLOW` to something other than its default. The finding names
  each variable and gives the `go env -u` line; for `GOROOT` the line starts
  with `GOROOT=<the default>`, since go refuses to run when the file names a
  folder that does not exist. Finding this out starts none of those programs. The same variable set in the user's environment is the
  user's and passes.

- AC-16 (T-16, [U-7](hook-runs-only-trusted-code.decisions.md)): When `go.mod` or the
  user's `GOTOOLCHAIN` asks for another Go toolchain, no `go1.X` from an
  agent-writable folder runs, in any tier, `go test` included, and none is
  downloaded without its checksum verified, whatever the GOENV file says.
  A project that relies on switching to a genuine toolchain still works.
  A chosen toolchain that lies in an agent-writable folder blocks with a
  finding that says where it is.
  A `GOTOOLCHAIN` in the GOENV file that picks a toolchain older than the
  trusted `go` blocks, with the fix line `GOTOOLCHAIN=local go env -u
  GOTOOLCHAIN` (a bare `go env -u GOTOOLCHAIN` would itself switch to the
  toolchain the file names), which works offline; one in the
  environment is the user's ([U-8](hook-runs-only-trusted-code.decisions.md)).
  A module cache inside an agent-writable folder blocks before any switch.

### Follow-ups

- AC-13 (F2-1): `gitrepo`'s reads of a worktree record and of a working-tree
  file never wait on a named pipe swapped in after the file was inspected;
  they refuse it at once. A worktree record's `gitdir` that is a link is now
  refused too, which the changelog says.
- AC-14 (VER-1): `scripts/verify.sh` and `scripts/release-build.sh` refuse to
  start on anything but Linux or macOS, exit non-zero and say to run them in
  WSL. `docs/releasing.md` says the same.

### Documentation

- AC-15: `docs/checks.md`, `docs/hooks.md`, `docs/configuration.md`,
  `docs/design.md` and `CHANGELOG.md` describe the rules above, what they do
  not cover, and the breaking changes: tools found only in `.venv` or
  `node_modules/.bin`, patched compilers, no reuse of the project's
  build-info file, mypy in the full tier.

## Non-goals

- TM2-7, TM2-11, TM-Q3, P1-3 and TM-Q7: their own change.
- Approving an unlisted or patched TypeScript through the config.
- TypeScript 7 support.
- What Claude Code itself starts from `PATH`.
- Version-manager shims that obey repository files (asdf's `path:` versions):
  documented as a limit (U-6).
- Confining project tools in the full tier, which agents run in their sandbox.
- A Go module cache outside the repository that the sandbox lets agents write:
  documented as a limit ([U-9](hook-runs-only-trusted-code.decisions.md)).
- GOENV settings that choose a program and that Go adds after this change:
  documented as a limit; the list grows with Go ([U-10](hook-runs-only-trusted-code.decisions.md)).

## Constraints

- Go standard library only; helpers use only Node's and Python's.
- A Stop hook with TypeScript changes takes at most 300 ms longer than
  before on a Linux file system, for one changed TypeScript project; each
  further project adds about 120 ms, which the user accepted (U-15). On
  drvfs, reading and hashing a release costs about 0.5 s more per
  Stop with a changed TypeScript package (PERF-4).
- The guard (`PreToolUse`), and the work every hook does before its first
  git call, take at most 20 ms longer on a Linux file system, with about 30
  worktrees and a WSL `PATH` with its Windows entries (U-12). On drvfs, at
  most about 20 ms plus about 0.75 ms per worktree record, the cost of
  reading each record before git may run; the docs say so and suggest
  removing old worktrees (U-17).
- Stability first (U-12): no work the hooks repeat on every run writes to
  disk. What the engine keeps (the TypeScript copy, its scripts, node's
  compile cache) is written only when it is missing or has changed, and no
  state is kept between runs to save time. The Stop attempt counter is
  written only by a Stop that has run 10 s (U-29, SR-22f).
- The list adds at most 1 MiB to the engine.

## Runtime

- Claude Code hooks: outside the sandbox, the harness's environment and cwd,
  `/bin/sh` launcher started by bash. Linux, macOS, WSL2 (drvfs included),
  native Windows through Git Bash, where there is no sandbox.
- `CLAUDE_PROJECT_DIR` is the folder the session started in; the event's
  `cwd` follows the agent and can be outside the repository. Agents' shells
  and pi may not set the variable.
- Hook timeouts (`plugin/hooks/hooks.json`, and `pi/src/engine.ts` for pi):
  `PreToolUse` 30 s with `onFailure: block` (Claude Code before 2.1.295
  lets a timed-out call proceed); `Stop` and `SubagentStop` 600 s, where a
  timeout is a non-blocking error and the agent stops unchecked;
  `SessionStart` and `SubagentStart` 120 s. pi kills the launcher, which
  `exec`s the engine, with SIGKILL. pi on Stop: an engine failure warns and
  settles; only a `decision: block` reply blocks.
- Go: `CommandContext` kills only the direct child and, without a wait
  delay, `Wait` waits for every holder of the pipes; a killed child is an
  `ExitError` with code -1 on Unix. On Windows `Kill` is `TerminateProcess`
  with exit code 1 and kills only the direct child; Git for Windows'
  `cmd\git.exe` and `bin\bash.exe`, `py.exe` and `go` start further
  processes. Under WSL2 an interop `.exe` killed from Linux may leave its
  Windows process running.
- Timings: `git status --porcelain=v2 -uall` on drvfs for this repository
  (688 files) takes 1.9 s, about 2.7 ms a file. The guard on drvfs takes
  about 0.07 s; Stop on ext4 with one changed Go file about 0.53 s.
- git 2.53 and the work tree: `core.worktree` comes from the repository
  config and from `config.worktree` with `extensions.worktreeConfig`, not
  from `include.path`; a relative one is taken from the git directory; the
  printed top level has links resolved; with `GIT_DIR` set and no work
  tree, the top level is the working directory; `core.worktree` naming a
  missing folder makes git refuse every command; git stops at a mount
  boundary unless `GIT_DISCOVERY_ACROSS_FILESYSTEM` is set. A submodule's
  git directory holds `core.worktree=../../../<name>`.
- File identity: device and inode on Linux and macOS (drvfs gives stable
  NTFS file ids); volume serial and file index on Windows, which some SMB,
  FAT and exFAT shares report as 0 or unstable.
- Worktree records and the sandbox: `.git/worktrees` is read-only to
  agents except the records of the session's own worktrees; the lead
  session can write its subagents' records, and an isolated subagent its
  own `.git` file and record. `.git/modules` is writable. Any folder in
  `$TMPDIR` or the project can hold a forged gitfile.
- git discovery takes a gitfile's git directory and its `commondir`
  without checking the record's `gitdir` back link; only `git worktree`
  subcommands read records. "Same common directory" alone proves nothing.
- A hook killed by a signal is a non-blocking error in Claude Code and a
  settle in pi, so the agent stops unchecked whatever the counter says. An
  unrecovered Go panic exits 2. Claude Code sends `stop_hook_active`, which
  the engine ignores on purpose, so a Stop that blocks and is never
  counted can block forever.
- pi sets no `CLAUDE_PROJECT_DIR`; the event's `cwd` is the pi process's
  session folder, which does not follow `cd`; agents the `millennium_agent`
  tool starts get `.pi/worktrees/<id>`. pi's state folder is
  `~/.pi/agent/millennium/state`, which pi agents can write.
- Not checked here, for the summary: which `CLAUDE_PROJECT_DIR` and `cwd`
  a worktree-isolated Claude Code subagent's hooks receive; whether a
  sandboxed process can signal the hooks, which run outside the sandbox;
  the form of `CLAUDE_PROJECT_DIR` on native Windows through Git Bash.
- Cost of "project always": one git status of the project on every Stop,
  about 2.7 ms a file on drvfs (1.9 s for this repository).
- Agents' shells: inside the sandbox, home read-only, `TMPDIR` writable.
- pi: no sandbox; same-user agents can write anything the user can.
- `npm run`, `npx` and active virtualenvs put repository folders first on
  `PATH`, which can also hold relative and empty entries. Tool folders that
  are git checkouts of their own (nvm, pyenv, Homebrew) stay usable.
- Node 22 and 24. Node 22 and later can keep a compile cache
  (`NODE_COMPILE_CACHE`); Claude Code's sandbox switches it off, so a test run
  there does not see it. The engine keeps it off (U-15).
- Claude Code's sandbox makes the home directory read-only, so neither
  private place of AC-2 is usable there unless `CLAUDE_PLUGIN_DATA` is set:
  test runs in the sandbox set it to a folder under `$TMPDIR`.
- TypeScript 4.0 to 6.0 from npm, pnpm (linked `node_modules`) or yarn's
  `node_modules` layout. TypeScript 4.0 does not know `--generateTrace`.
- Python 3.10 or newer; Debian's ships its own `sitecustomize`, which hides a
  planted one in tests. Go 1.23 or newer; git 2.31 or newer.
- Go toolchain selection (1.21 and later, read at 1.26.10): `GOTOOLCHAIN` and
  the module variables come from a non-empty environment value, then the
  GOENV file, then `$GOROOT/go.env`; an empty environment value does not
  override the file. `go1.X` is looked up on `PATH` first (on Windows with
  `PATHEXT`, never in the current directory); otherwise
  `golang.org/toolchain` is downloaded into GOMODCACHE and its folder becomes
  GOROOT. Downloads must pass sum.golang.org, except with a single `file://`
  GOPROXY or a `GIT_HTTP_USER_AGENT` naming proxy.golang.org; GOSUMDB accepts
  any key; cached trees are trusted by their `.ziphash` alone.
  `GO111MODULE=off` disables switching. `go test` puts `<GOROOT>/bin` first on
  the tests' `PATH`. Corporate setups: proxies forwarding `/sumdb/`,
  `GOSUMDB="sum.golang.org <mirror>"`, air-gapped `file://` mirrors.
- macOS before 15 has `shasum` but no system `sha256sum`; NixOS keeps system
  tools in `/run/current-system/sw/bin`, Git Bash in `/mingw64/bin` too.

## Risk

Tier: standard ([U-4](hook-runs-only-trusted-code.decisions.md)). It runs on repositories with untrusted content, and
the failure is code execution with the user's rights. Applies: input,
permissions, hot paths (every tool call and every stop).

## Approach

See [E-2 and the options](hook-runs-only-trusted-code.decisions.md). The
analyzer needs TypeScript 6 or older, and 6.0.3 (2026-04-16) is the last such
release, so the set of genuine compilers is nearly closed. The engine embeds
their hashes, verifies the project's copy, and runs its own copy. Tools are
found through one resolver that knows the agent-writable folders.

## Security requirements

From the [threat model](hook-runs-only-trusted-code.decisions.md).

- SR-1: Before the first git call, the engine computes the agent-writable
  folders without running a program, from the event's `cwd`, its own working
  directory and `CLAUDE_PROJECT_DIR`: for each, the nearest folder with a
  `.git` entry, its main checkout and its linked worktrees;
  `CLAUDE_PROJECT_DIR` itself always counts. The root of a file system never
  does, since it would leave no tool to trust: a session started there is a
  documented limit. Where no folder at or above `cwd` has a `.git` entry and
  no git can be trusted, the hook passes, as outside any repository. Reads are
  bounded and never wait
  on a pipe; an unreadable worktree record is skipped here, and the guard's
  existing check still blocks writes. Once git answers, its root and main
  checkout are added before any other tool is looked up. Test: unit (main
  checkout, `.claude/worktrees/x`, a linked worktree elsewhere, a repointed
  `.git` file); acceptance (a planted `git`, `cwd` outside the repository).
- SR-2: A tool is refused when any name on the way to it lies in an
  agent-writable folder: the `PATH` folder as written, every link step and the
  file's own links. Folders are compared by identity. Test: unit (links out
  of, into and through the repository, a linked file, `.` and empty entries,
  letter case, another git checkout accepted).
- SR-3: Trusted tools are started by absolute path with the filtered `PATH`;
  on Windows also `NoDefaultCurrentDirectoryInExePath=1`. Test: acceptance
  (the `go1.99.9` case).
- SR-4: Each listed file is opened without following a link or waiting on a
  pipe, refused unless its size is the listed one, read once, hashed, and
  those same bytes written to the copy, which holds nothing else. The copy is
  built beside its place and renamed. Before each run it is hashed again, and
  an entry that is not listed fails it too; it is rebuilt once when it fails,
  in the first private place of AC-2 that works, and otherwise the
  TypeScript checks block (U-16). Test: unit
  (pipe, link, wrong size, missing file, changed byte, damaged copy,
  `CLAUDE_PLUGIN_DATA` inside the repository); acceptance (a planted
  `lib/node_modules/@microsoft/typescript-etw` does not run).
- SR-5: Every `node` the engine starts for the helper or `tsc` runs without
  `NODE_OPTIONS`, `NODE_PATH`, `NODE_ENV`, `TS_ETW_MODULE_PATH`,
  `NODE_COMPILE_CACHE` and `NODE_COMPILE_CACHE_PORTABLE`, and with
  `NODE_DISABLE_COMPILE_CACHE=1` (U-15: a compile cache cannot be checked,
  and a planted entry runs code). A plain `--max-old-space-size=<n>` from
  `NODE_OPTIONS` is passed as an argument. Test: unit (the child's
  environment); acceptance (a `--require` marker is not created).
- SR-6: `tsc` gets `--incremental --tsBuildInfoFile <private file>` (a new
  file for each run, SR-12a; a composite project refuses to run without
  one), plus
  `--generateTrace null` on versions that know it. Test: acceptance, on the
  oldest and the newest listed release (AC-6).
- SR-7: The Python helper runs with `-I -S`. Test: unit (arguments);
  acceptance (a `.pth` file in a virtualenv outside the repository does not
  run).
- SR-8: The Go settings check starts no program but `go`: each call sets
  `GOTOOLCHAIN=local` and empties the names it asks for; a second call with
  `GOENV=off` gives the defaults, and a difference comes from the file. It
  asks for `PKG_CONFIG` and `CGO_*FLAGS` only once the others are clean. Test:
  unit with real go (marker programs for `CC` and `GOCACHEPROG` are named and
  do not run; the same names in the environment pass).
- SR-9: The launcher's folders are `/usr/bin`, `/bin`, `/usr/sbin`, `/sbin`,
  `/usr/local/bin`, `/run/current-system/sw/bin`, `/mingw64/bin` and
  `/clangarm64/bin` (Git for Windows on arm64). Test:
  `scripts/test-launcher.sh` (planted `sha256sum`, `uname` and `curl` do not
  run; the engine sees the original `PATH`).
- SR-10: The list script pins npm's public keys, fails on a missing or wrong
  signature or integrity hash, reads archives in memory and runs nothing from
  them. Test: offline fixtures (wrong hash, wrong signature, unknown key,
  expired key with a later publish date).

- SR-11a: For each folder where `go vet` or `go test` runs, the GOFLAGS
  check and the SR-8 settings check run first, with the trusted `go` and
  `GOTOOLCHAIN=local`; the pick runs for that folder only once they pass,
  and is kept per folder for the run. The pick runs only where `go vet` or
  `go test` will run, never in the guard. The checks that hold for the whole
  run (the trusted `go`'s version, GOMODCACHE, the GOENV file's
  `GOTOOLCHAIN`) run in the gates' Go preflight with the others and are
  reported once per gate, not once per folder (MR-1). Test: unit, real go (a GOENV file
  setting GOROOT gives the AC-12 finding and no pick runs); unit (two folders
  whose `go.mod` ask for different versions get different pins).
- SR-11b: Before the pick, the GOMODCACHE the trusted `go` reports
  (`GOTOOLCHAIN=local`) must be absolute and pass SR-2: no name on the way to
  it, links included, in an agent-writable folder. Otherwise the engine
  blocks, naming GOMODCACHE, where it was set (environment or GOENV file,
  directly or through GOPATH) and the fix. Test: unit, real go, offline
  (GOMODCACHE in the repository by the environment, by the GOENV file, by
  GOPATH in the GOENV file, and through a link; each holds a planted
  `golang.org/toolchain@v0.0.1-go1.99.0.<os>-<arch>/bin/go` and `.ziphash`;
  the marker is not created and the finding names the folder).
- SR-11c: The pick runs the trusted `go` with the filtered `PATH` and the
  folder as its directory, `GOTOOLCHAIN` as the user set it, and: `GOSUMDB`
  the effective value if its first field is `sum.golang.org`,
  `sum.golang.google.cn` or sum.golang.org's verifier key, otherwise
  `sum.golang.org`; `GOPROXY` the effective value, with `,off` appended when
  it is a single `file://` entry; `GIT_HTTP_USER_AGENT`,
  `GOTOOLCHAIN_INTERNAL_SWITCH_VERSION` and
  `GOTOOLCHAIN_INTERNAL_SWITCH_COUNT` removed. Effective values are those the
  trusted `go` reports; both are always set non-empty. Test: unit, domain (a
  table: `off`, a custom key, `sum.golang.org https://m`, the google.cn
  alias, `file:///x`, `file:///x,https://p`, `https://p|file:///x`); unit,
  real go, offline (a GOENV file with `GOPROXY=file://<repo>/p`,
  `GOSUMDB=off`, `GOPRIVATE=golang.org` and a planted toolchain outside the
  repository: the marker is not created, the finding is a verification
  failure); acceptance.
- SR-11d: The pick runs `go env -json GOROOT GOVERSION`, accepted only with
  exit status 0, bounded output holding exactly those two keys, an absolute
  clean GOROOT, a GOVERSION that is a Go release name, optionally followed
  by a suffix the way Go reads toolchain names (after `-`, a space or a tab:
  a vendor or distribution build, `X:` experiments; only the release part is
  compared, CR-1), and `<GOROOT>/bin/go` (exactly
  `bin\go.exe` on Windows) passing SR-2. Otherwise the engine blocks with a
  finding that quotes and shortens GOROOT and says why. Test: unit, fake go
  (a missing key, extra output, a relative path, a newline, GOROOT in the
  repository, `bin/go` a link into it); acceptance (a trusted `go1.99.0`
  that reports a GOROOT inside the repository blocks and names it).
- SR-11e: Every later `go` call for that folder runs `<GOROOT>/bin/go` by
  absolute path with `GOTOOLCHAIN=local` and `GOROOT=<GOROOT>`; `go env` and
  `go vet` get the filtered `PATH`, `go test` the user's. The pinned `go` is
  trusted by its path (SR-11d), not by a second version check. The trusted `go`
  must be 1.23 or newer. A GOENV file `GOTOOLCHAIN` that picks a version
  older than the trusted `go` blocks before the pick (AC-16). Test: unit
  (each call's argv[0] and environment; the downgrade); acceptance (a
  planted `go1.99.0` in `.venv/bin`, first on the user's `PATH`, does not run
  in the guard, the Stop hook, `gate --tier fast` or `gate --tier full`).
- SR-11f: When no verified toolchain can be had, the finding names the
  version, who asked for it (`go.mod`, `go.work` or `GOTOOLCHAIN`) and the
  fixes: go online once; install that toolchain outside the repository on
  `PATH` (`go install golang.org/dl/go1.X@latest && go1.X download`); or
  point GOSUMDB at a mirror of sum.golang.org. Test: unit, real go,
  `GOPROXY=off`.
- SR-12: The scripts node runs and tsc's build-info file, like the copy, are
  kept only in the private places of AC-2, never in a temporary folder
  (U-16). Test: unit (neither place usable: the finding, and no folder made
  under the temporary directory).
- SR-12a: No type check depends on what an earlier run left (U-19): tsc runs
  with no build-info file at all where every listed release allows it, and
  otherwise with a fresh one in the private place, removed after the run.
  Test: unit and acceptance (a project whose `tsconfig.json` sets
  `assumeChangesOnlyAffectDirectDependencies`, `incremental` and
  `composite`: a type error in a file that imports the changed file only
  through a re-export is reported on the second run, on the oldest and the
  newest listed release).

### Worktree records (SEC-1, threat-model pass of round 1)

- SR-17: A linked-worktree record adds its folder `W` to the agent-writable
  folders when `W/.git` names that record, compared by identity: `W/.git`
  is followed if it is a link, read bounded and never waited on if it is a
  pipe, and may name the record by an absolute path or one relative to `W`.
  `W` is not added when `W/.git` is missing, is a directory, or names
  another record; it is added when `W/.git` cannot be read (unreadable,
  special, oversized, holding NUL). A record whose `W` lies under a folder
  already counted, every folder in between an existing directory that is no
  link, need not be read. Test: unit with real files (a forged record naming
  a temporary folder with no `.git`: a tool there is still found; a genuine
  record with an absolute, a relative and a linked `.git`: refused; `.git`
  repointed: dropped; `.git` mode 000: refused; `.git` a FIFO: refused,
  without waiting; `<main>/.claude` a link elsewhere with a worktree under
  it: refused); removing the check fails the forged-record test.
- SR-18: The main checkout named by a common directory is added only when
  `<main>/.git`, links followed, is that common directory by identity; not
  when it is missing; added when it cannot be told. Test: unit (a
  `commondir` naming `<tmp>/sys/.git` where `sys` has no `.git` does not
  refuse `sys`; the genuine case is refused).
- SR-19: The faster agent-folder and `PATH` checks give the same answers as
  the ones they replace (accept or refuse, the kept `PATH` and its order,
  the path `Find` returns, `IgnoredError.Path`). Identity is device and
  inode together, every folder on the way compared, links included; no
  decision rests on the device alone, the last stat, a text prefix or a
  resolved path alone; every `PATH` entry is checked, and a walk error
  refuses it. Test: unit, differential.
- SR-20: A folder whose identity is that of `/` never counts, whatever path
  names it (`/proc/self/root` included). A worktree record, `commondir` or
  gitfile whose path goes through a per-process path (`/proc/self`,
  `/proc/thread-self`, `/proc/<pid>`, `/dev/fd`) makes no folder count; any
  other failure of the engine's own walk is decided by the OS as SR-17 says
  (U-20). Test: unit (a record naming `/proc/self/root/<sys>/.git` refuses
  no tool in `<sys>`).
- SR-20a: Before a hook decides, every file or folder the engine reads from
  a place agents can write (the repository, its `.git`, worktree records and
  the folders they name) is opened through one opener that never follows a
  final link and never waits on a pipe, a folder with `O_DIRECTORY`; no
  other open or directory listing of such a path exists in that code (U-20).
  Test: unit (`.git/worktrees` swapped for a FIFO: the hook answers without
  waiting) and a test that fails when the packages that decide before git
  runs call `os.Open`, `os.ReadDir` or `os.ReadFile` directly. The same
  opener reads, in the gates, `go.mod` and Go sources (goanalyzer), `go.mod`
  and the coverage report (testrunner) and the conventions folder (packs),
  and the test covers those packages too (U-23).
- SR-21: A tool refused because of a folder that came from a worktree
  record names that record and gives the `git worktree prune` or `remove`
  fix. Test: unit (the message). The refused folder, and every path from a
  file agents can write, is shown quoted and bounded (MR-6).

### Hooks never wait without end (hunt of round 2)

Scope (U-24): the core below is in this change; Windows job objects, the
list of what did not run, and pi's handling of an engine failure on Stop
(SR-22h, U-27) are the next change's.

- SR-22: Every program the engine starts from a hook or a gate (git, go,
  gofmt, node for tsc and the helper, bash, shellcheck, python for the
  helper, the project tools of the full tier) runs through one starter
  (SR-22d) with a deadline; a run that hits it is a finding that blocks
  (U-21). Test: acceptance (a FIFO `.gitignore`, a FIFO `.gitattributes`
  with a changed tracked file, a FIFO `.go` file in a changed module: Stop
  blocks before its timeout, naming the program).
- SR-22a: Each hook has a budget below its harness timeout: `PreToolUse`
  20 s, `Stop` and `SubagentStop` 540 s, `SessionStart` and
  `SubagentStart` 100 s. Every program's context ends at the budget less a 5 s
  reserve, so the hook can still give its own findings, and a
  watchdog independent of that context kills every live child group and
  gives exactly one blocking answer at the budget, even when the engine is
  stuck in its own work. Outside hooks (the CLI) each trusted program has a
  cap of 10 minutes; test suites keep their 15 minutes. Test: unit (a test
  that reads `plugin/hooks/hooks.json` and `pi/src/engine.ts` and asserts
  each budget is at most the harness timeout minus 10 s, 60 s and 20 s; a
  fake git that never exits gives a `PreToolUse` deny before 20 s plus the
  wait delay; an engine step blocked outside any program still answers at
  the budget).
- SR-22b: A timeout is never an answer. One runner decides that the
  deadline was reached, from the context or the watchdog, before it reads
  any exit status or stderr; a child ended by a signal (code -1), or one
  the engine killed (status 1 on Windows), is an error, never an exit
  status. Test: unit (a fake git that prints `fatal: not a git repository`
  and then sleeps: the hook blocks; a fake mypy that SIGKILLs itself:
  `tool-failed`, which fails at the base).
- SR-22c: On Linux and macOS every child gets its own process group, a
  cancel that kills the whole group, and a wait delay of about 2 s; Linux
  also sets a parent-death signal. On SIGTERM, SIGINT and the watchdog,
  every live group is killed before exit, and a group is signalled only
  while its leader is not yet reaped. On Windows children get the wait
  delay only, and a grandchild may outlive a kill: a documented limit until
  the next change. Test: unit (`sh -c 'sleep 600 & exec sleep 600'`
  returns within deadline plus wait delay, and no process of the group is
  left; removing the wait delay or the group kill fails it).
- SR-22d: Every program the engine starts goes through the one starter;
  the helpers are started with the hook's context, not
  `context.Background()`, and a helper request's limit is the smaller of
  60 s and what is left of the budget. No child gets the engine's stdin,
  stdout or stderr; stdin is the null device. Test: unit (fails when a
  package other than the starter calls `exec.Command` or
  `exec.CommandContext`, or `helperanalyzer` uses `context.Background()`;
  the starter's commands have no inherited stdio).
- SR-22f: A Stop attempt is counted once the Stop has run 10 s, or when
  it blocks, whichever comes first, and reset on a pass, so a Stop that
  hits the budget or a harness kill still escalates after the existing
  number of blocked Stops, and a Stop that passes within 10 s writes
  nothing (U-29). A Stop in a folder with no repository to check never
  touches the counter, and a counter that cannot be read or written makes
  an opted-in Stop block with a message, counted as far as it can be
  (CR-2). The counter is read without waiting on a special file. Test:
  unit (three Stops whose git never exits, or that are killed after 10 s:
  the Stop after them escalates; a passing Stop under 10 s leaves the
  state folder unchanged; outside any repository a read-only state folder
  passes).
- SR-22g: The timeout finding names the program, its arguments (quoted and
  bounded), the deadline, and any special file (named pipe, device,
  socket) found with Lstat alone among `.git/HEAD`, `.git/config`,
  `.git/commondir`, `.git/index`, `.git/packed-refs`, `.git/info/exclude`,
  the `.gitignore` and `.gitattributes` files on the changed paths, the
  files passed to the program, and, for a tool that loads whole packages or
  modules (`go vet`, `go build`, `go test`, `tsc`, `mypy`), the entries of
  the folders it loads (looked at only on a timeout, bounded). Test: unit (a FIFO `.git/HEAD`: the message
  names it); the acceptance cases of SR-22 assert the path appears.
- SR-23: The repository root git reports (`--show-toplevel`) is accepted
  only when it is, by identity, the folder holding the nearest `.git`
  entry at or above the directory git ran in (the event's working
  directory, or the existing parent the engine fell back to);
  `CLAUDE_PROJECT_DIR`'s folder is no alternative (U-22). Test: unit, real
  git (`core.worktree` naming a clean copy: the Stop gate and
  `gate --tier full` block and do not check the copy; naming a system
  folder: no tool there is refused and no git call runs there; a nested
  repository N inside P with `core.worktree=P`, working directory N,
  `CLAUDE_PROJECT_DIR=P`: P is checked as SR-24 says, and N is refused as
  moved when it is opted in).
- SR-23b: git's `--absolute-git-dir` and common directory must be, by
  identity, those that folder's `.git` leads to. Test: unit (`GIT_DIR`
  naming another repository's git directory blocks and names `GIT_DIR`;
  the submodule and linked-worktree cases pass).
- SR-23c: A mismatch blocks only a repository that is opted in, judged
  without its working tree: its committed config at HEAD or its local
  config; otherwise the hook exits 0 as not opted in. Test: unit (a
  repository not opted in with `core.worktree` elsewhere passes every
  hook; with the config committed, it blocks).
- SR-23d: The check runs right after the first git call, before any other
  git call (the older-git path's second call included), before the root is
  added to the refused folders and before any read of the root; from then
  on the root is the folder the engine walked itself, passed as
  `GIT_WORK_TREE` on every call. Test: unit (`core.worktree=/usr/bin` with
  a fake git that records its working directory: no call runs in
  `/usr/bin`, on both git paths).
- SR-23e: The same check applies to the CLI (`gate`, `audit`, `scope`,
  `config explain`, `config apply`, `discover`). The message names
  `core.worktree` and its file (the config, or `config.worktree` with
  `extensions.worktreeConfig`), `GIT_WORK_TREE` and `GIT_DIR`, and both
  folders, quoted and bounded; it says that git refuses every command,
  `git config` included, while `core.worktree` names a missing folder.
  `GIT_DIR` or `GIT_WORK_TREE` set by the user in an opted-in repository
  blocks with a message saying how to start the session without them
  (U-26). Test: unit (`gate --tier full` with `core.worktree` naming a
  clean copy exits 2 naming `core.worktree`; a path holding a newline and
  ESC is quoted).
- SR-23f: These pass, each a unit test with real git: a submodule (a
  gitfile into `../.git/modules/x` with `core.worktree=../../../x`); a
  linked worktree elsewhere and `.claude/worktrees/x`; `.git` a link to a
  directory; a working directory reached through a linked checkout;
  `core.worktree` naming the same folder through a link; a working
  directory spelled in another letter case on a case-insensitive file
  system (macOS or Windows CI).
- SR-23g: Identity is device and inode, or volume and file index; on
  Windows a file index of 0 is no identity and blocks. Test: unit with a
  fake stat.
- SR-23h: When the engine found a `.git` entry at or above the working
  directory but git says it is not a repository (`GIT_DIR`,
  `GIT_CEILING_DIRECTORIES`, a mount boundary), the hook blocks if that
  folder's working tree holds the committed config file (read with the
  opener of SR-20a); otherwise it passes as today. Test: unit
  (`GIT_DIR=nope` in an opted-in repository blocks; in one not opted in it
  passes).
- SR-24: When `CLAUDE_PROJECT_DIR` is set, it must be an absolute path;
  a relative one blocks every hook with a message. When it names a
  repository (found from its files as SR-23 finds one), Stop and
  SubagentStop always run that repository's gates and the guard always
  applies its guard, wherever the event's working directory is: inside
  the project, in a repository nested in it, in a submodule, or outside
  it (U-25, U-28). The working directory's repository is checked as well
  when it is another repository and opted in; a call either guard denies
  is denied, and Stop passes only when both pass. A linked worktree takes
  the project's place only as SR-24c allows. No path-text comparison and
  no submodule recognition decides which repositories are checked. Test:
  unit and acceptance (`git init nested` inside an opted-in project with
  a failing change, working directory `nested`: Stop blocks naming the
  project's finding, and a write to the project's `.millennium/` is
  denied; the same from a working directory outside the project, from a
  repository whose git directory is under the project's `.git/modules`,
  and from a case-variant spelling of the project's path (fake identities
  in the unit test); a relative `CLAUDE_PROJECT_DIR` blocks).
- SR-24a: An empty `CLAUDE_PROJECT_DIR` counts as unset. A set value must
  be absolute as the OS reads it (on Windows a drive or UNC path; `\x` and
  `C:x` are not), have no `..` part, and name an existing directory, links
  followed, looked at with stat and never opened. Otherwise every hook
  blocks with a message naming the variable and the fix; for a Stop that
  is a problem run, counted like any other, so it escalates. Test: unit
  table (relative, `/p/../q`, `\x` and `C:x` under Windows rules, a FIFO, a
  file, a missing path, a parent with mode 000: each blocks; a linked
  folder passes); acceptance (a relative value blocks).
- SR-24b: The project is the nearest repository at or above
  `CLAUDE_PROJECT_DIR`, plus every enclosing repository above it that is
  opted in (as SR-23c judges, or whose working tree holds the config
  file); Stop checks each, and each one's guard applies (U-31, T3). An
  enclosing `.git` that cannot be read counts only if its folder holds the
  config file. A folder from `CLAUDE_PROJECT_DIR` up to the first `.git`
  found, or up to the root, that holds the config file but has no `.git`
  makes every hook block: "the project's `.git` is missing or moved" (T4).
  Test: unit and acceptance, real git (session in `P/sub`, `git init`
  there, `sub` inside a component of P: Stop blocks with P's finding and a
  write to P's `.millennium/` is denied; P with the config and `.git`
  renamed: Stop blocks and the guard denies; a mode-000 `.git` placeholder
  above `$TMPDIR` with no config above it: passes). Removing the walk above
  the nearest `.git` fails the first case.
- SR-24c: A `Stop` (the main agent) never substitutes: it checks the
  project's own checkout, and the working directory's repository as well
  when that is another checkout (linked worktrees of the project
  included) and opted in. A `SubagentStop` checks a linked worktree W
  instead of the project only when all of these hold, each by file
  identity: W's git directory is an entry of `<project common>/worktrees/`
  read through the strict listing, not a link; that record's `commondir`
  leads to the project's common directory; its `gitdir` names `W/.git`;
  and W is opted in by the committed config at its HEAD with the config
  file in its working tree (U-30). Anything that cannot be told means both
  are checked; unlike SR-17, an unreadable record never helps a
  substitution, and the code keeps the two rules apart. Test: unit, real
  git (the forged gitfile and `commondir` of T1: Stop and SubagentStop
  both block with the project's finding and a write to the project's
  `.millennium/` is denied; a record whose `gitdir` names another folder:
  both checked; `git worktree add` at a commit before opt-in: SubagentStop
  blocks with the project's finding; a real opted-in
  `.claude/worktrees/x`: SubagentStop checks only x, Stop checks the
  project and x; a record's `gitdir` with mode 000: both checked). Removing
  the record condition fails the first case; removing the opt-in
  condition fails the third.
- SR-24d: The guard is never substituted: the project's guard always
  applies, wherever the working directory is, and the working directory's
  repository's guard as well when that is another opted-in repository
  (its linked worktrees with their own config included); a call either
  denies is denied. Test: unit (from T1's forged worktree, from a worktree
  at a commit before opt-in, from outside any repository and from a
  case-variant spelling with fake identities: a write to the project's
  `.millennium/` is denied).
- SR-24e: The CLI (`gate`, `audit`, `scope`, `config explain`,
  `config apply`, `discover`) acts on the repository of its directory (or
  `--dir`) only; `CLAUDE_PROJECT_DIR` only adds folders agents can write
  (SR-1). Test: unit (`config apply` and `gate --tier fast` in Q with
  `CLAUDE_PROJECT_DIR=P`: P's config file is unchanged byte for byte and
  the report names Q).
- SR-24f: When the project's run blocks and the working directory is
  outside the project's checkout, the Stop's reason heads that report "in
  the session's project <P> (`CLAUDE_PROJECT_DIR`), which every Stop of
  this session checks", says that an agent whose task did not change those
  files must not change them and should report them, and tells the user
  the way out: commit or stash the project's own changes, or start the
  session in the task's folder (U-32). Escalation after the existing
  number of blocked Stops applies unchanged; no setting an agent can reach
  skips it. A guard deny caused by the project's unreadable config or
  worktree records names the project's file or folder and says only the
  user can fix it. Test: unit (message text, quoted and bounded);
  acceptance (working directory in Q, not opted in, and P with a failing
  change: three Stops block naming P, the fourth escalates).
- SR-22f1: A Stop is counted at most once: the 10 s timer and the block
  path take one lock in the hook run; a pass that finds a count in flight
  waits for that write, then resets; once the Stop is decided the timer
  writes nothing. Test: unit with a fake store whose increment blocks
  until released (a pass during the increment leaves no counter; a timer
  firing after a pass writes nothing; a block before 10 s with the timer
  firing counts once), under `-race`; removing the lock fails it.
- SR-22f2: A pass removes a count left by earlier Stops; a pass with no
  counter writes nothing and creates no folder. Test: unit (counter at 2,
  a passing Stop at 1 s, then a failing Stop reports attempt 1; a missing
  state folder is still missing after a pass).
- SR-22f3: The counter is opened without following a final link and
  without waiting, and refused unless it is a regular file, with a
  message naming the file and the fix. Test: unit (a FIFO counter: the
  Stop answers within 1 s; a counter that is a link: refused).
- SR-22f4: At the budget, an uncounted Stop answers
  `{"decision":"block",...}` with exit 0, saying it could not be counted,
  never exit 2 alone (QT-2); the watchdog never waits for a counter write
  in flight. Test: unit (the increment blocks forever and the budget is
  lowered: a JSON block arrives within the budget plus 1 s, exit 0).
- SR-22f5: A panic in the Stop's own path is recovered and answered as a
  counted, blocked attempt ("engine bug"). Test: unit (a fake Stop use
  case that panics: three Stops block, the fourth escalates).
- SR-22f6: A counter error, from the timer or the block, blocks only when
  a repository the Stop checked is opted in; the 10 s is measured from
  the hook's start on the monotonic clock and injected in tests. Test:
  unit (read-only state folder, a project not opted in, an 11 s Stop from
  a fake slow git: passes; the same opted in: blocks with the counter
  message).

## Re-checks

- Any change -> `bash scripts/verify.sh`.
- Changed workflow or release script -> the CI run on the pull request.

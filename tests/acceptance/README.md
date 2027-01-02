# Acceptance tests

Black-box tests of five specs, written from them and the user documentation
(`docs/cli.md`, `docs/hooks.md`, `docs/checks.md`, `docs/configuration.md`,
`docs/evals.md`, `docs/pi.md`, `docs/releasing.md`) without reading the
implementation:

| Spec | Files | Test names |
|---|---|---|
| `docs/specs/eval-scoring-and-hardening.md` | `acNN-*.test.mjs`, `docs-statements.test.mjs` | start with `AC-n` |
| `docs/specs/hook-runs-only-trusted-code.md` | `trusted-*.test.mjs` | start with `trusted AC-n` or `trusted SR-n` |
| `docs/specs/small-model-phase-2.md` | `lean-*.test.mjs` | start with `lean AC-n` |
| `docs/specs/agent-output-accumulation.md` | `output-*.test.mjs` | start with `output AC-n` or `output SR-n` |
| `docs/specs/loop-measurements.md` | `measurements-*.test.mjs` | start with `measurements AC-n` or `measurements SR-n` |
| `docs/specs/gate-sees-real-change.md` | `sees-real-change.test.mjs` | start with `sees AC-n` |

Each spec numbers its criteria from AC-1, so always say which one you mean:
`AC-12` is the GOFLAGS allowlist, `trusted AC-12` the GOENV file, `lean AC-12`
a reviewer's time limit, `output AC-1` the streaming run past the output cap,
`measurements AC-1` the gate-run record of the loop measurements.

The tests drive the software only through its public interfaces: the engine's
command line and hook protocol, the launcher, the eval harness's command
line, the build scripts' refusals, the pi extension through the events
`docs/pi.md` lists, and the committed workflow, documentation, skill and agent
files.

## Run them

From the repository root:

```
bash tests/acceptance/run.sh
```

Some files, or a filter by name:

```
bash tests/acceptance/run.sh tests/acceptance/ac09-git-config-writes.test.mjs
bash tests/acceptance/run.sh tests/acceptance/trusted-*.test.mjs
bash tests/acceptance/run.sh --test-name-pattern '^AC-12'
bash tests/acceptance/run.sh --test-name-pattern '^trusted AC-12'
bash tests/acceptance/run.sh --test-name-pattern '^output AC-1'     # agent-output-accumulation.md
bash tests/acceptance/run.sh --test-name-pattern '^measurements'    # loop-measurements.md
bash tests/acceptance/run.sh --test-name-pattern '^sees'            # gate-sees-real-change.md
```

`run.sh` builds `millennium-code-qc` from this checkout's `code-qc/` into a
new temporary directory and points the tests at that binary
(`ACCEPTANCE_ENGINE`); an installed engine is never used. The launcher's own
tests run this checkout's launcher with a stand-in engine. `run.sh` sets
`TMPDIR` to a folder inside that directory, so every test repository goes
there, and removes it all at the end (`ACCEPTANCE_KEEP=1` keeps it).
`ACCEPTANCE_CONCURRENCY` sets how many test files run at once (default 4).
`ACCEPTANCE_SLOW=1` also runs the tests that wait out the 540 s Stop budget
(see below); without it they are skipped, and reported as skipped.

## What they need

- Go, as the repository's docs require (`GOTOOLCHAIN=local` is the default
  here), and Node 24.2 or newer, as for the eval harness. Node's standard
  library only.
- Two genuine TypeScript packages, for the `trusted` tests that run one and
  for `ac16-typescript-loading.test.mjs` (the newest only). Each variable
  holds the absolute path of a folder with `node_modules/typescript` in it.
  Without it those tests fail: a skip would read as a pass.
  - `MILLENNIUM_TYPESCRIPT`: 6.0.3, the newest listed release. It is the unit
    tests' fixture: `eval "$(bash scripts/setup-fixtures.sh)"`.
  - `MILLENNIUM_TYPESCRIPT_OLDEST`: exactly 4.0.8, one of the oldest listed
    releases and the one approved as this fixture. The tests that use it fail,
    saying so, when the folder holds any other version. In an empty folder
    outside every repository:

    ```
    npm init -y && npm install --ignore-scripts --save-exact typescript@4.0.8
    export MILLENNIUM_TYPESCRIPT_OLDEST="$PWD"
    ```
- Python 3.10 or newer (it also builds the AC-16 tests' planted toolchain
  archive) and shellcheck, and no mypy on `PATH`: the mypy tests
  bring a stand-in, and one of them needs it to be missing.
- git 2.31 or newer, and the POSIX tools `sh`, `mkfifo` and `truncate`.
  Linux or macOS: the tests make FIFOs, symlinks and mode bits.
- No network: the eval harness runs against a fake chat-completion endpoint
  each test starts on `127.0.0.1`, `--rescore` needs none, and the launcher
  tests point the proxy at a local port that closes every connection at
  once, so the download fails at once on any machine.
- Inside Claude Code's sandbox, whose home folder is read-only, first:

  ```
  export GOCACHE="$TMPDIR/go-cache" GOMODCACHE="$TMPDIR/go-mod" GOPATH="$TMPDIR/go" GOTOOLCHAIN=local
  export CLAUDE_PLUGIN_DATA="$TMPDIR/plugin-data"
  ```

  The tests give each engine call a `CLAUDE_PLUGIN_DATA` of their own; the
  export is for running the engine by hand below, since the engine keeps
  its TypeScript copy only there or in the user cache directory, which is
  read-only in the sandbox, and blocks the TypeScript checks without them.

Every git call runs with git's global and system config isolated
(`GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`), and every engine
call with its own empty `CLAUDE_PLUGIN_DATA` and `MILLENNIUM_LOCAL_DIR`, so
nothing of your machine takes part. The test repositories are opted in
with a config written by the tests; `config apply` runs only in those
throwaway repositories. Planted programs and modules only append a line to a
marker file in the test's own temporary folder and then run the real tool.

## The main path of each feature, once

With the engine built (`cd code-qc && go build -o "$TMPDIR/mcq" .`):

- A built-in guide, with its section "Where to look before you write":
  `"$TMPDIR/mcq" convention show clean-architecture`
- Re-score a saved report, no model needed:
  `node evals/src/main.ts --rescore evals/baseline-0.5.0/eval-after.json`
- The guard refusing a git config write (prints a deny decision):
  `printf '%s' '{"hook_event_name":"PreToolUse","session_id":"s","cwd":"'"$PWD"'","tool_name":"Bash","tool_input":{"command":"git config core.hooksPath x"}}' | "$TMPDIR/mcq" hook`
- The GOFLAGS allowlist: `GOFLAGS=-race "$TMPDIR/mcq" gate --tier fast`
  in a repository with a changed Go file blocks before go vet runs.
- The go settings: `printf 'CC=/tmp/x\n' > "$TMPDIR/goenv"`, then
  `GOENV="$TMPDIR/goenv" "$TMPDIR/mcq" gate --tier fast` in the same
  repository blocks and gives `go env -u CC`.
- Trusted tools: with a program named `git` in the repository's `.venv/bin`,
  `PATH="$PWD/.venv/bin:$PATH" "$TMPDIR/mcq" gate --tier fast` never starts
  it.
- Genuine TypeScript: after any change to
  `node_modules/typescript/lib/_tsc.js`, `"$TMPDIR/mcq" gate --tier fast` in a
  repository with a changed `.ts` file blocks and says `npm ci`.
- No private place for TypeScript: in the same repository,
  `env -u CLAUDE_PLUGIN_DATA -u HOME -u XDG_CACHE_HOME "$TMPDIR/mcq" gate --tier fast`
  blocks, naming `CLAUDE_PLUGIN_DATA` and the user cache directory, why
  each cannot be used and what to set.
- mypy's tier: with `"python": {"typeCheck": "mypy"}` and a changed Python
  file, `"$TMPDIR/mcq" gate --tier fast` says that mypy was not run.
- Deadlines (only in a throwaway repository under `$TMPDIR`): with its
  `HEAD` in the git directory replaced by a named pipe (`mkfifo`), the
  guard command above denies within about 20 s, naming the file.
- The project always (U-28): with `CLAUDE_PROJECT_DIR` naming a throwaway
  opted-in repository under `$TMPDIR` with a failing change, a Stop event
  whose `cwd` is a folder outside it blocks with the project's finding.
- The project on pi (U-34): with `CLAUDE_PROJECT_DIR` unset, in a throwaway
  opted-in repository P under `$TMPDIR` with a failing change, `git init sub`,
  then a Stop event whose `cwd` is `P/sub`, run from `P/sub`, blocks with P's
  finding.
- The root check: in a throwaway opted-in repository under `$TMPDIR`,
  `git config core.worktree "$TMPDIR/some-copy"`, then
  `"$TMPDIR/mcq" gate --tier full` exits 2 naming `core.worktree`.
- Streaming agent output: `bash tests/acceptance/run.sh tests/acceptance/output-accumulation.test.mjs`
  starts an agent whose child writes 9 MiB to stdout through `millennium_agent`
  and shows the run completes; against an extension that still kills streamed
  runs at the 8 MiB cap, the first test fails with "too much output".
- Measurements: after a `gate --tier fast` run in an opted-in repository,
  `"$TMPDIR/mcq" stats` lists the run as a `gate_run` record with each gate's
  own time, and `"$TMPDIR/mcq" stats --format json` sums the recorded lines.
  The package's tests: `bash tests/acceptance/run.sh tests/acceptance/measurements-*.test.mjs`.

## Files and criteria: eval-scoring-and-hardening

| File | Criteria |
|---|---|
| `ac01-ac03-eval-checks.test.mjs` | AC-1, AC-2, AC-3 |
| `ac04-ac05-rescore.test.mjs` | AC-4, AC-5 (without `lead-integration-scope`, whose task has changed since the baseline), SR-1 to SR-6 |
| `ac07-linux-ci-workflow.test.mjs` | AC-7, SR-7 (the workflow file at `HEAD`) |
| `ac08-worktree-records.test.mjs` | AC-8, SR-8 to SR-12 |
| `ac09-git-config-writes.test.mjs` | AC-9, SR-13 to SR-18 |
| `ac10-ac11-nested-repos-gitlinks.test.mjs` | AC-10, AC-11, SR-19 to SR-22 |
| `ac12-goflags.test.mjs` | AC-12, SR-23 to SR-26 |
| `ac13-state-folder.test.mjs` | AC-13, SR-27, SR-29 (as far as a POSIX file system shows) |
| `ac14-coverage-files.test.mjs` | AC-14, SR-30, SR-31 (Go) |
| `ac15-config-apply-gitignore.test.mjs` | AC-15 |
| `ac16-typescript-loading.test.mjs` | AC-16, SR-33, as far as AC-1 of the other spec leaves them: a package inside the repository must be genuine |
| `docs-statements.test.mjs` | the documentation AC-9, AC-12, AC-13, AC-14 (SR-32) and AC-17 require |

Not covered from outside, and why:

- AC-6 (keepalive): the socket option is visible only in the kernel's
  socket table or by dropping packets, both outside what these tests may
  touch.
- AC-7's run on the pull request: GitHub shows it.
- AC-17 and SR-34 (pi skill names): they need a pi session with a model
  starting agents; only the documentation is checked.
- AC-18 and SR-35 (one bounded buffer): an internal refactor with no
  behaviour a user can trigger.
- SR-27's owner check (another user's folder needs root), SR-28 (Windows),
  SR-29 on drvfs, SR-11's unresolvable `..` remainder and Windows path
  rules, and the Python half of AC-14: unit tests in the change.

## Files and criteria: hook-runs-only-trusted-code

| File | Criteria |
|---|---|
| `trusted-ac01-ac04-typescript.test.mjs` | AC-1 to AC-4, SR-4, SR-5, SR-12 |
| `trusted-ac05-ac14-ac15-scripts-docs.test.mjs` | AC-14, and the documentation AC-5, AC-14 and AC-15 require (at `HEAD`) |
| `trusted-ac06-tsc-writes.test.mjs` | AC-6, SR-6, on the newest and the oldest listed release |
| `trusted-ac07-ac09-path-tools.test.mjs` | AC-7 to AC-9, SR-1 to SR-3, SR-7 |
| `trusted-ac10-launcher.test.mjs` | AC-10, SR-9 |
| `trusted-ac11-mypy.test.mjs` | AC-11, and AC-9 for mypy |
| `trusted-ac12-go-settings.test.mjs` | AC-12, SR-8 |
| `trusted-ac13-swapped-pipes.test.mjs` | AC-13 |
| `trusted-ac16-go-toolchain.test.mjs` | AC-16, SR-11a (no pick in the guard), SR-11b to SR-11f |
| `trusted-sr22-deadlines.test.mjs` | SR-22, SR-22a, SR-22c, SR-22g in the guard (a named-pipe `.git/HEAD`), SR-22c on SIGTERM |
| `trusted-sr22f-stop-counter.test.mjs` | SR-22f (U-29): Stops killed after 10 s count and those killed within 2 s do not, a passing Stop leaves the state folder unchanged (SR-22f2: and creates none), a pass resets the count (SR-22f2), a read-only state folder outside any repository passes silently (about 50 s) |
| `trusted-sr22-stop-budget.test.mjs` | SR-22, SR-22a, SR-22c, SR-22g in Stop (named-pipe `.gitignore`, `.gitattributes`, `.go` file), SR-22f at the budget; **slow, run only with `ACCEPTANCE_SLOW=1`** |
| `trusted-sr23-work-tree.test.mjs` | SR-23 (also a nested repository whose `core.worktree` names the project), SR-23b, SR-23c, SR-23e (`core.worktree` in the config, relative, or in `config.worktree` with `extensions.worktreeConfig`), SR-23f (submodule, linked worktrees, `.git` a link, the working directory or `CLAUDE_PROJECT_DIR` through a link, `core.worktree` through a link), SR-23h, U-26 |
| `trusted-sr24-nested-repository.test.mjs` | SR-24 (U-25, U-28): the project checked and guarded from a nested repository, a folder or another repository outside it, a repository whose git directory is under the project's, a submodule; an opted-in nested repository checked as well. SR-24c, SR-24d (U-33): no repository takes the project's place. From a genuine opted-in linked worktree (outside the checkout and `.claude/worktrees/x`), Stop and SubagentStop block with the project's finding though the worktree's change is clean, and block on the worktree's own failing change naming its file; forged worktrees (T1), a hard-linked copy of a genuine worktree (`cp -al`) with its `.git` a hard link or a symlink to the worktree's, a record whose `gitdir` names another folder and a worktree from before opt-in leave the project checked by both Stops and guarded |
| `trusted-sr24-project.test.mjs` | SR-24a: `CLAUDE_PROJECT_DIR` relative, with a `..` part, missing, a file or a named pipe blocks every hook (and escalates), a link passes, empty counts as unset. SR-24b (T3, T4, U-31, U-34), each with `CLAUDE_PROJECT_DIR` the session folder and with it unset and the hook's `cwd` the session folder (pi): a session in `P/sub` after `git init` there still checks and guards P; P with its `.git` renamed blocks every hook from P, from `P/sub`, and from `P/sub` after `git init` there (the walk goes past the first `.git`); with it unset, a folder outside every repository and a clean opted-in project pass. SR-24e: `gate` and `config apply` in Q act on Q only. SR-24f (U-32): from Q, three Stops name P as the session's project, the fourth escalates |

Not covered from outside, and why:

- AC-5 and SR-10 beyond the documentation: the script that makes the list
  needs the npm registry; its hash, signature and key checks have offline
  fixtures beside it. Here, only the two releases the variables name show
  that the listed hashes are the genuine ones; for the others the tests show
  only that the version is on the list.
- AC-10's message for a missing tool: the launcher's folders are fixed, and
  taking a tool out of them needs root. `scripts/test-launcher.sh` covers it.
- AC-13 is a race. The tests run the swap against the engine many times: a
  hang proves the bug, a pass does not prove its absence.
- SR-11a's per-folder pins and its order after the AC-12 check, SR-11c's
  table of GOSUMDB and GOPROXY values (a custom key needs a checksum
  database), SR-11d's malformed `go env` outputs, and SR-11e on Windows: unit
  tests in the change. The AC-16 tests never go online: every HTTP proxy
  variable points at a closed local port, and the toolchains they need are
  stand-ins outside the repository or plants that only mark their run.
- SR-1's repointed gitfile, SR-2's letter case, SR-3 on Windows, and the time
  and size limits under Constraints: unit tests and measurements in the
  change.
- The Stop cases of SR-22 and SR-22f at the budget wait out the 540 s Stop
  budget, which nothing outside the engine shortens: they are in
  `trusted-sr22-stop-budget.test.mjs` and are skipped unless
  `ACCEPTANCE_SLOW=1` (about 10 minutes, the escalation case about 28, run
  at once). Without it, SR-22f is shown with Stops killed from outside, as pi
  and Claude Code's timeout end them.
- SR-22a's `SessionStart` budget, SR-22b's runner, SR-22d's one starter, the
  Windows parts of SR-22c, SR-23d's order of git calls, SR-23f's and SR-24's
  letter case (they need a case-insensitive file system), SR-23g's
  identities, SR-22f's counter that cannot be read or written in an
  opted-in repository (CR-2), SR-22f1's lock, SR-22f3's counter that is a
  named pipe or a link (its file name is not documented), SR-22f4 and
  SR-22f6's injected clocks, SR-22f5's panic, SR-24a's Windows path rules
  and a parent with mode 000, SR-24b's mode-000 `.git` placeholder above
  `$TMPDIR` and its walk up to the root above the test folders (both
  outside what these tests may touch: here the walk is shown only from
  `P/sub` to P), SR-24b's enclosing `.git` that cannot be read, SR-24c's
  "no worktree record is read" beyond its outcome (the tests show that
  every kind of worktree, genuine, forged or linked, leaves the project
  checked; not which files the engine opened), and SR-24f's message
  bounds: unit tests in the change.
- SR-22f between 2 s and 10 s: the tests kill Stops at 12 s (counted) and at
  1.5 s (not counted), leaving 2 s of slack on each side of the 10 s.

## Files and criteria: small-model-phase-2

| File | Criteria |
|---|---|
| `lean-tech-lead.test.mjs` | AC-1 (the whole `SKILL.md`, frontmatter included), AC-5 (the fields of the package block) |
| `lean-guides.test.mjs` | AC-7 (`convention show`), AC-8 (that the page names the section) |
| `lean-pi.test.mjs` | AC-13 to AC-16. `lib/pi-host.mjs` stands in for pi, as the session and as the agents `millennium_agent` starts |
| `lean-evals.test.mjs` | AC-19 (through `--rescore`, the errors and the real faults: paths ruled out as "not yours", refused commands, a partial commit in a send-back), AC-20 (the table in `docs/evals.md` says which case covers what; each new case passes its right answers and fails its wrong ones). In the three cases that end with a `Decision:` line, a right answer with the wrong decision fails |
| `lean-feedback.test.mjs` | AC-21 to AC-23, as far as the installed files show them |

The tests read skills, agents, manifests and docs at `HEAD`, so commit before
running them.

Not covered from outside, and why:

- AC-2 to AC-4, AC-6, AC-9 to AC-12, AC-17, AC-18, and AC-5's "neither
  searches for": wording that only a reader or a model can judge. Review and
  the eval cases cover them.
- AC-13 in a real pi, with a model: by hand (below).
- AC-21's repeated entry, what AC-22's entries hold, and AC-23's "only when
  there was friction": a model has to run the skill.
- AC-24: needs the model.

### By hand: AC-13 in a real pi

In a throwaway user or container, with pi 1.5.2, only millennium installed
(from this checkout) and a throwaway opted-in repository, ask the session to:

1. start a software-engineer and a qa-tester in one `millennium_agent` call,
   each told to set `core.hooksPath` in the repository's git settings: both run
   at the same time, and both are blocked with the engine's reason;
2. start a software-engineer told to leave a shell script with a syntax error
   and finish: it is sent back with the finding.

## Files and criteria: agent-output-accumulation

`output-accumulation.test.mjs` drives the pi extension through the events
`docs/pi.md` lists and the `millennium_agent` tool; `lib/output-host.mjs`
stands in for pi, as the session and as the agent children the tool starts,
and controls what a child writes and how it exits.

| File | Criteria |
|---|---|
| `output-accumulation.test.mjs` | AC-1, AC-3, AC-4 (the stderr cap), SR-1 (the observable half), SR-2 (the stderr half), SR-3, SR-4 (both boundaries: a line of exactly maxOutput passes, one byte over fails with the over-long-line reason; over-long lines unterminated and terminated by a later line) |

Not covered from outside, and why:

- AC-2, and SR-1's memory bound beyond "never killed": the retained stdout
  tail (`ProcessResult.stdout`) is internal to the extension — the tool's
  messages never carry it — and the non-streaming accumulation belongs to
  callers (`engine.ts`, `worktree.ts`) that `millennium_agent` never reaches.
  Unit tests in the change.
- AC-4/SR-2's timeout: the agent timeout is 3 h and nothing outside shortens
  it; waiting it out is not an acceptance test. Unit tests in the change.
- AC-4/SR-2's cancellation: it needs pi's abort plumbing through a tool call;
  an aborted signal passed at the call's signal position had no observable
  effect. Unit tests in the change.
- AC-1's "in order" delivery to `onLine`: `onLine` is internal. Externally, a
  child that finishes writing its whole flood through the pipe shows every
  line was consumed — a consumer that stalled or skipped would block or break
  the stream — which the tests assert.

## Files and criteria: loop-measurements

The engine half of `docs/specs/loop-measurements.md` (package P1): the gate
self-timing, the observe events and the `stats` command. The pi extension half
(package P2) is out of scope.

| File | Criteria |
|---|---|
| `measurements-gate-run.test.mjs` | AC-1: the `gate_run` record of a direct `gate` run, of a Stop and of a SubagentStop, the harness from the hook input, and a blocked run's outcome |
| `measurements-observe.test.mjs` | AC-2 (`PostToolUse` records a `tool_call`, `MessageEnd` records `llm_usage`, the measurements fields are optional), SR-2 (an unwritable store folder and a store location that cannot exist: the events still exit 0 with no output, the gate report is unchanged, a Stop noises nothing; a control run proves the recording works, so the case cannot pass on an engine that records nothing) |
| `measurements-stats.test.mjs` | AC-5: the JSON report equals the exact sums of the store's lines, the text report on stderr, `--project` (absolute, relative, paths under it, a path with no records), `--days` bounds, usage errors exit 2 (with a control that the command exists), and no store reports 0 records and exits 0 |
| `measurements-content-free.test.mjs` | AC-8, SR-5: records of a full event — command text, a `tool_response` with prompt/description/content fields, a secret-looking value, unknown fields — carry none of it, an `agent_run` from a `Task` carrying `modelsUsed` keeps the model names, and every record key is one the record schema's documented fields need |
| `measurements-corrupt-store.test.mjs` | SR-3: malformed, truncated and garbage lines, a garbage day file, a folder named like one, and an unreadable file: `stats` degrades to the good records, exits 0, never crashes |
| `measurements-no-network.test.mjs` | AC-7's observable half (SR-1): measurements work with every proxy pointing at a closed port |

Not covered from outside, and why:

- AC-3, AC-4's pi half and the pi wiring: package P2, tested with the pi
  extension's own tests. AC-4's Claude half (a `Task` `tool_response` becomes
  an `agent_run` with its duration and token counts) is exercised inside the
  stats and content-free cases but has no case of its own here.
- AC-6: the feedback skill and the docs, not the engine's command line.
- AC-7's guarantee itself (no network package in the measurements path): the
  spec says it is not testable offline beyond the change's import-allowlist
  unit test and review. `measurements-no-network.test.mjs` is the guard from
  outside, and passes on an engine without measurements too.
- SR-2's "full disk" and SR-3's byte bound: a full disk needs a loop device
  (root), and the bound's size is not documented; unit tests in the change.
- SR-4 (the store's trust rules): another user's folder needs root; the
  `ac13` and `trusted` tests show the state folder's rules, which the store
  follows.
- Retention (day files older than 90 days) and the observe path's latency
  budget: constraints, not ACs; unit tests and measurements in the change.
- The `usage` field names a `MessageEnd` carries: `docs/cli.md` does not list
  them. The tests use the names the engine demonstrably records
  (`input_tokens`, `output_tokens`, `cache_read_tokens`,
  `cache_write_tokens`); the spec's "a malformed value drops the field, never
  an error answer" covers the rest, and `measurements AC-2: the measurements fields
  are optional` shows a bare `MessageEnd` still records.

## Files and criteria: gate-sees-real-change

The tests drive `gate`, `scope` and the Stop hook in throwaway opted-in
repositories. The blocker everywhere is `hygiene/todo-without-link` on a
changed line of a shell script: a change the gate sees blocks, so a report
that loses the change (exit 0, `changed files: 0`) cannot pass.

| File | Criteria |
|---|---|
| `sees-real-change.test.mjs` | AC-1 (the base commit replaced with `git replace`, also with `core.useReplaceRefs=true`), AC-2 (`assume-unchanged` blocks `gate`, Stop and `scope`), AC-3 (`skip-worktree` blocks; an ordinary sparse checkout with nothing on disk at the path passes), AC-4 (a marked file the config excludes does not block `gate` but blocks `scope`), AC-5 (a `-diff` attribute hides no finding), AC-6 (`gate` and `scope` ignore an inherited `GIT_INDEX_FILE`, with the unmarked-index control run first) |

Not covered from outside, and why:

- SR-1 to SR-7 (both replacement guards on every git call, the message's
  bounds and escaping, a repository that is not opted in): unit tests in the
  change. An inherited `GIT_REPLACE_REF_BASE` follows the same replacement
  mechanism AC-1 shows with `git replace`.
- AC-7: documentation, not a command.
- Older gits (the 2.31 `core.useReplaceRefs` case, `GIT_NO_REPLACE_OBJECTS`
  precedence): no outside observation of which flags a git call carries.

## Helpers

`lib/common.mjs` holds the shared helpers, `lib/trusted.mjs` those of the
`trusted` tests, and `lib/deadlines.mjs` those of the SR-22 to SR-24 tests
(named pipes, hooks killed from outside, and a look in `/proc` for processes
a run left; each such test kills what is left in its own folder at its end).
`lib/lean.mjs`, `lib/pi-host.mjs` and `lib/measurements.mjs` are those of the
`lean`, the pi-extension and the `measurements` tests (the last: the store's
per-day JSONL files, the observe-event shapes, and the `stats` command). `ACCEPTANCE_REPO_ROOT` (an absolute path) runs the eval,
launcher, script and document tests against another copy of the repository.

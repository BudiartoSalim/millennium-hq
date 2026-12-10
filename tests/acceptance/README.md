# Acceptance tests

Black-box tests of `docs/specs/eval-scoring-and-hardening.md`, written from
the spec and the user documentation (`docs/cli.md`, `docs/hooks.md`,
`docs/checks.md`, `docs/configuration.md`, `docs/evals.md`, `docs/pi.md`,
`docs/releasing.md`) without reading the implementation. They drive the
software only through its public interfaces: the engine's command line and
hook protocol, the eval harness's command line, and the committed workflow
and documentation files.

## Run them

From the repository root:

```
bash tests/acceptance/run.sh
```

One file, or a filter by name:

```
bash tests/acceptance/run.sh tests/acceptance/ac09-git-config-writes.test.mjs
bash tests/acceptance/run.sh --test-name-pattern 'AC-12'
```

`run.sh` builds `millennium-code-qc` from this checkout's `code-qc/` into a
new temporary directory and points the tests at that binary
(`ACCEPTANCE_ENGINE`); an installed engine or the plugin's launcher is never
used. It sets `TMPDIR` to a folder inside that directory, so every test
repository goes there, and removes it all at the end (`ACCEPTANCE_KEEP=1`
keeps it). `ACCEPTANCE_CONCURRENCY` sets how many test files run at once
(default 4).

## What they need

- Go, as the repository's docs require (`GOTOOLCHAIN=local` is the default
  here), and Node 24.2 or newer, as for the eval harness. Node's standard
  library only: nothing to install.
- git 2.31 or newer, and the POSIX tools `sh`, `mkfifo` and `truncate`.
  Linux or macOS: the tests make FIFOs, symlinks and mode bits.
- No network: the eval harness runs against a fake chat-completion endpoint
  each test starts on `127.0.0.1`, and `--rescore` needs none.
- Inside Claude Code's sandbox, whose home folder is read-only, first:

  ```
  export GOCACHE="$TMPDIR/go-cache" GOMODCACHE="$TMPDIR/go-mod" GOPATH="$TMPDIR/go" GOTOOLCHAIN=local
  ```

Every git call runs with git's global and system config isolated
(`GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`), and every engine
call with its own empty `CLAUDE_PLUGIN_DATA` and `MILLENNIUM_LOCAL_DIR`, so
nothing of your machine takes part. The test repositories are opted in
with a config written by the tests; `config apply` runs only in those
throwaway repositories.

## The main path of each feature, once

With the engine built (`cd code-qc && go build -o "$TMPDIR/mcq" .`):

- Re-score a saved report, no model needed:
  `node evals/src/main.ts --rescore evals/baseline-0.5.0/eval-after.json`
- The guard refusing a git config write (prints a deny decision):
  `printf '%s' '{"hook_event_name":"PreToolUse","session_id":"s","cwd":"'"$PWD"'","tool_name":"Bash","tool_input":{"command":"git config core.hooksPath x"}}' | "$TMPDIR/mcq" hook`
- The GOFLAGS allowlist: `GOFLAGS=-race "$TMPDIR/mcq" gate --tier fast`
  in a repository with a changed Go file blocks before go vet runs.

## Files and criteria

| File | Criteria |
|---|---|
| `ac01-ac03-eval-checks.test.mjs` | AC-1, AC-2, AC-3 |
| `ac04-ac05-rescore.test.mjs` | AC-4, AC-5, SR-1 to SR-6 |
| `ac07-linux-ci-workflow.test.mjs` | AC-7, SR-7 (the workflow file at `HEAD`) |
| `ac08-worktree-records.test.mjs` | AC-8, SR-8 to SR-12 |
| `ac09-git-config-writes.test.mjs` | AC-9, SR-13 to SR-18 |
| `ac10-ac11-nested-repos-gitlinks.test.mjs` | AC-10, AC-11, SR-19 to SR-22 |
| `ac12-goflags.test.mjs` | AC-12, SR-23 to SR-26 |
| `ac13-state-folder.test.mjs` | AC-13, SR-27, SR-29 (as far as a POSIX file system shows) |
| `ac14-coverage-files.test.mjs` | AC-14, SR-30, SR-31 (Go) |
| `ac15-config-apply-gitignore.test.mjs` | AC-15 |
| `ac16-typescript-loading.test.mjs` | AC-16, SR-33 |
| `docs-statements.test.mjs` | the documentation AC-9, AC-12, AC-13, AC-14 (SR-32) and AC-17 require |

Not covered from outside, and why:

- AC-6 (keepalive): the socket option is visible only in the kernel's
  socket table or by dropping packets, both outside what these tests may
  touch.
- AC-7's run on the pull request: GitHub shows it.
- AC-17 and SR-34 (pi skill names): they need a pi session with a model
  calling `millennium_agent`; only the documentation is checked.
- AC-18 and SR-35 (one bounded buffer): an internal refactor with no
  behaviour a user can trigger.
- SR-27's owner check (another user's folder needs root), SR-28 (Windows),
  SR-29 on drvfs, SR-11's unresolvable `..` remainder and Windows path
  rules, and the Python half of AC-14: unit tests in the change.

`lib/common.mjs` holds the shared helpers. `ACCEPTANCE_REPO_ROOT` (an
absolute path) runs the eval and document tests against another copy of
the repository.

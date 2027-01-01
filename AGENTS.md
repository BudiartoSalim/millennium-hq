# millennium-hq

Source of millennium, a quality- and security-first multi-agent plugin for AI
coding harnesses: Claude Code first, and pi through an extension. `docs/design.md` is the design: roles,
workflow, enforcement model, gate engine, conventions and build order. Read it
before any structural change, and update it in the same change when a decision
moves.

In this repository, agents may change .millennium/ when the user asks. The proposal rule applies to projects using the plugin.

## Layout

```
code-qc/                      millennium-code-qc, the code quality engine; Go standard library only
  main.go                     composition root ONLY
  cmd/typescript-releases/    makes the list of genuine TypeScript releases from the npm registry
                              (scripts/typescript-releases.sh runs it; docs/releasing.md)
  internal/domain/            config, components, patterns, packs and layer
                              rules, limits, facts, verdict
  internal/application/
    port/                     interfaces the core needs
    gate/                     the checks (toolchain, structure, shell, hygiene, build, tests, deps); each reports findings
    usecase/                  load config, run gates, audit, explain, guard, stop, scope, apply, discover
  internal/infrastructure/    analysiscache, approvals, boundedio (bounded output buffers),
                              buildtools, configfile, gitrepo (with agentfolders: the folders
                              agents can write, worked out from files before git runs), goanalyzer,
                              goenv (the one go env reader: GOFLAGS in each place, the GOENV
                              file's settings that choose programs, where go's caches are and
                              whether they are writable, and the pick and pin of each folder's
                              Go toolchain; goenv/fakego stands a test binary in for go, for
                              tests only),
                              helperanalyzer (TypeScript and Python helpers, embedded), manifests,
                              measurements (the local measurement records: gate runs, tool calls,
                              subagent runs and token usage; per-day JSONL in the plugin data
                              directory, kept 90 days, local only), packs (convention packs: the
                              built-in ones embedded, the project's read from
                              .millennium/conventions), projectfiles, registry,
                              shellanalyzer, shelltools (bash -n, shellcheck), starter (starts
                              every program: deadline, process group, outcome; KillAll for
                              the hooks' watchdog), statestore,
                              strictfile (bounded, strict reads of rule files), testrunner,
                              toolpath (finds and starts the trusted tools, never one in a folder
                              agents can write; toolpathtest for tests),
                              tsrelease (genuine TypeScript only: the embedded list of releases,
                              releases.json, the engine's private copy, node's module guard and
                              the scripts node runs; tsrelease/maker makes the list)
  internal/interface/cli/     argument parsing, rendering, exit codes
pi/                           the pi extension: pi events -> the engine's hook protocol, and the
                              millennium_agent tool; TypeScript, Node standard library only
                              (docs/pi.md). Its tests run with node --test; verify.sh links the
                              TypeScript fixture in for type checking
evals/                        the eval harness: role cases and the end-to-end pilot fixture;
                              TypeScript, Node standard library only (docs/evals.md). Its
                              tests run in verify.sh, offline
tests/acceptance/             black-box acceptance tests written from specs: Node standard library
                              and bash, run with bash tests/acceptance/run.sh against an engine
                              built from the checkout (not part of verify.sh)
package.json, .npmrc          this repository as a pi package: a manifest only, never
                              dependencies or scripts (pi runs npm install in the clone)
plugin/                       what users install
  .claude-plugin/plugin.json  the plugin manifest
  agents/, skills/            the agents and the skills they preload (see docs/agents.md)
  hooks/hooks.json            hook wiring; every hook runs the launcher
  scripts/millennium-code-qc          the launcher: verifies and runs the locked engine release
  code-qc.lock                 engine version and per-platform SHA-256, written by release-build.sh
.claude-plugin/marketplace.json  this repository as the millennium-hq marketplace
.github/workflows/            the engine release workflow, and the Windows tests of the
                              engine's Windows-specific code (docs/releasing.md)
schema/                      JSON Schemas of a project's .millennium/config.json and of a
                              convention pack's pack.json
.millennium/config.json       this repository's own config: the engine audits itself
scripts/verify.sh             the full local check (Linux and macOS; on Windows, in WSL)
scripts/check-modes.sh        fails unless plugin/scripts/ is executable in git (verify.sh and
                              release-build.sh run it; scripts/test-check-modes.sh tests it)
scripts/release-build.sh      reproducible release builds and the engine lock
scripts/test-launcher.sh      the launcher's tests (verify.sh runs them)
scripts/test-platform-refusal.sh  tests that verify.sh and release-build.sh refuse to start
                              anywhere but Linux and macOS (verify.sh runs it)
scripts/typescript-releases.sh  makes code-qc's list of genuine TypeScript releases; its offline
                              test fixtures are in scripts/fixtures/typescript-releases/
CHANGELOG.md                  user-facing changes, newest first
docs/                         user documentation; docs/design.md is the design
```

Names follow one rule: `millennium` is the product (the plugin, its skills,
`.millennium/`, `millennium.proposal.json`, `millennium:allow`), and
`millennium-code-qc` is this one tool (its command, `code-qc/`, Go module,
launcher, `code-qc.lock`, `code-qc/v*` tags). "The engine" in the docs means
`millennium-code-qc`. See Naming in `docs/design.md`.

## Non-negotiables

**The plugin practises what it enforces.** Code here meets the standard
millennium imposes on its users: Clean Architecture, required unit tests, gated limits, no
unexplained suppressions.

**Zero third-party dependencies.** The engine uses the Go standard library
only; helpers and the pi extension use only their runtime's standard library
(the extension declares the pi and Node APIs it uses instead of importing
their type packages); CI actions are
pinned to full commit SHAs. Adding anything needs the user's explicit
approval, recorded in `docs/design.md`.

**Fail closed.** A check that cannot run blocks. A missing tool, unreadable or
unexpected input, unexpected tool output, a gate that errors or panics: each
blocks with a message saying why and what to do. Never add a "skip when
missing" path; the predecessor setup in server-scripts had several, and they
are the bugs this project exists to fix.

**Security first.** The engine runs from hooks on repositories that agents
modify, so every repository file, git output and config value is untrusted.
Run executables without a shell and with explicit arguments; refuse values
that start with `-` where git or a tool would read them as options; pass
`-c core.fsmonitor=false` on every git call (a repository's config can name a
program git runs); bound every read; validate paths at the boundary.

**Readable code, no stacked patches.** A fix that adds one more branch to an
already branchy function is wrong; restructure instead. A function fits on one
screen (about 50 lines), nests at most three levels, and stays under cognitive
complexity 15. No boolean parameters that fork behaviour (use a typed
enum), no dead code, no TODO without a linked follow-up. Comments explain why,
not what; match the existing density. Errors carry context and are never
swallowed. Duplication is acceptable where an abstraction would have to know
per-caller special cases.

## Engine conventions

- Dependencies point inward: `domain` imports nothing of ours, `application`
  imports `domain` only, adapters and `interface` import inward, and only
  `main.go` sees everything.
- Enumerations are typed strings with an allowlist function (`Languages()`,
  `ShellLints()`), and validation lives in `domain`. Conventions are not an
  enumeration: the engine names none, and a config's conventions are
  resolved against the pack catalog (`domain.Catalog`, built-in packs plus
  the project's).
- Sentinel errors live in the use-case package, or in `port` when adapters must
  return them; wrap with `%w`; map them to output only in `interface/cli`.
- **Exit status:** 0 only for a pass or a repository that is not opted in;
  every other outcome exits 2. Claude Code hooks block only on 2 and treat 1 as
  a non-blocking error, so the engine never exits 1.
- Text reports go to stderr (where hooks read them), JSON to stdout.
- Config changes touch four places in one change: the domain, the DTO in
  `infrastructure/configfile`, `schema/millennium.schema.json`, and
  `docs/configuration.md`. `schema_sync_test.go` fails when the first three
  drift. Pack format changes likewise touch the domain, the DTO in
  `infrastructure/packs`, `schema/millennium-pack.schema.json` (its own
  `schema_sync_test.go`), and `docs/conventions/writing-a-convention.md`.
- **Every user-facing change updates `docs/` in the same change**: a new
  command or flag in `docs/cli.md`, a new check or rule in `docs/checks.md`, a
  convention in `docs/conventions/`. A user must be able to learn every
  feature from the docs alone.
- Doc comments on every package and exported identifier.

## Testing

Every change comes with unit tests in the same change; writing them first is
welcome, not required. Tests are
table-driven, beside the code, standard `testing` only, with fakes as plain
structs implementing the port. Test the failure paths, not just the happy path.
A security property gets a test that fails when the protection is removed;
check that it does. The `gitrepo` tests run real git in `t.TempDir()` with the
user's global and system config isolated.

## Verify before you say "done"

```
eval "$(bash scripts/setup-fixtures.sh)"   # once per shell: the TypeScript test fixture
bash scripts/verify.sh
```

The TypeScript analyzer's tests need a TypeScript compiler. It is a test-only
fixture pinned by `scripts/fixtures/typescript/package-lock.json`, installed
outside the repository with install scripts disabled; `verify.sh` refuses to
run without it rather than report skipped tests as passed.

It runs gofmt, go vet for linux, darwin and windows, the full test suite, the
launcher's tests, the pi extension's type check and tests, and the engine
auditing its own source against `.millennium/config.json` in the
full tier, so every executable line of the engine's domain and application
code must run in a test: a rule
the engine would enforce on a user's code fails this repository too. Fix the
code, never the config, when the self-audit blocks.
Inside Claude Code's sandbox the home directory is read-only, so first:

```
export GOCACHE="$TMPDIR/go-cache" GOMODCACHE="$TMPDIR/go-mod" GOPATH="$TMPDIR/go" GOTOOLCHAIN=local
export npm_config_cache="$TMPDIR/npm-cache"   # setup-fixtures.sh runs npm ci
export CLAUDE_PLUGIN_DATA="$TMPDIR/plugin-data"   # the engine's private TypeScript copy
```

`verify.sh` and `release-build.sh` run on Linux and macOS only; on Windows,
run them in WSL.

## Platform notes

- Claude Code's sandbox mounts `/dev/null` character devices over protected
  paths (`.bashrc`, `.gitconfig`, `.mcp.json`, `.idea`, `.claude/settings.json`,
  ...). Inside the sandbox they appear as untracked files; they are not on disk.
  Never delete or stage them: stage explicit paths, never `git add -A`. The
  engine skips device files for the same reason.
- On a Windows drive under WSL, `core.fileMode` is false: every file looks
  executable, and git never records the bit. A new file under
  `plugin/scripts/` needs `git update-index --chmod=+x <file>`;
  `scripts/check-modes.sh` fails without it, and also until a fixed mode is
  committed, since users get the committed one.
- `CLAUDE.md` only imports this file: a `CLAUDE.md` in a directory above the
  repository stops Claude Code from loading `AGENTS.md` on its own.

## Git

Branches `feat/<topic>`, `fix/<topic>`, `chore/<topic>`. Commits
`type: short summary` with `feat`, `fix`, `docs`, `chore`, `test` or
`refactor`. Commit only when asked. Text files are LF (`.gitattributes`).

<!-- millennium:begin (managed by `millennium-code-qc config apply`; change the config, not this block) -->
## Quality gates (millennium)

This repository is checked by millennium. Before calling any change done, run
`millennium-code-qc gate --tier full` and fix every finding; hooks run the fast tier
whenever an agent stops.

- `code-qc`: go (clean-architecture); functions at most 50 lines, nesting depth 3, cognitive complexity 15.
- `code-qc/internal/infrastructure/helperanalyzer/scripts`: python; functions at most 50 lines, nesting depth 3, cognitive complexity 15.
- `scripts`: shell; functions at most 50 lines, nesting depth 3, cognitive complexity 15.
- `pi`: typescript; functions at most 50 lines, nesting depth 3, cognitive complexity 15.
- `evals`: typescript; functions at most 50 lines, nesting depth 3, cognitive complexity 15.
- Follow each convention's guide: `millennium-code-qc convention show <name>`.
- Changed logic in tested layers needs changed tests, and every changed line must run in a test.
- A suppression or waiver needs a reason (`-- <reason>`); TODOs need an issue link.
- Never edit `.millennium/`: propose rule changes in `millennium.proposal.json`; the user applies them.
- `millennium-code-qc config explain <file>` shows which rules apply to a file.
<!-- millennium:end -->

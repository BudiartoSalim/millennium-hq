# Hooks run only trusted code: decisions

Spec: [hook-runs-only-trusted-code.md](hook-runs-only-trusted-code.md).

## User decisions

| id | decision |
|---|---|
| U-1 | T34 is fixed by running only genuine TypeScript: the engine lists the hashes of official releases and runs a private copy (option A, 2026-12-14). |
| U-2 | Scope of the pull request: T34, PATH-1, PATH-2, mypy and TM-P2, plus F2-1 and VER-1. TM2-7, TM2-11, TM-Q3, P1-3 and TM-Q7 stay for their own change (2026-12-14). |
| U-3 | mypy runs in the full tier only, and the fast tier's report says it was not run (2026-12-14). |
| U-4 | Tier `standard` (2026-12-14). The spec, SR-1 to SR-10, the Runtime additions and the work plan were presented with it, and the user raised no change. |
| U-5 | A Python found only in the repository's `.venv` blocks (T-12, 2026-12-14). |
| U-6 | asdf shims that obey repository files (T-15) are a documented limit, with a backlog follow-up (2026-12-16). |
| U-7 | Go's toolchain switch (T-16): the engine picks the toolchain with the trusted go, with agent-writable folders off `PATH` and checksum checks on, then runs go vet and go test from it with switching off ("pick, then pin", 2026-12-16). Rejected: always `GOTOOLCHAIN=local` (breaks projects that rely on switching), and leaving it to another change. |
| U-8 | A GOENV file `GOTOOLCHAIN` that picks a toolchain older than the trusted go blocks (T-21, 2026-12-17). |
| U-9 | A Go module cache outside the repository that sandboxed agents may write is a documented limit, with a follow-up (T-17, 2026-12-17). |
| U-10 | GOENV settings that choose programs and that newer Go adds are a documented limit (T-24, 2026-12-17). |
| U-11 | `typescript@4.0.8` is approved as a test-only fixture for the acceptance tests (the oldest listed release), installed by hand outside the repository with install scripts off and recorded in `docs/design.md` (2026-12-17). |

## Evidence

- **E-1, proofs on main (0e6359e, 2026-12-14).** Throwaway repositories,
  `gate --tier fast --proposal`, inside the sandbox; the Stop hook runs the
  same gates. Claude Code's documentation: "Command hooks and local MCP
  servers run outside the sandbox, with the same access you have"
  (https://code.claude.com/docs/en/sandboxing).
  - T34: a planted `node_modules/typescript` gave `helper ran planted code`
    and `tsc ran planted code: --showConfig -p .`.
  - PATH-1: a repository virtualenv on `PATH` with a planted `.pth` gave
    `pth ran in .../.venv/bin/python3`, and the gate printed
    `passed (gates: 7, changed files: 1)`. `python -I` does not stop it.
  - PATH-2: a planted `git` in the same folder gave `planted git ran`.
- **E-2, a private copy behaves the same.** TypeScript 6.0.3's `typescript.js`,
  `_tsc.js`, `tsc.js` and `lib*.d.ts` (111 files, 19 MB), run from another
  folder on `evals` and `pi`: `--noEmit` and `--showConfig` output identical,
  type errors included. `sha256sum` of all of them: 16 ms (warm cache, Linux
  file system; drvfs not measured).
- **E-3, the list is small.** npm registry, 2026-12-14: 37 stable 4.x, 24
  5.x, 2 6.x releases; the last of them 6.0.3 on 2026-04-16; 7.0.2 followed
  on 2026-07-08. The 5.x and 6.x releases carry registry signatures (4.x not
  checked).
- **E-4, running in place is not enough.** `_tsc.js` and `typescript.js` call
  `require("source-map-support")`, which Node looks up in the `node_modules`
  above the file, so a genuine compiler run from the repository can still
  load a planted module. `tsc.js` switches on Node's compile cache, which
  lives in the temporary directory.
- **E-5, Node's permission model is not a boundary.** Node 24.22.1,
  `--permission --allow-fs-read=<repo>`: a direct read outside, a write, a
  child process and a worker were blocked, but a symlink in the repository
  gave the secret and the network was open. Node's documentation: "This
  feature does not protect against malicious code"
  (https://nodejs.org/api/permissions.html).
- **E-6, mypy.** Plugins are "Python files that can be specified in a mypy
  config file" and "Mypy will try to import the plugins"
  (https://mypy.readthedocs.io/en/stable/extending_mypy.html). No option that
  turns them off alone was found; `--config-file=` ignores all config files
  (command_line.html), which would change the results.
- **E-7, threat model** (threat-modeler, 2026-12-14, at 0e6359e). Reproduced
  by the lead in throwaway folders: genuine TypeScript 6.0.3, called as the
  engine calls it, wrote `tsBuildInfoFile` outside the project and exited 0,
  with a source file's name, `a$(cmd).ts`, as text in it; with SR-6's flags
  nothing was written outside. A `go 1.99.9` line in `go.mod` made
  `go env GOCACHE` run a planted `go1.99.9` from `PATH`. By reading: the
  launcher looks its tools up with `command -v`, so through `PATH`. The other
  rows rest on the threat modeler's own runs.

- **E-8, Go's toolchain switch** (threat-modeler, 2026-12-17, go1.26.10 source and
  probes in throwaway folders). `GOTOOLCHAIN=auto` ran a planted
  `.venv/bin/go1.99.0`; a GOENV file with `GOPROXY=file://…` and `GOSUMDB=off`
  ran a planted toolchain; a planted unpacked toolchain in a module cache with
  its genuine `h1:` hash passed the online check and ran; `GOPROXY` with `,off`
  appended forced verification. P3 reproduced the GOROOT fix line: a missing
  GOROOT in the file gives "cannot find GOROOT directory" even with
  `GOROOT=`, and the default GOROOT on the same line works.

| # | threat | origin | severity | mitigation |
|---|---|---|---|---|
| T-1 | a planted `git` runs before any root is known, or from a `cwd` that hides the repository | pre-existing | high | SR-1 |
| T-2 | links, relative entries or letter case hide an agent-writable folder | pre-existing | high | SR-2 |
| T-3 | the toolchain line of `go.mod` runs a planted `go1.x` from `PATH` | pre-existing | high | SR-3 |
| T-4 | genuine `tsc` writes files wherever `tsconfig.json` says, with text an agent chooses | pre-existing | high | SR-6, AC-6 |
| T-5 | a forged build-info file hides type errors | pre-existing | medium | SR-6, AC-6 |
| T-6 | a genuine compiler loads other code (ETW module, `source-map-support`, `NODE_OPTIONS`, compile cache) | pre-existing | high | SR-4, SR-5 |
| T-7 | an editable install in an outside virtualenv runs the repository's `sitecustomize.py` | pre-existing | high | SR-7 |
| T-8 | the Go settings check runs the programs it looks for | introduced | medium | SR-8 |
| T-9 | the launcher trusts a planted `sha256sum` | pre-existing | high | SR-9 |
| T-10, T-11 | the private copy is damaged or replaced; special files hang the read | introduced | high, medium | SR-4 |
| T-12, T-14 | false blocks; private paths in findings | introduced | medium, low | AC-1, AC-4, AC-8, AC-11 |
| T-13 | a wrong hash enters the list | introduced | medium | SR-10 |
| T-15 | asdf shims obey repository files | pre-existing | high where used | documented limit (U-6) |
| T-16 | Go's toolchain switch runs a `go1.X` from the user's `PATH` in `go test`, or downloads one with checksums off as a GOENV file says (found by P3, 2026-12-16) | pre-existing | high | AC-16, SR-11 |
| T-16a | a single `file://` GOPROXY with GOSUMDB=off, GONOSUMDB or GOPRIVATE lets an unverified toolchain run during the pick | pre-existing | high | SR-11c |
| T-16b | a custom GOSUMDB key verifies an attacker's own checksums | pre-existing | high | SR-11c |
| T-16c | `GIT_HTTP_USER_AGENT` naming proxy.golang.org switches the check off | pre-existing | low | SR-11c |
| T-17 | GOMODCACHE or GOPATH in an agent-writable folder: a planted toolchain with a genuine `.ziphash` runs during the pick | introduced | high | SR-11b; outside the repository U-9 |
| T-18 | the pick's output is trusted: a GOROOT in the repository, relative, with newlines; `bin/go` a link into the repository | introduced | medium | SR-11d |
| T-19 | a GOENV file GOROOT reaches a toolchain found on PATH and chooses the `go.env` behind the pick's defaults | introduced | medium | SR-11a, SR-11e |
| T-20 | the pin with an inherited GOROOT runs another tree's tools | introduced | low | SR-11e |
| T-21 | a GOENV file GOTOOLCHAIN pins an old genuine release with known cgo code-execution bugs | pre-existing | medium | AC-16, SR-11e (U-8) |
| T-22 | pick and pin disagree across folders (several modules, go.work) | introduced | medium | SR-11a |
| T-23 | offline, or no verified copy: every Go gate blocks | pre-existing | medium | SR-11f |
| T-24 | a newer toolchain obeys GOENV settings AC-12 does not know | introduced | low | documented limit (U-10) |
| T-25 | Windows: PATHEXT picks `go1.X.bat`; the pin searches PATHEXT instead of `go.exe` | introduced | medium | SR-11d, SR-11e, SR-3 |

Found, pre-existing and outside the goal, to defer: `tsc` and cgo quote files
that links or includes reach outside the repository; a pipe named in
`tsconfig.json` hangs `tsc` until the hook times out; pi's `worktree.ts` finds
`git` on `PATH`.

## Rejected options

| option | why |
|---|---|
| B. An OS sandbox (`bwrap`, `sandbox-exec`) around these tools | Two OS policies, untested here; does not stop a planted compiler from faking a pass; breaks `node_modules` links that leave the repository. Not tried: the command that would have tried `bwrap` was refused in the session. |
| C. No TypeScript checks in the Stop hook | An agent could stop with type errors and broken layer rules. |
| Hash approval through `config apply` | The user approves every upgrade; the closed list makes it unnecessary. |
| A guard rule or sandbox write-deny on `node_modules`; lockfile integrity | See the backlog: a speed bump, no installs for agents, and an agent-writable lock. |
| Node's permission flags | E-5. |

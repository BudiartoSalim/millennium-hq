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
| U-12 | The 20 ms guard budget holds on drvfs too: the work every hook does before git is optimized with no state kept between runs; if 20 ms cannot be reached that way, back to the user with numbers. Stability first: no work repeated on every run may write to disk, to spare the SSD (2026-12-17). |
| U-13 | Node's compile cache may be kept in the engine's private place beside the TypeScript copy, instead of being off (amends SR-5; 2026-12-17). |
| U-14 | The guard allowing a write to the project's millennium config when the tool call's cwd is outside every repository (pre-existing, found by QA) is a follow-up, not part of this change (2026-12-17). |
| U-15 | After the threat-model pass showed that a compile-cache entry cannot be checked and a planted one runs code (TM-C1), Node's compile cache stays off; U-13 is withdrawn, and a Stop with several changed TypeScript projects may exceed the 300 ms budget by about 120 ms per further project (2026-12-17). The questions on honouring the user's opt-out and pruning old cache folders (answered: honour it, prune) are moot. |
| U-16 | No temporary fallback for the TypeScript copy, its scripts or tsc's build-info file: when neither private place can be used, the TypeScript checks block with a finding naming each place, why, and what to set (TM P1: hooks may inherit the sandbox's TMPDIR; amends AC-2; 2026-12-17). |
| U-17 | The guard budget on drvfs is about 20 ms plus about 0.75 ms per worktree record (F2 measured +21 ms with this repository's 25 records, +35 to 43 ms with 30 in a scratch repository); no cache; the docs state the per-record cost and suggest removing old worktrees (2026-12-17). |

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

## Decision log

Review panel on `0e6359e..6ae13c2` (round 1).

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| MR-1 | maintainability-reviewer | medium | run-wide toolchain checks sit in the goenv adapter and repeat once per module | fix | SR-11a amended: they run in the Go preflight, reported once per gate | F1 |
| MR-2 | maintainability-reviewer | low | the required Go toolchain pinner is set by an optional `With` builder | fix | a missing pinner should not compile | F1 |
| MR-3 | maintainability-reviewer | low | four copies of "drop environment variables by name", differing on Windows case | fix | the Windows case handling is security-relevant; one helper in toolpath | F2, F4 |
| MR-4 | maintainability-reviewer | low | several quoting helpers; GOENV-file values unbounded in block messages | fix | bounded messages | F1, F4 |
| SEC-1 | security-reviewer | low | a forged worktree record makes a system folder agent-writable and blocks every hook | fix | count a record only when its folder points back to it, as git does | F2 |
| QT-1 | qa-tester | low | a go1.X skipped in the repository is not named; "go online" offered under GOTOOLCHAIN=path | fix | AC-16 "says where it is" | F1 |
| QT-2 | qa-tester | low | a failing settings `go env` repeats its context and 13 names | fix | message quality | F1 |
| QT-3 | qa-tester | low | no usable place for the TypeScript copy: the message calls a folder a program and gives no fix | fix | "fix what the message names" | F3 |
| CR-1 | correctness-reviewer | medium | a go with a vendor or experiment suffix in GOVERSION blocks every Go check | fix | SR-11d amended to read versions as Go does | F1 |
| CR-2 | correctness-reviewer | low | a passing Stop hook never says mypy did not run | fix | AC-11 amended: the session-start context says it | F1 |
| CR-3 | correctness-reviewer | low | tsc's build-info folder does not check where the temporary directory lies | fix | AC-6 | F1 |
| CR-4 | correctness-reviewer | low | with a repository virtualenv active, the helper parses with an older system Python | fix | docs: the helper's Python must be as new as the project's syntax | F4 |
| PERF-1 | performance-reviewer | medium | every hook on drvfs pays about 2.6 ms per worktree before git (guard 30 -> 113 ms here) | fix | U-12 | F2 |
| PERF-2 | performance-reviewer | medium | Stop cost grows about 120 ms per changed TypeScript project | fix | U-13: compile cache in the private place | F3 |
| PERF-3 | performance-reviewer | medium | every hook follows every PATH entry; Windows entries on WSL cost ms each | fix | U-12 | F2 |
| PERF-4 | performance-reviewer | low | the spec's drvfs figure (0.3 s) is low; measured about 0.5 s | fix | Constraints corrected | spec |
| QA-O1 | qa-tester | observation | the guard allows writing the project's millennium config when cwd is outside every repository | defer | pre-existing; U-14; backlog follow-up | - |
| QA-O2 | qa-tester | observation | an empty `MILLENNIUM_CODE_QC` is treated as unset | fix | docs: say so | F4 |
| QA-O3 | qa-tester | observation | GOENV `CC=gcc ` (trailing space) and `GOAUTH=off` block as non-default | reject | AC-12 blocks any value other than the default; the message gives the fix | - |
| QA-O4 | qa-tester | observation | "sets CC, which choose" grammar | fix | message quality | F1 |

Threat-model pass for fix round 1 (compile cache, worktree records, speed-ups; 2026-12-17):

| threat | origin | mitigation |
|---|---|---|
| TM-C1 a forged compile-cache entry runs code (proved on Node 24.22.1: genuine source on disk, forged entry ran) | would be introduced by U-13 | U-15: cache stays off |
| TM-C2..C5 cache placement, permissions, per-run writes, stale entries | would be introduced by U-13 | U-15 |
| TM-W1 a forged worktree record or commondir names a system folder and every hook blocks (SEC-1) | introduced | SR-17, SR-18, SR-20 |
| TM-W2 the back-pointer check lets an agent drop a worktree it can write outside every counted folder | introduced by SR-17 | containment rule in SR-17; only with --add-dir or pi; documented limit |
| TM-W3 "skip folders the user cannot write" is bypassed by chmod | rejected option | not used |
| TM-P1 a faster check answers differently from the old one | introduced | SR-19 |
| TM-P2 decisions kept after a folder is refused | introduced if memoised | SR-19 |
| P1 the temporary fallback may lie in the sandbox's TMPDIR | introduced by P2 | U-16, SR-12 |
| P3 a bind mount of a repository subfolder defeats the trail check | pre-existing | documented limit |
| P4 --add-dir folders and the sandbox TMPDIR are not counted as agent-writable | pre-existing | follow-up |

Round-1 dispositions changed by U-15 and U-16: PERF-2 is accepted (U-15), not fixed; QT-3 becomes the U-16 finding.

Fix round 1, integration of F3 (3b6bd33; 2026-12-18):

- tsc's build-info file is kept per project folder in the private place and reused; a project folder unchanged for 30 days is removed only when another project's folder is made, so ordinary runs write nothing beyond what tsc writes (U-12).
- When tsc fails without an issue, the engine deletes the build-info file and runs tsc once more: TypeScript 4 stops for good at a build-info file it cannot parse.
- The finding for no usable private place is reported once per gate that needs TypeScript, not once per run; accepted for AC-2 as written.
- tsrelease cuts toolpath's ", so it may not be the program it claims to be" from a refused folder's reason by matching its text; for the round-2 maintainability review.
- SR-4's "replaced by a fresh temporary one" is amended to U-16's rule; AGENTS.md's sandbox exports gain CLAUDE_PLUGIN_DATA, without which the self-audit blocks in the sandbox (the home directory is read-only there).
- The acceptance test "without either, the copy is in a fresh owner-only temporary folder" encodes the removed fallback; qa-tester rewrites it to U-16.

Fix round 1, integration of F4 (b0f9669) and the U-16 acceptance tests (05836ab; 2026-12-18):

- F4 measured the guard (median of 21, sandboxed) against U-17 (20 ms plus 0.75 ms per record over 0e6359e): this repository on drvfs, 27 records under `.claude/worktrees`, +27.5 ms (limit 40.25); a drvfs repository with 30 records under `.claude/worktrees`, +37 ms (limit 42.5); 29 worktrees outside the main checkout on drvfs, +83 ms (limit 41.75; +50 already before F4), over: each such worktree needs one bounded read of its `.git`, about 1.2 ms on drvfs. ext4: +1.2 ms. Brought to the user.
- LF-1 (lead, low): F3's tsrelease.folderReason cuts toolpath's ", so it may not be the program it claims to be" by its text, and F4 appends "; <folder> counts because <origin>" after it, so for a private place refused through a folder that a worktree record names the suffix stays and the message calls a folder a program. For the round-2 fix (toolpath to expose the refusal so tsrelease need not parse its text).
- The U-16 acceptance tests: 10 new (five ways neither place can be used, each through the gate and the Stop hook); full suite 439/439 at 6e2a951 plus the tests.
- U-18 (user, 2026-12-18): on drvfs, worktrees outside the main checkout may cost more per record than U-17's 0.75 ms (F4: about 1.2 ms more each); accepted and documented, no cache.

Integrated state da7cd7a: gate `--base 0e6359e --tier full` passed (167 files); acceptance 439/439.

Round 2 (fix diff 4cf8640..da7cd7a; panel: security, correctness, maintainability, performance; head and status unchanged after the panel):

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| SEC-1r2 | security-reviewer | high | tsc's build-info file now lasts between runs; with `assumeChangesOnlyAffectDirectDependencies` in tsconfig a type error in an indirect importer is never reported | fix (U-19) | AC-4, AC-6, SR-12a | F5 |
| SEC-2r2 | security-reviewer | low | an agent that can write a linked worktree outside every counted folder stops it counting by deleting or repointing its `.git` | fix: documented limit | TM-W2 accepted it; docs/hooks.md and docs/checks.md do not say so | - |
| SEC-3r2 | security-reviewer | low, pre-existing | a forged gitfile or `commondir` naming a real git checkout (nvm, Homebrew) makes it count; no origin in the message | defer | pre-existing denial of service, not reachable more than at the base; follow-up | - |
| SEC-4r2 | security-reviewer | medium, pre-existing | the records directory is opened with a blocking `os.Open` after an Lstat; a pipe swapped in hangs every hook | fix (U-20) | SR-1, SR-20a | F6 |
| CR-4r2 | correctness-reviewer | medium | a record naming `/proc/self/root/<sys>` still makes `<sys>` count: the walker's refusal of per-process paths is read as "cannot be told" | fix (U-20) | SR-17, SR-20 | F6: the reviewer's TestAForgedRecordThroughProcSelfRootMakesNoFolderCount |
| MR-5 | maintainability-reviewer | medium | tsrelease cuts toolpath's error text; with a record's origin appended the cut fails and the message calls a folder a program (= LF-1) | fix | QT-3, AC-2 | - |
| MR-6 | maintainability-reviewer | low | record origin and refused folder shown raw and unbounded | fix | MR-4's rule | - |
| MR-7 | maintainability-reviewer | low | eachInParallel copied into gitrepo and toolpath | fix | one bound for both walkers | - |
| MR-8 | maintainability-reviewer | low | a second gitfile parser with different rules from gitDirOf | fix | one reader of the gitfile format | - |
| MR-9 | maintainability-reviewer | low | QuoteUntrusted in the Go file; GoPickUnreadable relies on a comment for escaping | fix | MR-4's rule, enforced by types | - |
| PERF-1r2 | performance-reviewer | low | on drvfs a worktree outside the main checkout costs about 2 ms per hook, twice one inside | accept | U-18; docs say so | - |

User decisions on the two design notes (2026-12-18):

- U-19: tsc keeps no build-info state between runs. A spike decides whether every listed release (4.0.8 to 6.0.3) runs with no build-info file (`--incremental false`, and `--composite false` where tsconfig sets composite); if not, a fresh file in the private place per run, removed after. Rejected: keeping the per-project file with `--assumeChangesOnlyAffectDirectDependencies false` (the verdict would still rest on stored state). SEC-1r2: fix (SR-12a).
- U-20: CR-4r2 and SEC-4r2 are fixed, with a rule by construction (SR-20a: one opener for every agent-writable path read before a hook decides, and a test that forbids any other), and a security-researcher variant hunt for other blocking or link-following reads before a hook decides. CR-4r2, SEC-4r2: fix (SR-20, SR-20a).

The security reviewer reports that one of its own scratch `tsc` runs, without `"types": []`, read type declarations from a folder outside this project; reported to the user.

Variant hunt (security-researcher, at 807a37d; read-only; verdict approved: nothing introduced). Its ids are prefixed H-:

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| H-1 | security-researcher | high, pre-existing | git, go vet, gofmt, tsc, bash and shellcheck run with no deadline; a FIFO `.gitignore`, `.gitattributes` or `.go` file hangs Stop until Claude Code gives up, and the agent stops unchecked (proven) | fix (U-21) | fail closed; SR-22 | F7 |
| H-2 | security-researcher | medium, pre-existing | a FIFO in `.git` (HEAD, commondir, config, packed-refs, a record's HEAD) hangs git's first call in every hook, the guard included | fix (U-21) | SR-22, with a short deadline for the guard's git calls | F7 |
| H-3 | security-researcher | medium, pre-existing | shellcheck's `--external-sources` follows `# shellcheck source=/dev/zero` and eats memory (4 GB in 3.6 s) | defer (U-23) | needs a design choice on sourcing; next PR | - |
| H-4 | security-researcher | medium, pre-existing | goanalyzer checks go.mod with Lstat then opens it plainly; readGoSource does Stat then os.Open | fix (U-23) | SR-20a | F7 |
| H-5 | security-researcher | low, pre-existing | testrunner reads go.mod and the lcov report with os.ReadFile | fix (U-23) | SR-20a | F7 |
| H-6 | security-researcher | high, pre-existing | the root is git's `--show-toplevel` unchecked: `core.worktree` points the gates at a clean copy (proven with GIT_WORK_TREE), or at a system folder | fix (U-22) | SR-23 | F7 |
| H-7 | security-researcher | low, pre-existing | packs.ReadDir lists every entry before its limit and follows a conventions link | fix (U-23) | SR-20a | F7 |

Not examined by the hunt, kept for the summary: a FIFO under a real `.git` (the guard refuses shell commands naming `.git`), `core.worktree` written to a repository config (auto mode), whether hook processes have a controlling terminal (`/dev/tty`), procfs mounted elsewhere (WSL's `/mnt/wslg/distro`), an event cwd spelled through `/proc/self/root`.

User decisions on the hunt (2026-12-18):

- U-21: deadlines on every program the engine starts (H-1, H-2) go in this change.
- U-22: the repository root git reports is checked against the folder the engine found (H-6) in this change.
- U-23: the check-then-open readers (H-4, H-5, H-7) move to the one opener in this change, and SR-20a's test covers their packages; shellcheck's external sources (H-3) go to the next change.

Fix round 2, integration (eed14c7 F5, a7ee3a7 F6; 2026-12-18):

- F5's spike: with no build-info file, a composite project fails on both 4.0.8 and 6.0.3 (TS6379 with composite on, and a build-info file is still written outside the repository; with `--composite false`, TS5069 for a valid declarationMap and TS6307 lost). So tsc gets a fresh build-info folder per run in the private place, removed after; a failed removal blocks. Stop with one TypeScript change on ext4: base 961 ms, after 1077 ms (+116, within +300). The F3 notes above on the per-project file and the TypeScript 4 retry no longer hold.
- F6: one opener (strictfile.open, ReadDir) for files and folders; per-process paths never count; one gitfile reader; WritableError exported; the opener allowlist is empty. Not done, outside its paths: quoting the refused folder in WritableError (MR-6), which changes text tests in goenv, buildtools and tsrelease check; to F7.
- Round-2 dispositions closed: SEC-1r2 (F5), CR-4r2, SEC-4r2, MR-5, MR-7, MR-8 (F6), MR-9 (F5), SEC-2r2 (docs), MR-6 (partly F6, rest F7).

Integrated state 1c2405a: gate `--base 0e6359e --tier full` passed (177 files); acceptance 439/439.

Threat-model pass on SR-22 and SR-23 (threat-modeler, at 1c2405a; 2026-12-18):

| threat | origin | mitigation | residual |
|---|---|---|---|
| T1 a grandchild keeps the pipe open after the kill; Wait never returns; the harness timeout fires | pre-existing | SR-22c, SR-22a watchdog | Windows (U-24, next change); test-suite daemons that call setsid |
| T2 a deadline kill read as an answer (exit -1, Windows exit 1, stderr matching); a killed mypy passes today | worsened | SR-22b | none if one runner decides |
| T3 the total outruns the harness while no program hits its cap | introduced | SR-22a, SR-22d | time spent before main (launcher) is covered by a fixed margin |
| T4 every Stop blocks at the budget with no escalation | introduced | SR-22f | three slow rounds before escalation |
| T5 an honest slow run times out (monorepo, drvfs, cold caches) | introduced | SR-22a values; docs give the way out | the user runs `gate` from a terminal |
| T6 the guard locks the session while git hangs | introduced (fail closed by design) | SR-22g names the special file and the fix | the user acts by hand |
| T7 pi settles on an engine exit 2 at Stop | pre-existing | next change (U-27) | open until then |
| T8 children outlive the engine | introduced by process groups | SR-22c | SIGKILL of the engine on macOS and under pi |
| T9 signalling a reused process-group id | introduced | SR-22c | - |
| T10 memory runs out before a deadline (`.go` or `tsconfig.json` linked to `/dev/zero`) | pre-existing | next change, with H-3 | open |
| T11 `core.worktree` or `GIT_WORK_TREE` moves the gates, the guard's protected paths or `gate --tier full` | pre-existing, high | SR-23 to SR-23e | - |
| T12 SR-23's first "or CLAUDE_PROJECT_DIR" clause accepts a moved root | introduced by the spec text | SR-23 as amended, SR-23b | - |
| T13 SR-23 blocks a repository not opted in | introduced | SR-23c | - |
| T14 SR-23 blocks legitimate setups (vcsh, GIT_DIR from a git hook, core.worktree naming a subfolder or the parent) | introduced | SR-23f lists what passes; U-26 blocks the rest with a message | documented limit |
| T15 identity satisfied, the path retargeted later | introduced | SR-23d: the walked folder is the root | under pi the agent can rename the project folder |
| T16 identity unreliable (file index 0, FAT, some SMB) | introduced | SR-23g | low |
| T17 a nested repository at the working directory moves Stop and turns the guard off (proven: Stop passed from `nested/` while the project failed) | pre-existing, high | SR-24 (U-25) | - |
| T18 a user's GIT_DIR, GIT_CEILING_DIRECTORIES or a mount boundary makes git say "not a repository", so hooks pass | pre-existing, medium | SR-23h | - |

Other pre-existing items from the pass, for the next change: unbounded `bytes.Buffer` output in buildtools, shelltools and testrunner (with H-3); memory caps for children (T10).

User decisions on the pass (2026-12-18):

- U-24: the core of SR-22 in this change (one starter; process groups and wait delay on Linux and macOS, wait delay only on Windows; a timeout never an answer; hook budgets 20 s, 540 s, 100 s with a watchdog; Stop attempts counted at the start; the message); Windows job objects, the list of what did not run, and pi in the next change.
- U-25: the nested-repository bypass (T17) is fixed in this change (SR-24).
- U-26: GIT_DIR or GIT_WORK_TREE set by the user blocks in an opted-in repository, with a message.
- U-27: pi's settle on an engine failure (SR-22h, Q3) is the next change's.

F7 integration notes (merged 2d9ed81; scope and gate `--base bb6c8cd --tier full` passed, 50 files; engineer's acceptance run 439/439):
- New package `infrastructure/starter`; `toolpath.Tools.Program` returns a `*starter.Cmd`. The static test's allowlist holds two entries, `gitrepo/repository.go` and `toolpath/tools.go`'s `Tools.Command`, both with the reason "F9 moves gitCall to the starter"; the test fails while an entry is unused, so F9 must remove both.
- The analyzer helpers run with Limit 0: their context bounds them, and every request is limited to min(60 s, what is left of the context). Accepted: SR-22a's per-program cap is for programs that run once; a helper serves a whole run.
- A program's leader exiting normally kills what is left of its group (no child outlives the run): accepted, in line with SR-22c.
- The SR-22g probe gets the program's folder, arguments and the adapter's root; the gate adapters do not know the changed paths. F9 passes git's changed paths where it has them.
- `testrunner/TestReportsAreNeverReadThroughAFIFOOrALink` fails under `-race` only ("took 1.01s, want within a second"), at bb6c8cd too: pre-existing timing margin, not in verify.sh; follow-up.
- To F9: gitCall through `Tools.Program`, delete `Tools.Command`, linked worktrees' git-dir files in `Inputs.Paths`; add `./internal/infrastructure/starter/...` to the Windows workflow; AGENTS.md layout line; CHANGELOG line "the git calls of the hooks, and the hooks' own time budgets, follow" replaced.

F8 round 1 (not merged; returned for round 2):
- SR-24 replaced the working directory's repository with the project's when they differ, which drops an opted-in independent repository's gates when the session starts in a parent repository that is not opted in. SR-24 says "as well as": round 2 checks both (Stop) and guards when either is opted in.
- Accepted: with CLAUDE_PROJECT_DIR=P, a nested N whose core.worktree is P is answered by checking P, not refused as moved; a dependency error during Stop is a block answer counted toward escalation (was exit 2, which never escalated and which pi settles); a submodule is recognised by a common directory under `<project common>/modules` (residual: an agent that could write there could pass a repository as a submodule; `.git` is guarded); the root is the folder the engine walked (backslash form on Windows, untested here); a moved repository's config only in its working tree means not opted in.
- To F9: the watchdog's Stop answer uses the attempt number from `StopAttempts.Start`.
- Watch: `gitrepo/worktreecount_linux_test.go` (TestAForgedRecord*, TestACommondirThroughProcSelf*, TestAWorktreeThatPointsBackCounts) failed twice for F8 while other sandboxed commands ran, with /tmp counted as agent-writable; not reproduced in 12 runs.

F8 round 2 merged (614b7dd; scope and gate `--base 2d9ed81 --tier full` passed, 48 files): Stop checks the project's repository and an opted-in nested one; the guard applies when either is opted in. QA's SR-23/SR-24 acceptance tests: 24/24 (one guard message fixed to name "session without them", SR-23e). The worktreecount flake's cause: the tests need no `.git` entry above the temporary folder, and the sandbox left a `/tmp/.git` placeholder (`d---------`); the tests now name it when they stop.

F9 (merged 135574e; scope passed, gate `--base d0f7841 --tier full` passed, 28 files):
- Accepted: program contexts end 5 s before the hook budget and the watchdog fires at the budget (spec SR-22a amended, c199679); a hook whose context reached its deadline gives the out-of-budget answer whatever its work returned; "budget" is the hook message's word; `KillAll` returns what it killed; unwired events get 20 s.
- Residual: the budget starts once the event is read, so a harness that never closes stdin is not covered (documented in docs/hooks.md; Claude Code and pi close it).
- Round 2: the slow acceptance case with a FIFO `svc/b.go` failed because no program was given that file; SR-22g amended (c199679) to look through the folders a package-loading tool loads, on a timeout only, bounded; `starter.Inputs.Trees`. The case then passed (535 s).
- Environment: a `/tmp/.git` placeholder left by two hung shells of the round-2 hunt (stopped by the user) failed 30 gitrepo tests until the user removed it (2026-12-21). `verify.sh`'s self-audit then blocked only on `deps/registry-failed` (api.osv.dev unreachable from the sandbox); every other step passed.

Integrated state 135574e: gate `--base 0e6359e --tier full` passed (241 files); acceptance 468 pass, 0 fail, 4 skipped (the slow file).

Round-3 panel on 0e6359e..135574e (focus da7cd7a..135574e; 2026-12-22). Head and status unchanged after the panel. Acceptance: 468 pass, 0 fail; slow file 4/4 (QA). Performance: approved.

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| CR-1 | correctness | medium | a repository whose git directory is under `<project common>/modules` passes as a submodule and moves Stop and the guard off the project (`git init --separate-git-dir`) | fix (U-28) | the project-anchor component drew medium+ fix findings in two consecutive rounds; the user chose to anchor on the project always | review_nestedforged_test.go (reviewer's) |
| SEC-1 | security | medium | SR-24 decides "inside the project" by path text: a case-variant cwd on a case-insensitive drive escapes the anchor | fix (U-28) | no path-text comparison decides which repositories are checked | - (traced) |
| SEC-2 | security | high (pre-existing) | cwd outside the project: Stop passes and the guard allows writes to the project's rules folder (proven at base and head) | fix (U-28) | high pre-existing; the user chose to fix it in this change | reviewer's t2.mjs/t3.mjs |
| QT-5 | qa | low | a relative CLAUDE_PROJECT_DIR is ignored silently | fix (U-28) | same component | - |
| MR-2 | maintainability | low | the SR-24 combining rule lives in interface/cli | fix (U-28) | same component | - |
| CR-2 | correctness | medium | outside any repository a Stop blocks forever when the counter cannot be written; every passing Stop writes the counter | fix (count only where an anchor is found; U-29) | introduced; U-12 | review_stopoutside_test.go (reviewer's) |
| PERF-1 | performance | low | every passing Stop writes and removes the counter, against U-12 | fix (U-29) | a Stop writes its count only after 10 s | - |
| QT-1 | qa | medium | a `git version` timeout is read as "older git"; the message names a rev-parse that never ran, "within 0s" | fix | SR-22b, SR-22g | - |
| MR-1 | maintainability | medium | docs/design.md still says git's answer is added to the refused folders; SR-23/SR-24 missing | fix | AGENTS.md: design changes in the same change | - |
| QT-2 | qa | low | the watchdog's Stop answer is exit 2 when the attempt was not counted; open the counter with the non-waiting opener | fix | SR-22a "one blocking answer"; pi settles on exit 2 | - |
| QT-3 | qa | low | GIT_DIR naming a bare repository blocks with git's error only | fix | SR-23e, U-26 | - |
| CR-3 | correctness | low | SR-23's nested core.worktree test text says "blocks"; the code checks the project | fix (spec text) | the behaviour follows SR-24 | anchor_test.go |
| CR-4 | correctness | low | tsc run-* build-info folders left behind when the engine is killed | fix (remove run-* folders older than the longest budget when a new one is made) | bounded disk use | - |
| CR-5 | correctness | low | a git status timeout does not name a FIFO .gitignore deep in the tree | fix (tree probe for calls that walk the tree) | SR-22g | - |
| MR-3 | maintainability | low | two lists of git's files; the starter probes git files for every program | fix | one list in gitrepo; callers name what their tool reads | - |
| MR-4 | maintainability | low | a Go pick message built inline; a bare 200 | fix | - | - |
| MR-5 | maintainability | low | strictfile's package doc says never through a link; ReadFollowed follows | fix | - | - |
| QT-4 | qa | low | a hard link in a trusted PATH folder to a file in the repository is trusted | defer, documented limit | refusing nlink > 1 would refuse git's own hard-linked programs; follow-up | - |
| QA-obs | qa | - | a grandchild that calls setsid outlives the group kill; SIGHUP ends the engine with no answer | fix: document setsid (T1 residual); treat SIGHUP as SIGTERM | SR-22c | - |
| QA-gap | qa | - | no acceptance tests for config.worktree with extensions.worktreeConfig, a relative core.worktree, SR-23f's link cases | fix (QA adds them) | SR-23, SR-23f | - |

User decisions on the round-3 triage (2026-12-22):

- U-28: "Project always": when CLAUDE_PROJECT_DIR names a repository, Stop and the guard always check it, wherever the agent works; the working directory's repository is checked as well when it is another one and opted in; a linked worktree of the project (same common git directory, by file identity) is checked in the project's place. No path-text or submodule test decides it; a relative CLAUDE_PROJECT_DIR blocks. Closes CR-1, SEC-1, SEC-2, QT-5 by construction. Options rejected: patching the "inside the project" design (more special cases in a component with three rounds of findings); fixing only the outside case and documenting the rest.
- U-29: "Count after 10 s": a Stop writes its attempt count only once it has run 10 s (or blocks); a passing Stop under 10 s writes nothing, so U-12 holds in normal use. Residual: a Stop killed or crashing within its first 10 s is not counted. Options rejected: accepting a write on every Stop; counting at the end (drops SR-22f).

Threat-model pass on U-28 and U-29 (threat-modeler, at dfb98cb; 2026-12-22). T1's git behaviour (a gitfile with a forged `commondir` is accepted without the record's back link) is traced from how git works, not run: the guard refused the scratch scripts and the modeler did not work around it; SR-24c's unit test proves it.

| threat | origin | mitigation | residual |
|---|---|---|---|
| T1 a forged linked worktree (gitfile plus `commondir` naming the project's `.git`) replaces the project | introduced by U-28's text | SR-24c, SR-24d | - |
| T2 a real worktree, or a rewritten record, replaces the project (moving into another agent's clean worktree; `git worktree add` at a commit before opt-in) | introduced | SR-24c: Stop never substitutes; SubagentStop only under the record and opt-in conditions | T2b: an isolated subagent that rewrites its own record is checked there on SubagentStop; the lead's Stop, which always checks the project, catches changes in it |
| T3 a session started in a subfolder: `git init` there makes the new repository the project | pre-existing, high (T17 class) | SR-24b (U-31) | - |
| T4 the project's `.git` renamed or removed, so hooks see no repository | pre-existing | SR-24b (U-31) | - |
| T5 CLAUDE_PROJECT_DIR missing, not a folder, relative, with `..`, MSYS forms | introduced (the new trust root) | SR-24a | without a sandbox (pi, native Windows) an agent that can rename the session folder chooses the project: documented |
| T6 the CLI re-anchored on the project | introduced if the anchor stays shared | SR-24e | - |
| T7 a project whose gates cannot pass blocks every Stop, in any folder | worsened | SR-24f message and escalation (U-32) | accepted by the user |
| T8 an unreadable project config denies every write in every folder | worsened | SR-24f names the file | the user fixes it |
| T9 setups SR-23 blocks (core.worktree naming a subfolder, vcsh) now block from every folder | worsened | documented limit; SR-24f message | - |
| T10 the 10 s timer races the pass path (a count left after a pass; a Stop counted twice) | introduced | SR-22f1 | - |
| T11 a pass under 10 s leaves an earlier count | introduced if "writes nothing" is read literally | SR-22f2 | - |
| T12 a deterministic crash under 10 s is never counted and blocks forever | introduced (U-29's residual) | SR-22f5 | a crash outside the recovered path |
| T13 a FIFO or hanging counter | pre-existing (QT-2), moved by U-29 | SR-22f3, SR-22f4 | - |
| T14 a counter failure blocks a Stop that is not opted in | introduced unless kept | SR-22f6 | - |
| T15 the agent kills the Stop hook early | pre-existing | - | the harness treats a killed hook as non-blocking (Claude Code) or settles (pi): follow-up with U-27 |
| T16 the timer writes where the agent chooses | none found | - | pi and native Windows: same-user writes to the state folder |

Follow-ups from the pass: rules follow the checked-out commit (a worktree or checkout at a commit with a laxer committed config is checked against it; warn when HEAD's config is laxer than the default branch's); a subagent that leaves its worktree with `cd` is not checked there (record the start folder at SubagentStart, a write against U-12, or use a path the harness gives); pi passes each process's session folder as the project folder (SR-24g, with U-27); a state folder on a hung network file system can keep the engine from exiting after the watchdog's answer.

User decisions on the pass (2026-12-22):

- U-30: "Strict swap": Stop never substitutes a worktree for the project; SubagentStop does only when the project's own record for it points back and the worktree is opted in at its HEAD; otherwise both are checked (SR-24c, SR-24d). Rejected: never swapping (a subagent in its own worktree blocked by unrelated work in the main checkout).
- U-31: T3 and T4 fixed in this change (SR-24b). Rejected: a follow-up.
- U-32: the trade-off of "project always" is accepted: failing work in the project blocks Stops elsewhere in the session, up to the escalation, with SR-24f's message and no switch an agent can reach. Rejected: rethinking the design first.
- Decided by the lead, within U-28: SR-24e (the CLI acts on its own folder only); SR-24g (pi) is the next change's, with U-27.

Round-3 fixes, integration notes (2026-12-22):

- G2 (start dfb98cb, merged dc04b0a): MR-3, MR-4, MR-5, CR-4 and the setsid residual. Scope and the full gate passed (12 files). MR-3 moved the naming of git's ignore files out of the starter, which left SR-22g's slow FIFO `.gitignore`/`.gitattributes` cases failing until gitrepo named them; routed to G1, which did. CR-4's failed removal of a stale folder is not reported until the place passes 256 entries (then tool-failed); accepted: a non-blocking notice would need a channel through port and cli, a follow-up if wanted. Observation: under `-race` only, the domain timing test TestGuardShellGitWordsAreReadOnce misses its 2 s bound (6-7 s); verify.sh does not run `-race`, and the guard code is unchanged here.
- G1 (start 39fb729, merged 43c93ee): SR-24 to SR-24f, SR-22f to SR-22f6, QT-1, QT-3, CR-5, MR-1, MR-2, gitrepo's half of MR-3, SIGHUP. Scope passed apart from `code-qc/main_state_test.go`, outside the package: accepted, since it only changes what one test expects (an opted-in Stop whose counter cannot be written now answers a JSON block, exit 0, uncounted, as at the budget: SR-22f4, SR-22f6). Full gate passed (53 files); the integrated gate from the base passed (262 files). The engineer killed processes once by pattern (`pkill -f "sleep 600"`, own user), against the rule to stop only programs it started; nothing else was running; reported to the user.
- G1's reading of SR-24b: a session started inside a linked worktree under the main checkout gets the opted-in main checkout as an enclosing repository, so its Stops and guard check the main checkout too. That follows SR-24b (T3) and is kept; the normal subagent case, where the project is the main checkout, is SR-24c's.
- QA's four "from a linked worktree only the worktree is checked" tests sent a main-agent Stop and expected the swap (U-28's first text); wrong against SR-24c; returned to QA. G1's run: QA's files 62/66, full suite 501 pass, 4 fail (those), slow not run.
- Measurements (G1, against 39fb729): Stop from a worktree 76 -> 145 ms and from an outside folder 10 -> 76 ms (the project's run, U-28; within the Stop budget); guard on drvfs from a worktree 74 -> 108 ms (two guards, SR-24d). The drvfs guard against the base (U-17) is for the performance re-review to measure.

Round-4 review of the round-3 fixes (dfb98cb..76dc9fd; 2026-12-22). Panel: security (changes requested), correctness (approved), maintainability (approved), performance (changes requested). HEAD and status matched the recorded values after the panel; two new untracked entries under `code-qc/` were sandbox placeholders (character devices) from a command run there. Previous findings confirmed fixed: SEC-1, SEC-2, CR-1, CR-2, CR-4, QT-1, QT-2, QT-3, QT-5, MR-1 to MR-5, PERF-1; CR-5 only in part (round 4's CR-3).

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| SEC-1 (r4) | security | high | the SubagentStop swap takes a folder whose `.git` is a hard link or symlink to a real worktree's `.git` (`cp -al`), skipping the project | fix | U-33: no swap at all | SR-24c tests |
| SEC-3 (r4) / T2a | security | low | a subagent that moves into another agent's real opted-in worktree is checked only there | fix | U-33 | SR-24c tests |
| PERF-2 | performance | medium | every hook from a worktree scans the project's worktree records one by one; drvfs pre-git +68 ms over base against 55 ms | fix | U-33 removes the scan | re-measure |
| SEC-2 (r4) = CR-1 (r4) | security, correctness | medium | `git init` in the session folder plus the project's `.git` renamed escapes: the missing-`.git` walk stops at the first `.git` | fix | U-31, U-34 | the reviewer's main_review_test.go case, rewritten |
| SEC-4 (r4) = CR-2 (r4) | security, correctness | medium | on pi (no CLAUDE_PROJECT_DIR) T3 and T4 stay open | fix | U-34: the walk runs from the hook's cwd | SR-24b tests without the variable |
| CR-3 (r4) | correctness | low | the timeout probe of a git tree walk skips folders git walks (`testdata/`, `.github/`, `_x/`, unignored `node_modules/`) | fix | SR-22g, CR-5 | the reviewer's treeprobe_skipped cases, rewritten |
| CR-4 (r4) | correctness | low | a panic outside check.Stop (finding the session, deciding, answering) is not recovered | fix | SR-22f5 | a panicking session lookup escalates |
| CR-5 (r4) = MR-9 | correctness, maintainability | low | an uncounted Stop always gets the state-folder advice, also when the budget ran out; checks.md says the message names the folder | fix | wrong advice to agents | message per cause |
| MR-6 | maintainability | low | `kept` and `optedIn` are one predicate twice | fix | duplication added here | - |
| MR-7 | maintainability | low | `gitrepo.Open`'s doc says git's answer adds refused folders, against SR-23d | fix | stale doc | - |
| MR-8 | maintainability | low | "only the user can fix this" worded four ways; `domain.UserOnlyFix` not reused | fix | agents act on the words | - |
| MR-10 | maintainability | low | the project guard's deny names the project twice and doubles the `millennium-code-qc:` prefix; the test's fake reason hides it | fix | message quality | test with a real reason |
| SEC-1 limit (r4) | security | - | case-insensitive behaviour is proven with fake identities only; no macOS CI | defer | no macOS runner here; on the summary's checklist | - |

Component rule: the repository-anchoring component drew medium or higher findings in consecutive fix rounds, and this was past three fix rounds; brought to the user with options before round 4.

- U-33: "Never swap": Stop and SubagentStop always check the project, and the working directory's own opted-in repository as well; SR-24c's worktree record check is removed. Replaces U-30. Rejected: hardening the swap (a fourth round on one mechanism; moving into another agent's real worktree would stay open without binding to the agent, which rests on unverified harness behaviour). Cost accepted: a subagent in its own worktree is blocked by failing work left in the main checkout (U-32's trade-off), about +70 ms per SubagentStop.
- U-34: both T3/T4 gaps fixed now: the missing-`.git` walk goes to the root; without CLAUDE_PROJECT_DIR the hook's cwd is the project folder for SR-24b. Rejected: pi in the next change; both as limits.
- U-35: a fourth fix round, one package, then fresh security and correctness reviewers. Rejected: stopping with the findings as documented limits.

Round 4 integration and re-review (2026-12-22): G3 (start d946fdc, merged e2f5e36) and QA's tests (f7cddae, merged 2110809). G3's scope passed (37 files) and its full gate; the integrated gate from the base passed (264 files); acceptance 557 pass, 0 fail, 4 slow skipped. Re-review of d946fdc..2110809: security approved, correctness approved, performance approved (PERF-2 fixed: drvfs pre-git from a worktree +42 to +45 ms over base against about 57.5 ms with 50 records; ext4 about +1 ms; a Stop with a TypeScript change +205 ms against 300 ms; a passing Stop writes nothing to the state folder). HEAD and status matched the recorded values after the panel. Observation (performance, below finding level): after a git timeout the tree probe now enters ignored folders such as `.claude/worktrees` and reaches its 1 s cap on drvfs, inside the 5 s answer reserve.

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| CR-1 (r5) | correctness | low | under git's skip rule the timeout probe walks an ignored `node_modules`, uses up its looks and misses a pipe git waits on, which d946fdc named | fix | regression this round | the reviewer's proof_ignoredtree case, rewritten |
| CR-2 (r5) = SEC-3 (r5) | correctness, security | low | ErrCountInFlight gets "stopping again retries it", though at the budget it means the state folder's write is stuck; loops without pointing at the folder; checks.md says nothing needs fixing | fix | wrong advice | message per cause |
| SEC-2 (r5) | security | low | under pi a run or deny of the project is headed naming `CLAUDE_PROJECT_DIR`, and the role (project or enclosing) follows the index, so an enclosing repository can be called the project | fix | wrong message under pi | message test without the variable |
| CR-3 (r5) | correctness | low, pre-existing | tsc and mypy keep the go command's skip rule; folders starting with `_` and testdata they load are not probed | fix | same class as round 4's CR-3, small | per-tool probe test |
| SEC-1 (r5) | security | medium, pre-existing | on pi (no sandbox) replacing the session folder with a link to an empty folder leaves the project unchecked: Stop passes, the guard applies nothing | defer | the threat model's T5 residual (documented); the fix needs the pi extension to pin the session folder's identity at session start, which belongs with SR-24g and U-27 in the next change; docs/pi.md spells the limit out now | follow-up with SR-24g |

Fix round 5 holds only low findings: the lead checks them, without fresh reviewers.

Round 5 integration (2026-12-22): G4 (start 2a34241, merged 5fb23e9). Scope passed apart from `code-qc/main.go`, outside the package: accepted, two wiring fields in the composition root (the project folder's source and each repository's role). Full gate passed (25 files); each fix's test fails without it (the engineer's report, checked against the diff). Remaining limit, below finding level: only `node_modules` is looked into last; other bulk ignored folders (`target`, `.venv`, `dist`) can still use up the probe's looks, which costs only the pipe's name in a timeout message that blocks anyway.

Final gate (2026-12-22): `gate --base 0e6359e --tier full --require-config` passed (7 gates, 264 files) at 5fb23e9; acceptance 561 of 561 pass with ACCEPTANCE_SLOW=1. verify.sh passes every step except the self-audit's OSV lookup (api.osv.dev times out from the sandbox): on the user's checklist.

Windows CI (2026-12-22, test-code-qc-windows on the pull request at c437640): gitrepo, statestore and domain fail; starter, toolpath, tsrelease and cli pass. Every failing test is new in this change. The final gate above is withdrawn until the Windows run passes; this session cannot run Windows, so each fix is checked by cross-compiling here and decided by the next Windows run.

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| WIN-1 | Windows CI | medium | `TestAWorktreeInsideACountedFolder`: a tool in a worktree reached through a link in the checkout is not refused on Windows (SR-17), for both record forms | fix | a protection that does not hold on a supported platform; cause to be found | the test itself |
| WIN-2 | Windows CI | low | paths git reports (the common directory, core.worktree) are kept in git's `C:/...` form: `TestASessionInANestedRepositoryWhoseWorkTreeIsTheProject` gets a common directory that does not equal the native path, and the core.worktree message shows the other form | fix | paths from git are normalised to the platform's form where they enter the engine | the two tests |
| WIN-3 | Windows CI | low | test fixtures that hold only on Unix: `TestCheckProjectDir` and `TestCheckProjectDirSaysWhyItCannotLook` use `/p/...` as absolute; `TestAForgedRecordMakesNoFolderCount` builds a PATH whose git is not found as `git.exe`; `TestAForgedWorktreeLeavesTheProjectChecked` compares git's output with native paths | fix | tests that prove the same claim on each platform; no Windows skip where the behaviour is not Unix-only | the tests |
| WIN-4 | Windows CI | low | `TestResetCreatesNoFolder` expects Reset in the shared-temp fallback to pass, but on Windows that folder is distrusted by design (its owner cannot be checked), and the same file's untrusted-folder test expects Reset to refuse there | fix (test) | the design stands; on Windows the case expects the refusal, and still no folder created | the test |
| WIN-5 | Windows CI | low | `TestGoToolchainProblem` builds GOROOT `/opt/go` with FromSlash, which is not absolute on Windows | fix (test) | fixture | the test |

Windows fix integration (2026-12-22): P-W2 (start d36ff5e, merged dbba2f8; test files only) and P-W1 (start d36ff5e, merged dd25e1f). Each package's scope, `GOOS=windows go vet` and full gate passed; the integrated gate from the base passed (7 gates, 265 files).
- WIN-1 was the fixture, not the engine: the test wrote the worktree record's `gitdir` as `C:\...\w\.git`, while Git for Windows writes `C:/.../w/.git` and, reading a record, strips only a trailing `/.git` (as the engine's `gitdirPath` does, already pinned by the case "Windows, backslashes keep .git"); the engine read the record as git does. The fixtures now write git's form (`gitRecord`), and the worktree-listing differential gains "the OS's separators", which compares the engine with `git worktree list` for a backslash record on Windows. Same failure reproduced on Linux with a record git also keeps whole. A hand-written backslash record leaves its folder uncounted, as deleting the record does on any OS: no new reach.
- WIN-2: `locate.go` applies `filepath.FromSlash` to every path `git rev-parse` prints (`printedPaths`); a no-op on Unix. Covered by the two failing tests, `TestPinnedRepository` (rewritten to feed git's form) and `TestPinnedFromTop` "paths as git for Windows prints them".
- Fresh security review of d36ff5e..dd25e1f: approved, no findings; it checked that SR-23/23b compare by identity after the conversion, and that `TestAForgedRecordMakesNoFolderCount` still fails with `recordCounts` forced true. Not reviewed: a real Windows host, Win32 device paths in rev-parse output, junctions on the way to a worktree. HEAD and status matched after the review.
- Acceptance at dd25e1f with ACCEPTANCE_SLOW=1: 561 of 561 pass.
- Decided by the next Windows CI run, which this session cannot run.

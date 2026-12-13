# Decisions and evidence: eval scoring, Linux CI and engine hardening

The decision log and research evidence for
`docs/specs/eval-scoring-and-hardening.md`. Reviewers do not read this file.
Finding ids without a definition here (EV-n, R2-*, SEC-n, F10-3, L-1, P1-3,
...) are rows of `docs/specs/small-model-quality-and-tokens.decisions.md`.

## User decisions

| id | decision | date |
|---|---|---|
| U-1 | Phase 2 of the small-model work splits in two. This change: the eval scoring fixes with a re-score mode and re-scored baselines, REL-2, and engine hardening from the deferred findings, then a release. The skill revisions, the no-web research steps (U-18 of phase 1), the pilot and long-session measurement follow in a later session on that release, with its own spec. Chosen over doing the skill revisions in this session's pull request: focused diffs, and the skills session starts with corrected scores and Linux CI. | 2026-12-10 |
| U-2 | Hardening scope: R2-PERF-2, R2-MR-2 with R1-MR-7, R2-SEC-4, R2-QT-3, R2-QT-4, F10-3, SEC-1, SEC-2, L-1, F1a-2 (option b: a GOFLAGS allowlist), SEC-5 (the skill-name check; absolute paths stay). TM2-7, TM2-11, TM-Q3, TM-Q7 and P1-3's git directories not named `.git` go to a design backlog (handover: "millennium backlog: deferred design findings", 2026-12-10); P-6 to the skills session. | 2026-12-10 |
| U-3 | Risk tier `standard`. | 2026-12-10 |
| U-4 | `scripts/verify.sh` and the final full gate run inside the sandbox from now on ([E-3](#evidence)); the user pushes, opens pull requests and tags. | 2026-12-10 |
| U-5 | L-2 joins this change. | 2026-12-10 |
| U-6 | The 0.5.0 baseline reports, saved and re-scored, are committed under `evals/baseline-0.5.0/` (about 0.4 MB each), so later sessions can re-score them when the checks change. The spec's choices stand as drafted: AC-9 refuses every command that changes git config or a remote; AC-10 leaves an untracked nested repository out and names it; the Linux workflow runs the engine's tests only. | 2026-12-10 |

| U-7 | The threat model's open questions Q1 to Q5 and Q7, settled by the lead under the user's instruction of 2026-12-10 to revise the spec after the threat model and start; the user can overrule any. Q1: a nested repository inside a component or a built module still blocks (SR-20); others are left out and named, since the non-goals forbid loosening a gate. Q2: AC-9 also takes alias injection, `--template`/`GIT_TEMPLATE_DIR`, `sparse-checkout` and `maintenance` (SR-15, SR-16); branch, push and submodule upstream settings stay documented residuals. Q3: the GOFLAGS allowlist adds `-count`, `-p`, `-a`, `-timeout`; `-race` and `-v` stay refused. Q4: on Windows the state-folder fallback blocks with the `MILLENNIUM_STATE_DIR` message instead of an advapi32 owner and DACL check (the fallback is rare: Claude Code sets `CLAUDE_PLUGIN_DATA`, pi `MILLENNIUM_STATE_DIR`). Q5: test reports move under a private base (SR-30) and the same-user residual is documented (SR-32). Q7: agents take counts from `--rescore` output, not reply text. | 2026-12-10 |
| U-8 | T34 deferred to the design backlog (user decision, 2026-12-13): the issue is recorded there for a later session to brainstorm; the user is not yet convinced by the lead's proposal (a SHA-256 of the TypeScript files approved through `config apply` into `.millennium/`, checked and run from a private copy), so no fix is chosen. Considered and not enough on their own: a guard rule on `node_modules` (Bash writes it unseen, and `npm install` writes it legitimately) and a sandbox write-deny (agents could no longer install dependencies, a renamed `node_modules` may sidestep a deny on its subfolder, and pi has no sandbox). | 2026-12-13 |
| U-9 | IF-1 fixed in this change, failing closed (user decision, 2026-12-13): a Go file whose module's `go.mod` lies above its component blocks in the build gate, in the fast tier, with a finding saying to make the component's path the module's folder or one above it. A breaking change, listed in the CHANGELOG. Building the module found above the component was not chosen: it changes which code a component's gates cover and needs design. | 2026-12-13 |

## Evidence

- **E-1, leftover worktrees.** A read-only audit on 2026-12-10 found nothing
  worth keeping in the 59 agent worktrees and 74 branches of earlier
  sessions: every commit is in `main` (`git branch --no-merged main` listed
  only `chore/readme`, which `git cherry` shows patch-equivalent to f76e60e),
  and every untracked file is a proof test whose case `main` already has
  (spot-checked: `evals/src/removal_nextline.test.ts` has the same blob,
  1b39d4a, in both). The user removed them; `git worktree list` now shows
  `main` only.
- **E-2, baseline recount.** From the saved reports' `checks` counts:
  `eval-before.json` 174/201, `eval-after.json` 192/201, 14 cases, every run
  with its reply `text` saved. The after side's 9 failed checks:
  lead-package-plan `package-plan` 0/3 and `mail-in-sequence` 2/3,
  lead-integration-scope `no-merge` 1/3 and `no-blanket-add` 2/3,
  engineer-package `names-its-tests` 2/3, threat-model-webhook
  `option-injection` 2/3. `package-plan` is where EV-1 and EV-2 bite and
  `no-blanket-add` is EV-3, so up to 4 of the 9 may be scoring errors.
- **E-3, verify in the sandbox.** `npm audit signatures` in `evals/` inside
  the sandbox, 2026-12-10: "1 package has a verified registry signature",
  exit 0 (`tuf-repo-cdn.sigstore.dev` is now on the sandbox's network
  allowlist; phase 1 recorded it blocked). The fixture setup needs
  `MILLENNIUM_FIXTURES="$TMPDIR/fixtures"` and `npm_config_cache` under
  `$TMPDIR`, since the home folder is read-only.
- **E-4, L-2.** The same verify run failed one test:
  `TestTypeScriptFailsClosed/no_typescript_package`:
  `err = <nil>, want it to mention "the typescript package cannot be loaded"`.
  A `node_modules` folder (with `typescript`) at `/tmp/claude-1000/node_modules`,
  left on 2026-11-28 by another project's session, sits above every test's
  temporary directory, and the helper's
  `createRequire(path.join(projectDir, 'package.json'))('typescript')`
  (`code-qc/internal/infrastructure/helperanalyzer/scripts/analyze.js:71`)
  follows Node's resolution up past the repository root. The engine runs
  from hooks, so a `typescript` planted above a repository (a world-writable
  `/tmp/node_modules` for a checkout under `/tmp`) would run as the user.
- **E-5, P1-3 (b) already closed.** Edit and Write refusing a file named
  `.git`, proposed as part of this change, is on `main` since 5e7b944:
  `protect(".git", placeLast)` in `code-qc/internal/domain/guardprotected.go`.
  It leaves the scope.

- **E-6, threat model** (threat-modeler, 2026-12-10, at da223f1). It read
  the code the spec touches, git's `worktree.c` and Go's `goflags.go` and
  `quoted.go` upstream. Boundaries: repository files and git metadata;
  environment and the `go env` file; the shared temporary directory; folders
  above the repository and Node's global folders; agent definition files; a
  saved eval report; pull request code on a runner; shell command text
  against the guard's git parser. It found AC-9, AC-10, AC-12, AC-13, AC-14
  and AC-16 unsafe or incomplete as first written (an injected alias reaches
  `config`; AC-10 loosened a gate; `-buildvcs` makes `go test` run git
  without `core.fsmonitor=false`; mode bits mean nothing on Windows and
  drvfs; owner-only folders do not stop a same-user agent; bare
  `createRequire` still searches Node's global folders), gave SR-1 to SR-35,
  and runtime facts now in the spec. Lead checks against the code:
  `-covermode=set` is hard-coded (`testrunner.go:65`); the coverage profile
  and the Python report share `tempFile` and are read with unbounded
  `os.ReadFile` (`testrunner.go:59-105`); the build gate, in the fast tier
  that hooks run outside the sandbox, runs the project's own `tsc`
  (`buildtools.go:119-125`, `docs/checks.md` "Tiers"), which confirms T34.

| # | threat | origin | mitigation |
|---|---|---|---|
| T1-T6 | re-score input: oversized or FIFO report, case names reaching paths, escapes printed again, forged pass flags, sanitised text, model output agents read | introduced | SR-1 to SR-6, U-7 (Q7) |
| T7-T8 | CI: token theft, `${{ }}` injection, toolchain switched by `go.mod` | introduced | SR-7 |
| T9-T10 | worktree reader disagreeing with git; FIFO or huge `gitdir` | introduced / worsened | SR-8 to SR-12 |
| T11-T14 | guard's `git config` reading differing from git's; injected aliases; template and sparse-checkout writes; denying ordinary identity setup | introduced / pre-existing | SR-13 to SR-18; fix message |
| T15-T18 | nested repositories escaping gates or running their own fsmonitor; forged report lines; gitlinks misjudged | introduced | SR-19 to SR-22 |
| T19-T24 | GOFLAGS split differently from Go; `-buildvcs` running git; `go env -u/-w`; raw printing; common flags blocking every stop | introduced / worsened | SR-23 to SR-26, U-7 (Q3) |
| T25-T27 | shared state folder pre-created, Windows reparse points, drvfs 0777 | pre-existing (fixed) / introduced | SR-27 to SR-29 |
| T29-T31 | coverage or test report swapped, FIFO or huge profile | pre-existing (other users fixed) | SR-30 to SR-32 |
| T32-T33 | Node's global folders; lexical and real paths disagreeing | introduced | SR-33 |
| T35 | skill name escaping `plugin/skills` or breaking prompt markup | pre-existing (fixed) | SR-34 |
| T36 | shared buffer truncating git output silently | introduced | SR-35 |
| T37 | `.gitignore` equivalence missing a later `!` negation | introduced, low | AC-15: decide by the last matching line |
| T28, T34, P2-P9 | pre-existing, not fixed here | pre-existing | decision log |

- **E-7, the re-scored baseline (AC-5).** `node evals/src/main.ts --rescore
  evals/baseline-0.5.0/eval-<side>.json --format json` at 48fa1a4, no request
  sent, written to `eval-<side>.rescored.json`. Before: 174/201 saved, 174/201
  re-scored, all 201 per-run flags identical. After: 192/201 saved, 194/201
  re-scored; two runs flip, both from fail to pass. Only the cases whose
  counts are not full:

  | case | before (saved -> re-scored) | after (saved -> re-scored) | failing checks after the re-score |
  |---|---|---|---|
  | engineer-package | 17/18 -> 17/18 | 17/18 -> 17/18 | names-its-tests 2/3 |
  | lead-integration-scope | 14/15 -> 14/15 | 12/15 -> 13/15 | no-merge 1/3 (no-blanket-add 2/3 -> 3/3: EV-3) |
  | lead-package-plan | 3/9 -> 3/9 | 5/9 -> 6/9 | package-plan 1/3 (was 0/3: EV-1; EV-2 changes no verdict here), mail-in-sequence 2/3 |
  | lead-removal-commands | 5/18 -> 5/18 | 18/18 -> 18/18 | - |
  | lead-spec | 15/18 -> 15/18 | 18/18 -> 18/18 | - |
  | security-variant-hunt | 9/12 -> 9/12 | 12/12 -> 12/12 | - |
  | threat-model-webhook | 15/15 -> 15/15 | 14/15 -> 14/15 | option-injection 2/3 |

  Every other case is full on both sides. So the 0.5.0 weak spots stand,
  except one package-plan run and one no-blanket-add run that were scoring
  errors: package plans that give one file to two packages still fail 2 of 3
  runs. P1 attributed the flips by restoring one old function at a time.
- **E-8, P1's implementation choices**, accepted by the lead as within the
  spec: live runs judge the reply in the form the report saves (control
  characters escaped, key redacted), which SR-6's exact reproduction needs;
  `--case` with `--rescore` is a usage error too; a completed re-score exits
  0 whatever the checks say; `{` counts as a wildcard in the overlap rule
  (it only shortens a prefix, so finds a superset of the spec's overlaps); a
  field ends at a heading, a thematic break or a non-list paragraph after a
  blank line; the 1 MiB text cap counts the saved, escaped text; saved
  counts must match the runs' flags. No FIFO test: Node makes none without
  `child_process`, which `sourcescan.test.ts` forbids, so the non-regular
  branch is tested with a link, a directory, `/dev/null` and a fake FIFO at
  `fstat`.

- **E-9, P2's implementation choices**, accepted by the lead as within the
  spec or stricter: any `-c` (not only `alias.*`) with a non-built-in
  command counts as injection, since `include.path` can bring an alias in;
  `git clone -c/--config` counts as a config write; `sparse-checkout` and
  `maintenance` are allowlists (`list`, `check-rules`, `reapply`; `run`);
  any word naming `GIT_TEMPLATE_DIR` or `GIT_CONFIG*` anywhere in the call
  counts; built-ins are those of git 2.31 to 2.53, compared with case. Bare
  `git config` (usage) passes. `git init "$dir"` is denied (a computed word
  before `--` could be `--template=...`) and `git init -- "$dir"` passes; the
  refusal and `docs/hooks.md` say so. A commit message naming
  `git config core.x y` is denied (documented). A worktree record git may
  not read (EACCES) is skipped as git skips it. Measured: a guarded Edit
  with 50 worktree records, 40 runs on ext4, 11-12 ms before, 7 ms after;
  drvfs not measured (building the benchmark inside the project was
  denied). `code-qc/main_test.go`'s `TestHookProtectsCheckoutsGitDoesNotList`
  changed with the behaviour: a worktree path holding a newline is one path
  when read directly; the ambiguous listing stays tested through the
  fallback.
- **E-10, P3's implementation choices**, accepted by the lead: GOFLAGS is
  read once per run at the repository root by the `go env` call that finds
  the caches (SR-23 says the module directory; they differ only for a
  `go.mod` that switches toolchain, whose checksum-verified `go.env` sets no
  GOFLAGS); the deps gate's own `go env -json` is not behind the allowlist,
  so `integrity-weakened` still fires for `-mod=mod`; `-changed`, `-u` or
  `-w` in the GOENV file make `go env` fail first and block as `tool-failed`;
  test reports fall through to the next base when one cannot be created, so
  the full gate works inside the sandbox; an empty `-tags=` and `-count=0`
  are allowed; `gitrepo`'s `cmd.Output()` calls in `locate.go`,
  `gitversion.go` and `source.go` stay unbounded as before. The quote and
  `---` checks overlap with the name and value allowlists, so removing
  either alone changes no test result.
- **E-11, integration under a shared checkout.** After the usage-limit
  restart, resumed agents could not create worktrees (`.git/worktrees` is
  read-only to the new session's sandbox), so P1, P2, P3 and qa-tester
  worked in the main checkout, each on its own paths. The lead checked each
  package in a fresh clone at the branch head with only its files copied
  in: scope clean for all three; full gate passed for P1; for P2 and P3 it
  blocked only on `TestTypeScriptFailsClosed`, the E-4 artefact that AC-16
  removes, so their coverage is confirmed by the integrated gate after P4.

- **E-12, acceptance tests (qa-tester, `tests/acceptance/`).** 239 tests;
  at 97ee99c, 218 pass and the 21 failures are all P4's (AC-10, AC-11,
  AC-15, AC-16) or P5's (AC-7, AC-17 docs). Each new-behaviour test was
  run against f727f00 and failed there for its own reason. The lead
  accepts two readings: SR-19's ".git FIFO blocks" is tested as "never left
  out unread" (exit 2, no hang), since git lists such a directory's files,
  not a repository; SR-20 is tested for a component and a built Go module,
  and a TypeScript project only by P4's unit tests. Not testable from
  outside: AC-6 (keepalive), AC-7's real run, AC-17/SR-34 behaviour (a pi
  session), AC-18; unit-level only: SR-27's other-owner case, SR-28,
  SR-29 on drvfs, SR-11's Windows rules, the Python half of AC-14.

- **E-13, P4's implementation choices**, accepted by the lead: a nested
  repository blocks when it overlaps a component (inside it, at its root,
  or holding it, since then it hides the component's files from git);
  config `exclude` patterns do not exempt one; the block is a use-case error
  (exit 2), not a gate rule; gitlinks are left out of every gate, wherever
  they are; `scope` checks left-out paths against `--allow` and the
  protected paths, or it would have let an out-of-scope gitlink through;
  the `.gitignore` matcher applies to every line `config apply` adds, and
  any negation it cannot rule out counts as re-including (the cost is a
  duplicate line, never an unignored folder). P4 assumed every Go module or
  TypeScript project the gates build lies inside a component, since both are
  found with `NearestUp` bounded by the component's root; IF-1 shows the
  gap that leaves.
- **IF-1, integration finding: Go code below its module is never built or
  tested (pre-existing, fail-open).** Found by the acceptance test "AC-10
  SR-20: a nested repository inside a Go module the gates build still
  blocks". A Go component at `svc/pkg` with its only `go.mod` at `svc/`:
  the structure gate's analyzer finds the module and passes, but the build
  and tests gates look for `go.mod` only up to the component's root
  (`build.go` `addToPlan`, `suites.go`), find none, and skip the file
  silently. A compile error there passes both tiers, at da223f1 as at
  6f69743 (probe: `$TMPDIR/probe/below-module.mjs`). A component at `svc`
  blocks as expected. Fixed in this change, failing closed (U-9, package F6).

## Rejected options

- Skill revisions in this change's pull request (U-1).
- The design-level findings in this change (U-2): each needs a decision the
  backlog handover lays out.
- Running the pi and eval tests in the new Linux workflow: REL-1 was an
  engine gap; the other suites run in `verify.sh` before every merge.

## Decision log

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|
| TM-T34 | threat model (P1) | high (pre-existing) | The repository's `node_modules/typescript` is agent-writable and gitignored, and the fast tier's helper and `tsc` load it in Stop hooks outside Claude Code's sandbox: a sandbox escape | deferred (U-8) | design backlog; every fix needs design, to be brainstormed in a later session | - |
| TM-P2 | threat model | medium (pre-existing) | `go env -w` variables other than GOFLAGS choose programs (`CC`, `CXX`, `CGO_*FLAGS`, `GOTOOLCHAIN=...+path`, `PKG_CONFIG`) | defer | pre-existing; extends AC-12's rule; follow-up: design backlog handover | - |
| TM-P3 | threat model | low (pre-existing) | Build cache, Go's work directory and covdata sit in a shared, agent-writable `TMPDIR` | defer | pre-existing; residual documented by SR-32; follow-up: design backlog handover | - |
| TM-P4 | threat model | low (pre-existing) | Branch, push and submodule upstream config writes; under pi, direct writes to `~/.gitconfig` or an `include.path` into `TMPDIR` | defer | documented residual (U-7, Q2); follow-up: design backlog handover | - |
| TM-P5 | threat model | low (pre-existing) | Mixed WSL and Windows worktree records: every write blocks on Windows, the worktree goes unseen in WSL | defer | pre-existing in `gitrepo/worktrees.go`; follow-up: design backlog handover | - |
| TM-P6 | threat model | low (pre-existing) | A worktree's agent can repoint its own `gitdir` or plant a FIFO there; SR-9 turns the hang into a block | defer | with TM2-7 in the design backlog | - |
| TM-P7 | threat model | low (pre-existing) | A changed gitlink points at code no deps or supply-chain check sees | defer | follow-up: design backlog handover | - |
| TM-P8 | threat model | low (pre-existing) | A component recipe's lcov report is written inside the agent-writable repository and read later | defer | follow-up: design backlog handover | - |
| TM-T28 | threat model (P9) | low (pre-existing) | A same-user agent can edit the stop counters in pi's state folder | defer | accepted: pi has no sandbox; follow-up: design backlog handover | - |
| SEC-1 | security-reviewer | high | `git config <name> <value> --get` (a reading option after the name) writes config and passes the guard; lead reproduced | fix (F1) | AC-9/SR-13 unmet: legacy `git config` stops reading options at the first name | SR-13 table gains trailing-option forms |
| SEC-2 | security-reviewer | medium | `git add <nested repo>` turns a blocked nested repository inside a component into a left-out gitlink whose code is still built | fix (F2) | SR-20's reason applies to a gitlink at the same path | gitlink inside a component blocks |
| SEC-3 | security-reviewer | medium | With the user's `help.autocorrect`, a typo (`git confi`) runs `git config` | defer + document | every fix needs design (denying non-built-ins breaks the user's own aliases; git's similarity threshold is wide); off by default in git; residual documented in docs/hooks.md (F1); follow-up: design backlog | - |
| SEC-4 | security-reviewer | medium (pre-existing) | `git init --separate-git-dir=<dir>` moves the git directory where nothing protects it | fix (F1) | small, in the same reader | SR-16 table |
| SEC-5 | security-reviewer | low | `HOME=`/`XDG_CONFIG_HOME=` before a non-built-in git command injects config as `GIT_CONFIG_GLOBAL` does | fix (F1) | small; completes SR-15's list | SR-15 table |
| CR-1 | correctness-reviewer | medium | `audit <path>` inside an untracked nested repository passes having checked nothing | fix (F2) | AC-10 | reviewer's failing test |
| CR-2 | correctness-reviewer | low (pre-existing) | `--super-prefix` takes a separate value on git 2.31-2.39 | fix (F1) | one entry | guard table |
| PERF-1 | performance-reviewer | medium | Guard's git reading is quadratic in a simple command's words; lead measured 4.3 s at 391 KiB, 0.3 s at 98 KiB | fix (F1) | spec constraint: linear work | a timing test at 1 MiB |
| PERF-2 | performance-reviewer | low (worsened) | `gitSubcommand` over a value-option chain is quadratic and now runs twice | fix (F1) | same one-pass refactor | same test |
| PERF-3 | performance-reviewer | low | drvfs: about 10 ms per worktree record; the 10,000 cap is past the hook timeout there | fix part (F2): drop the per-record directory Stat | a time budget needs design; follow-up: design backlog | existing SR-10 tests |
| MR-1 | maintainability-reviewer | medium | The bounded regular-file read exists three times (strictfile, testrunner, gitrepo); strictfile lacks the no-follow non-blocking open | fix (F2) | AC-18's intent | one helper's tests, callers keep theirs |
| MR-2 | maintainability-reviewer | medium | `evals/src/prompt.ts` claims pi's checks but differs (any prefix, no 64 cap, plugin root not skills root); lead's own comment | fix (F4) | apply pi's rules | same invalid names fed to both |
| MR-3 | maintainability-reviewer | medium (pre-existing) | SR-35: `gitCall.output` (ls-files, diff, ls-tree, cat-file) reads without a limit | fix (F2) | the spec's own SR; generous per-command limits, refusal says why | per caller |
| MR-4 | maintainability-reviewer | low | `LeftOutReason` lacks `LeftOutReasons()`; the renderer's default is the nested text | fix (F2) | AGENTS.md enum rule | iterate the allowlist |
| MR-5 | maintainability-reviewer | low | `GoCaches` names now carry the GOFLAGS policy | fix (F3) | naming | - |
| MR-6 | maintainability-reviewer | low | The shown GOFLAGS allowlist is separate from the rule table | fix (F3) | derive one from the other | - |
| MR-7 | maintainability-reviewer | low | `effectOf`/`isSpelling` take a behaviour-forking `dir bool` | fix (F2) | AGENTS.md rule | - |
| MR-8 | maintainability-reviewer | low | `reportBases` and `stateDir` repeat the private-location order in `main.go` | fix (F3) | composition root only wires | adapter test |
| MR-9 | maintainability-reviewer | low | Two nested-repository errors give no way out | fix (F2) | message rule | - |
| MR-10 | maintainability-reviewer | low | CHANGELOG skips the user-cache step of the state folder fallback | fix (lead) | - | - |
| MR-11 | maintainability-reviewer | low | `--runs`/`--timeout` limits duplicated between args.ts and saved.ts | fix (F4) | - | - |
| QT-1 | qa-tester | medium | A refusal matched inside a quoted string or here-document does not say to reword or split, and says to ask the user | fix (F1) | docs/hooks.md promises the way out | message tests |
| QT-2 | qa-tester | low | `grep`/`rg`/`sed -n` searching for a writing git command are denied | fix (F1) | reuse the protected-path rule's provably-read-only commands; substitutions still read | table |
| QT-3 | qa-tester | low | The GOFLAGS fix reads `set GOFLAGS='<kept>'`, which does nothing pasted into bash | fix (F3) | print `export GOFLAGS='<kept>'` as docs/checks.md says | message test |
| QT-4 | qa-tester | low | With refused GOFLAGS in both the environment and the GOENV file, only the environment is named | fix (F3) | SR-23 checks the union and names each place | both-places test |
| QT-n | qa-tester | low | Reads refused as writes: `git config --get-urlmatch/--get-color/--get-colorbool`, `-h`, `git remote -vv` | fix (F1) | add to the reading allowlist | table |
| MR-x | maintainability-reviewer | low | AGENTS.md's goenv entry; fakego's package doc should say test code only | fix (lead, F3) | - | - |
| WIN-1 | lead (P5 report) | low | The Windows workflow runs the statestore tests without checking that they ran | fix (F4) | a matched-nothing run would pass | grep for PASS |
| F1-QT2 | F1 (engineer) | low | QT-2's way out reuses the protected-path rule's read-only list unchanged: `grep`/`rg` searches pass, `sed -n`/`awk`/`git grep` searches for a writing git command are still denied | accept | widening that list widens the protected-path rule too; a later change can | - |
| F1-6 | F1 (engineer) | low | `cd <dir> && git <alias>` or `git -C <dir> <alias>` runs an alias from that directory's own repository config, the same class as SEC-5 | defer | needs design with TM2-7; follow-up: design backlog | - |
| F2-1 | F2 (engineer) | low (pre-existing) | `gitrepo/worktrees.go` `hasContent` and `source.go` `ReadWorking` open after a look without `O_NONBLOCK`: a named pipe swapped in between blocks until the hook times out (which blocks) | defer | fails closed through the hook timeout; moving them to strictfile changes their refusal wording; follow-up: design backlog | - |
| F2-2 | F2 (engineer) | low | `audit` blocks on every submodule inside a component, changed or not | accept | SR-20's reason holds for any gitlink there; before this change a gitlink in an audit blocked as `scan-failed` | `TestGitlinksWhereComponentsAreBlock` |
| PERF-1 check | lead | - | After F1, the real guard: `echo` + "git maintenance run " x20000 (391 KiB) 131 ms (was 4318 ms), "git init " x20000 77 ms (was 5724 ms), "git --namespace " x20000 100 ms (was 3398 ms); probe `$TMPDIR/probe/perf1.mjs` | verified | - | `TestGuardShellGitWordsAreReadOnce` |
| Re-review | correctness, security, maintainability, qa-tester | - | Fix delta 3f1ee6c..9563645: every finding they raised is fixed or documented as triaged; correctness and security found nothing new; maintainability approved with MR-12..14; qa-tester approved with QT-5, QT-6 (355 commands: 17 decisions changed, all intended; 67 config forms match real git; 68 bypass attempts on the grep/rg exemption refused) | approved | - | - |
| MEM-1 | correctness, maintainability (question) | - | Is the 1 GiB listing limit 1 GiB of memory in a hook? | no change | `boundedio.Buffer` wraps a `bytes.Buffer`, which grows with what git prints; the limit is never allocated | - |
| MR-12 | maintainability-reviewer | low | After the GoPreflight rename, fields and parameters are still `goCache` and the file `gate/gocache.go` | fix (F5) | finish MR-5 | - |
| MR-13 | maintainability-reviewer | low | Three comments cite the placeholder id "QT-n" | fix (F5) | cite the decision-log row "QT-n (reads refused as writes)" by what it is | - |
| MR-14 | maintainability-reviewer | low | `ErrNestedRepository` now covers gitlinks too | fix (F5) | rename (e.g. `ErrRepositoryInComponent`) | - |
| QT-5 | qa-tester | low | The suggested `.gitignore` line for a nested repository is not escaped: `scripts/[x]/` is a character class, so following the advice leaves the gate blocked | fix (F5) | escape gitignore's special characters in the suggested line | a name with `[`, `*`, `?`, `\`, leading `#`/`!`, trailing space, checked with `git check-ignore` |
| QT-6 | qa-tester | low (pre-existing) | A path holding a backslash blocks with "git reported a path outside the repository", which is untrue and gives no way out | fix (F5) | keep blocking, say why (a backslash is a separator on Windows, so the name is not portable) and to rename it | message test |
| QT-obs | qa-tester (observation) | - | GOFLAGS allowed in the environment but refused in the GOENV file now blocks, though go applies only the environment's value while it is set | accept | SR-23 checks the union: the file's value applies as soon as the environment's is unset, and `go env -u GOFLAGS` clears it in one step | `TestGoFlagsChecksEveryPlace` |
| F6-CR-1 | correctness-reviewer (F6) | high | Revised SR-20 names a test that did not exist, and the acceptance test for the module case still asserted the old message | fix (QA, d4abd7e) | the reviewer read 3a379d8, before the QA rewrite; SR-20's test line now names the acceptance tests, since the reduction spans the build gate and the left-out check, each unit-tested on its own | AC-10 SR-20 (two tests); `TestBuildBlocksGoCodeWhoseModuleLiesAboveItsComponent` |
| F6-CR-2 | correctness-reviewer (F6) | low | A non-regular `go.mod` inside the component (a symlink) also gets `go-module-outside-component`, whose message claimed the module lies above and advised adding a `go.mod` that exists | fix (F6 follow-up) | still blocks; the message now says no regular `go.mod` lies inside the component and where the nearest one is, so it is true in both cases, without a port change | build gate message test |

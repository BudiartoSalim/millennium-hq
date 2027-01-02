# millennium: design

Status: agreed in planning on 2026-10-25. Items marked proposed are designed
but not yet confirmed; they are listed again under
[Open decisions](#open-decisions). User documentation for what is built lives
in [docs/README.md](README.md). Platform details that shaped the design are under
[Verified platform details](#verified-platform-details).

## Purpose

millennium is a plugin for AI coding agents, Claude Code first, that makes
quality and security the default outcome of agent-driven development. Its
selling point is that the quality measurement itself is hard to game: rules that
can be checked mechanically are checked by deterministic gates the agents cannot
talk their way past, and the judgement calls that remain go to fresh-context
reviewers whose findings the tech lead must explicitly dispose of.

It generalises the per-repo setup in `server-scripts` (CLAUDE.md, `.claude/rules`,
hooks, `/vet-dependency`) into something any project can install.

## Naming

`millennium` is the product; `millennium-code-qc` is one tool inside it, the
code quality engine (`code-qc/`). The split leaves room for checks that are not
about code: a later tool sits beside it as `millennium-<name>`, with its own
directory, lock and tags, under the same plugin and config.

| Names the product | Names this tool |
|---|---|
| Plugin `millennium`, marketplace `millennium-hq` | Command `millennium-code-qc`, Go module of the same name |
| Skills `/millennium:*`, agents `millennium:*` | Directory `code-qc/`, launcher `plugin/scripts/millennium-code-qc` |
| `.millennium/`, `millennium.proposal.json` | `plugin/code-qc.lock`, tags `code-qc/v*`, release files `millennium-code-qc-<os>-<arch>` |
| `millennium:allow`, `MILLENNIUM_LOCAL_DIR`, `MILLENNIUM_STATE_DIR` | `MILLENNIUM_CODE_QC` |

The engine also holds what is not strictly code quality: the `deps` gate, and
the agent enforcement and rule changes (`hook`, `config apply`, `scope`). They
stay in it until a second tool exists and shows what they must share.

Skills, agents and gates are named for what they do, not with a bare word a
sibling could also claim: `tech-lead` not `lead`, `software-engineer` not
`engineer`, `init-project` not `init`, and the `hygiene` gate not `code` in
a tool where every gate checks code. Every reviewer of a change is
`<topic>-reviewer` with a `<topic>-review` skill; the agents that do other
work are named for it (`threat-modeler`, `security-researcher`, which with
`security-reviewer` replaced `security-engineer`).

## Principles

1. **Gate what can be gated.** Every rule is labelled either *gated* (a
   deterministic check enforces it) or *reviewed* (a reviewer judges it). Prose
   is for what no tool can decide.
2. **Fail closed.** A missing tool, an unreadable config, or a network check that
   could not run is a block, never a silent pass.
3. **Agents propose, humans decide.** No agent can change the rules it is
   checked against in a project using the plugin: config and other protected
   files change only through a command the user runs. This repository is the
   exception: here agents may change `.millennium/` when the user asks (see
   `AGENTS.md`).
4. **Thin and portable.** Users install Claude Code (or pi), git, and the
   toolchains of the languages they already use. Nothing else is required.
5. **Strict supply chain.** The `server-scripts` stance (stdlib first, vet every
   dependency, exact pins, lockfiles, no install scripts) is the default, and the
   procedural parts of it become gates.
6. **Harness-agnostic where possible.** Skills (Agent Skills format), the gate
   engine, convention packs, and the AGENTS.md template are portable. Agent
   definitions and hook wiring are a thin per-harness adapter.
7. **Independent verification.** The author of a change never certifies it alone:
   fresh-context reviewers see the spec and the diff, not the author's reasoning,
   and a fix of a medium or higher finding, or a redesign, gets a fresh review.

## Scope of v1

- Harness: Claude Code, and pi through an extension (added 2026-11-13; see
  "pi" below).
- Languages: TypeScript (Node backend and React), Go, Python, and shell (bash),
  which much infrastructure automation depends on.
- Conventions: Clean Architecture for backend code, feature-based structure for
  React, required unit tests.
- Focus: the agent workflow and the in-session gates.
- **Out of scope:** CI templates and git hooks. The engine is a plain CLI, so a
  project that wants CI enforcement can call `millennium-code-qc gate --require-config`
  from its own pipeline; that is the user's choice and not something v1 ships
  or supports. The tech lead's final CI-equivalent run is the last gate.

## Roles

| Agent | Skills / modes | Context | Tools |
|---|---|---|---|
| tech-lead | `tech-lead` | Full | All |
| software-engineer (one or more, in parallel) | `engineering-standards` + active packs; `solution-design` for research briefs | Its work package or research brief + standards | Edit/Write/Bash, web, own git worktree |
| correctness-reviewer | `correctness-review` | Spec + diff (incl. tests) | Read-only on the change, own worktree for proof-of-bug tests |
| qa-tester | `qa-testing`: `acceptance`, `exploratory` (`smoke` for direct use; the lead runs its own) | Spec + run recipe; no implementation source | Bash (run the app, HTTP), browser for web, own git worktree |
| threat-modeler | `threat-model` | Spec + codebase | Read-only, web |
| security-reviewer | `review-protocol`, `security-review` | Spec + diff | Read-only |
| security-researcher | `review-protocol`, `security-research` | Spec + codebase | Read-only, web |
| maintainability-reviewer | `maintainability-review` + pack checklists | Spec + diff + conventions | Read-only |
| performance-reviewer | `performance-review` | Spec + diff | Read, Bash; no Edit or Write; own git worktree for benchmarks, never merged |

Notes:

- **The tech lead is a skill, not a mandatory layer.** `/millennium:tech-lead <task>`
  loads it into the main session, so the user sees and can overrule every
  triage decision. The same skill can be preloaded by a `tech-lead` agent for
  background runs. Sessions that do not invoke it work normally; the gates
  still apply.
- **Agents are split by tools and permissions, and by what they preload.**
  An agent definition is a template that can run as many parallel instances.
  Every run pays for its preloaded skills, so the three security agents
  replaced `security-engineer`, which preloaded all of their skills for any
  one job (user decision U-2, 2026-12-05). qa-tester is separate from
  correctness-reviewer because it runs the software and must stay black-box.
  The performance-reviewer measures in its own worktree through Bash, with
  no Edit or Write tool (U-7); the lead never merges its branch.
- **Every role may run on a smaller model**, the lead included (U-4), so the
  skills are short, with explicit steps and conditions. A test keeps the
  tech-lead skill within 14,000 characters (some 3,600 tokens at about 3.9
  characters per token), so that Claude Code, which keeps the first 5,000
  tokens, keeps all of it after a compaction.
- **Engineers find reusable code, the lead does not list it** (D2,
  2026-12-25). A list from the lead does not scale and fills its context. The
  convention's guide says where to look, and the maintainability reviewer
  shows a search for each function, type, constant and check a change adds.
- **correctness-reviewer owns test quality.** The engineer writes its own unit tests, so
  `correctness-review` checks them: do the assertions prove the spec, which
  requirements and edge cases have no test, would a test pass whatever the code
  did. The maintainability reviewer covers test readability only. Every finding
  carries a concrete failure scenario, ideally a failing test.
- **qa-tester is black-box.** A PreToolUse hook denies Read/Grep/Glob on source
  paths when `agent_type` is qa-tester. Bash cannot be path-filtered reliably,
  so this is best-effort; it protects test independence, not a security
  boundary.
- **Design before the spec.** The lead works out how to build a change with
  the user before writing the spec, like a design discussion: for an
  open-ended request it studies the reference system, surveys the approaches
  and prior art, tests uncertain claims with throwaway spikes outside the
  repository, and proposes options with trade-offs. The method lives in the
  `solution-design` skill, so the lead, an engineer given a research brief,
  or the user alone (no opt-in needed) can run it. Research goes to engineers
  rather than a researcher agent: they already have web access and a
  worktree for spikes, and a brief keeps their output to a design note. The
  chosen approach is part of the spec, so reviewers check the code against
  the decision.
- **The runtime is inventoried, and security checks have defaults.** The
  design, the spec's Runtime section and the threat model list what the code
  really runs under (operating systems, shells, the actual tool
  implementations, toolchain versions, harnesses), and engineers verify
  against that list rather than assumed defaults. Code that decides what is
  allowed uses an allowlist, denies what it cannot classify, does not trust
  a re-implementation of another program's parser, and comes with a
  differential test when a protection is rewritten or narrowed. The
  `solution-design`, `threat-model` and `engineering-standards` skills carry
  the inventory; `solution-design` and `engineering-standards` the defaults,
  and `threat-model` asks about parser differentials and option injection at
  every boundary.
- **When a gate seems wrong, the lead escalates.** The playbook forbids working
  around a gate; the lead brings the case to the user. The stop hook enforces
  the same: repeated blocked attempts escalate to the user instead of passing.
- **Friction with millennium is recorded, never sent** (D10, 2026-12-25). The
  `feedback` skill writes it to `docs/millennium-feedback.md` in the project,
  without source code, secrets or personal data. Only the user's session and
  the lead write the file, the lead once at the end of a change; other agents
  name friction in their reports.

## Workflow

```
start: gates on, clean tree, default branch fetched (behind: ask the user),
  worktrees ignored and branching from HEAD
  -> design (lead, with the user; solution-design): reference
     behaviour, approaches others use, the protocols a consumer already
     supports, spikes, options with trade-offs
  -> the user decides
  -> spec (lead, with the user): acceptance criteria, runtime, risk tier,
     expected size, the chosen approach, re-checks; decisions and evidence in
     <slug>.decisions.md beside it, never given to reviewers
  -> [threat-modeler when Risk names a trust boundary, in both tiers]
  -> lead splits the work into packages (see Parallel work)
  -> [pre-coding note from the engineer, answered by the lead, when a package
     adds a security mechanism or a new component]
  -> engineers, in parallel: implement with unit tests, each in its own
     worktree; qa-tester writes the acceptance tests from the spec meanwhile
  -> lead checks each package (scope, full gate, re-checks, the diff, the
     report's tests), sends failed work back, and merges what passes
  -> gates on the integrated branch: tests required, format/lint/types,
     architecture, complexity, changed-line coverage, dependencies, secrets
  -> the acceptance tests, then the running software's main path once (fail:
     a new agent for the package that owns the code)
  -> in parallel, the review panel:
       qa-tester: runs the acceptance tests; explores in `standard` only
       correctness-reviewer             (always)
       maintainability-reviewer         (always)
       security-reviewer                (trust boundary, input, auth, crypto,
                                         file or network access)
       performance-reviewer             (a performance trigger holds)
  -> lead checks its checkout and HEAD are unchanged
  -> lead triage: every finding gets a disposition (fix / defer + reason /
     reject + reason) in the decision log, in the decisions file
  -> fix loop, bounded rounds: fix findings batched, one engineer per owning
     area; every bug fix comes with a regression test; a fix of a medium or
     higher finding, or a redesign, gets a fresh reviewer, and the lead
     checks the rest
  -> [back to the user with options and costs: the same component draws
     medium or higher findings in two rounds running, 3 rounds are done with
     findings open, or, at any step, the change passes its expected size]
  -> [feedback skill, when millennium itself caused friction]
  -> final gates: the CI-equivalent run (every check, against the target
     branch, config required) plus the acceptance tests
  -> summary: criteria mapped to tests, the decision log, a checklist of
     what could not be run, commands for worktrees the lead could not remove
```

**Scope and size** (D3, 2026-12-25) are held by the skill, not by a gate. The
confirmed spec is the scope, and an addition is a follow-up by default: the
lead shows the user the change's size now and the size added. A change
expected to pass 500 lines is proposed as several, unless the user sets no
limit.

**The risk tier** (user decision U-1, 2026-12-05) is the spec's `Tier: low`
or `Tier: standard` line, proposed by the lead and confirmed by the user. A
change is `low` only when only trusted users reach it (one user, a LAN or
the local machine), it handles no secrets but its own credentials, no money
and no other people's data, it cannot lose data the user cannot recreate,
and its constraints name no scale beyond one client; otherwise it is
`standard`, the default. `low` drops the exploratory QA pass, and engineers'
and qa-tester's tests cover the criteria, the security requirements and the
error paths a trusted client can reach, testing input only an attacker would
send where a security requirement asks for it. Unit tests, coverage, the
threat model, the security review and the performance triggers are the same
in both tiers.

Reviewer output is structured JSON (severity, origin, `file:line`, evidence,
failure scenario, suggested fix) so findings can be triaged and logged
mechanically. The origin (`introduced`, `worsened`, `pre-existing`) sets the
default: pre-existing findings become follow-ups unless the change makes them
reachable or worse, and they do not block a reviewer's `approved` verdict.

## Parallel work

The tech lead splits a task across several engineer subagents when the parts
are independent, so development is not limited to one engineer.

- **Work packages with disjoint file ownership.** Every file has one owner;
  files several packages need go to one of them or to a last wiring package.
  Each package has its own slice of the spec, its acceptance criteria, and
  the list of paths it may change.
- **Contracts first.** When packages share an interface (a port, an API shape,
  a DTO), that interface is its own package, merged first, and the others
  build against it.
- **One worktree per engineer.** Each engineer is a separate subagent in its
  own git worktree, running in the background alongside the others.
- **Ownership is gated.** At merge time the engine checks each package's
  diff, from the commit its worktree was dispatched from, against the
  package's declared paths; a change outside them blocks, so two
  engineers cannot silently edit the same file.
- **Integrate, then review.** The lead checks each package on what its
  engineer changed since the worktree was dispatched (a worktree dispatched
  after other packages merged holds their changes too, which are not this
  package's to answer for). A failure goes back to the package's engineer
  with the findings; nothing is committed until every check passes. The lead
  merges the branches one at a time and runs the gates on the integrated
  result, which the review panel then sees once.
- **Judgement, with a cap.** Tightly coupled work stays with one engineer, and
  a concurrency limit keeps cost and machine load (parallel test suites) in
  check.
- **Exclusive resources run in sequence.** A package names any outside
  service, device or port only one package may use at a time; packages that
  share one run one after another. When the session's own model serves one
  request at a time, the lead starts one agent at a time.
- **Re-checks.** The spec lists the project's own verifications that a kind
  of change triggers ("changed model-facing text in `prompts/` -> run probe
  X"); each package, fix packages included, carries the ones its paths
  trigger, and the lead runs them before merging. One that needs a host this
  session cannot reach goes on the summary's checklist.

## Enforcement model

An agent with Bash on the same machine can, in principle, forge anything that
only an in-session hook checks, so enforcement is layered:

| Layer | Applies to | Does not apply to |
|---|---|---|
| **Plugin hooks** | Every Claude Code session with the plugin enabled, whether or not the tech lead is used, including every subagent's tool calls. They do nothing in a repo that is not opted in. | Sessions with the plugin disabled; other harnesses |
| **Sandbox and permission rules** | Every Claude Code session in the repo, plugin or not: they live in the project's `.claude/settings.json`, which `config apply` writes because plugins cannot ship settings. | Sessions with the sandbox off; commands the user approves to run unsandboxed; other harnesses |
| **Merge-time diff checks** | Every engineer branch the lead merges: ownership, protected paths (for example `tests/acceptance/**`), however the files were written | Changes that never go through the lead |

What each layer does:

1. **Hooks** give fast feedback, block an agent's stop while gates fail, and
   apply per-agent rules via `agent_type` (the engineer cannot edit acceptance
   tests, qa-tester cannot read source). Repeated stop attempts escalate to the
   user instead of passing (the `server-scripts` stop hook passes on the second
   attempt).
2. **The sandbox write-denies protected paths**: `.millennium/`, through the
   rule `config apply` writes, and `.git/config`, `.git/hooks` and Claude
   Code's own settings, which its sandbox protects by itself. Unlike hooks,
   this also covers files written through Bash. It lets an agent write its
   own worktree's `.git` file and `.git/worktrees/<id>` directory. A hook
   additionally denies Edit and Write, and shell commands its floor reads as
   writes, on the guard's protected paths for every agent, the main session
   included: `.millennium/`, the harness settings (`.claude/settings*.json`,
   `.pi/settings.json`), pi's `.pi/extensions/`, `.git/config` and
   `.git/hooks` (user decision U-6, 2026-12-05: they name programs git runs
   for the user outside any sandbox), and the files that choose which git
   directory, and so which config and hooks, git reads (user decision U-11,
   2026-12-05; see Protected paths below). Tool configs are held by the
   gates, not the sandbox or the guard.
3. **Merge-time checks** hold whatever path the files took.

Every Claude Code session in an opted-in repo loads the plugin: `config apply`
enables it in the project's `.claude/settings.json`, which Claude Code itself
protects from sandboxed agents. A user can still disable it in their own local
settings; that is a human choice.

Honest limits: a command the user approves to run unsandboxed is outside the
sandbox (the setup docs recommend disabling unsandboxed commands); a loosening
the user confirms without reading goes through; other harnesses get the
portable layers only (AGENTS.md, skills) until they offer comparable hooks.
pi offers them: its extension runs the hooks' layer, but pi has no sandbox,
so the second layer is missing there (see "pi" below).

Additional rules:

- **Opt-in per repository.** Hooks do nothing in a repo without a config; once
  one exists, everything fails closed. A config missing from the working tree
  while still tracked at HEAD blocks, so deleting it cannot switch the gates
  off.
- **One exit-status contract.** The engine exits 0 only for a pass (or a repo
  that is not opted in) and 2 for everything else, errors included. Claude
  Code hooks block only on 2 and treat 1 as non-blocking, so 1 is never used.
- **Git cannot be turned against the engine.** Hooks run outside the agents'
  sandbox, and a repository's own config can name programs git runs
  (`core.fsmonitor`, filter drivers, a remote's `uploadpack`). Claude Code's
  sandbox lets an agent write its own worktree's `.git` file and
  `.git/worktrees/<id>` directory, so the engine's own git calls are the
  boundary, and the guard (which denies agents' writes to `.git/config`,
  `.git/hooks` and the files that choose which git directory and config git
  reads, the common git directory's included; see Protected paths below) is
  defense in depth. Every git call runs without a shell, refuses
  revisions that look like options, and passes `-c core.fsmonitor=false`,
  `-c safe.bareRepository=explicit` (a directory laid out as a bare
  repository is not discovered; git 2.38 and later),
  `-c alias.remote-%.command=`, `-c core.useReplaceRefs=false`,
  `GIT_ALLOW_PROTOCOL=%`, `GIT_NO_LAZY_FETCH=1` and
  `GIT_NO_REPLACE_OBJECTS=1`. A partial clone fetches missing objects,
  running the remote's programs, and the repository's config decides what
  makes a remote a promisor (`remote.<r>.partialclonefilter` alone does), so
  the engine does not try to recognise one: git's documentation makes a set
  `GIT_ALLOW_PROTOCOL` behave as `protocol.allow=never` with only the
  listed protocols allowed, overriding the config. The list cannot be
  empty: git splits an empty value into the list of one empty name, which
  allows the remote helper named `` (an empty `remote.<r>.vcs`, or a `::x`
  URL), run as `git remote-` and so answered by a repository alias
  `alias.remote-` (review round 3, R3-SEC-1). Nor can it be a word, since
  `remote.<r>.vcs` names any helper and `alias.remote-<word>` answers it.
  It holds `%`, which names no helper git ships and which, before git
  2.54, git refuses in an alias key (user decision U-16, refining U-15).
  Git 2.54 added aliases written as sections, `[alias "remote-%"]` with
  `command = ...`, which can name `remote-%` (release blocker REL-1), so
  every call also sets `alias.remote-%.command` to empty (U-20):
  command-line config wins over the repository's and reaches the git
  processes git starts, and git refuses to run an empty alias; older gits
  ignore it. No call can use a transport the repository can reach, on
  every git (U-15, replacing U-13's partial-clone rule);
  `GIT_NO_LAZY_FETCH` (2.45) stops the fetch before it starts, and below
  2.45 the allowlist and the alias override are the only barrier. `Open` asks git its version, then runs
  one `rev-parse` for the absolute git
  directory, common directory and top level (`--path-format=absolute`,
  2.31; an older git is asked for the top level, then, there, for the two
  directories, each joined to it when relative), and every later call sets
  `GIT_DIR`, `GIT_COMMON_DIR`, `GIT_WORK_TREE` and `GIT_INDEX_FILE`, the
  worktree's own index, to them, so a gitfile or `commondir` file rewritten
  mid-run cannot point git at another git directory and its config, and an
  inherited `GIT_INDEX_FILE` — a git hook sets one — points git at no
  other index. Only the two working-tree diffs read files
  through filters; every other call (`rev-parse`, `ls-tree`, `cat-file`,
  `ls-files`, `worktree list` (only for a common directory not named
  `.git`), `hash-object --stdin`) reads objects, the
  index or the worktree records alone, and never lists the config, so
  whether a repository is opted in (its config file, and `ls-tree` for one
  removed while still tracked) is told on any git and any git config, and
  a repository that is not opted in is never blocked by either (SR-30).
  For the diffs, with the locations pinned, the engine lists git's
  config once (`git config --null --get-regexp '^filter\.'`), splits each
  `filter.<driver>.<var>` key as git does (section to the first dot,
  variable after the last), and
  gives every driver empty `clean`, `smudge` and `process` and
  `required=false` through `GIT_CONFIG_COUNT`/`KEY_n`/`VALUE_n`, after any
  inherited entries: `-c` would split a driver name holding `=`. Refusing
  repositories with filters would lock out git-lfs, nbstripout and
  git-crypt, so they are neutralised instead, and a filtered file may show
  as changed with every line new (user decisions U-10, U-12, 2026-12-05):
  noise, never a missed change. A key without a driver, a listing error,
  more than 100 drivers, a driver name over 1 KiB or more than 64 KiB of
  overrides in all blocks the diffs: each name goes into four environment
  variables, and past a system's limit git would not start, with a message
  naming no config entry. Both working-tree diffs pass
  `--ignore-submodules=dirty`, so git starts no `git status`, with its own
  config, in a nested repository. Diffs also pass `--no-ext-diff` and
  `--no-textconv`; no pager runs (stdout is a pipe), no hook runs, and
  `cat-file` and `hash-object` run without `--filters` or a path. The
  engine needs git 2.31 (`GIT_CONFIG_COUNT`) for the diffs, and an
  opted-in repository on an older git, or on one whose version cannot be
  read, blocks: `LoadConfig` asks the repository port's `Supported` once a
  config is found (SR-27). One gap stays open (user decision U-14, 2026-12-05): the config
  is listed once, and git reads it again on every later call. When the
  repository's config sets `extensions.worktreeConfig` (`git
  sparse-checkout` sets it), git also reads a linked worktree's own
  `.git/worktrees/<id>/config.worktree`, which Claude Code's sandbox lets
  that worktree's agent write. A filter driver of a new name that a
  background process adds there between the listing and a diff, assigned
  by `.gitattributes` to a file git reads from the working tree (edited,
  or only touched), is not neutralised, and its program runs outside the
  sandbox. The guard denies the file by name, but a shell command that
  builds the path when it runs gets past it; under pi, which has no
  sandbox, that holds for any config file git reads. The planned follow-up
  closes the filter class by construction: the engine reads working-tree
  files itself, and git reads only committed objects.
- **The gate sees the real change** (`docs/specs/gate-sees-real-change.md`,
  closing the mark and replacement half of TM2-11). Ordinary git commands
  the guard allows can empty or falsify what the gates read:
  `git replace` rewrites what a base, tree or blob resolves to;
  `git update-index --assume-unchanged` and `--skip-worktree` mark a
  tracked file so git ignores its changes and `git add` skips it; an
  inherited `GIT_INDEX_FILE` points the engine at an index the agent
  prepared; a `-diff` attribute leaves the changed-lines diff no lines.
  Every git call refuses replacements, by the variable and the `-c` alike:
  git 2.31 reads `core.useReplaceRefs` after the variable, and a
  repository's config can set it true (E-12), so only the command line
  beats it there, and both are set for every git the engine runs. Every
  call after `Open` names the worktree's own index; Go's os/exec removes
  duplicate variables keeping the last value, so an inherited
  `GIT_INDEX_FILE` is ignored (SR-4). The changed-lines diff passes
  `--text` (SR-2). `Changes` lists the index's marks in one
  `git ls-files -v -z` (E-9: 4 ms on 20,000 files) as `ChangeSet.Hidden`:
  git's tag marks the bits an entry carries on the cached tag — `H`
  cached, `h` assume-unchanged, `S` skip-worktree, `s` both bits (a
  skip-worktree gitlink gets `S`, and one carrying both bits gets `s`),
  and `M` (unmerged) hides nothing, git refusing to mark one, its diff
  still listing the path and resolving the conflict clearing the mark; any
  other tag is an error rather than a guess (SR-3). A skip-worktree mark
  hides unless sparse checkout is on and nothing is on disk at the path;
  a file carrying both marks always hides, since the assume-unchanged bit
  does (SEC-1). `core.sparseCheckout` read with `--bool` so git parses it
  and a value it cannot read blocks: an ordinary sparse checkout passes
  (E-7), and a marked file deleted under it stays in the index and a commit
  keeps it, the accepted cost (D2). `RunGates` and `CheckScope` refuse the
  marks as an error, not a finding, so no config switches the check off;
  the gates let the config's excludes through and `scope` refuses every
  mark (AC-4), and a repository that is not opted in is never refused,
  `Changes` never running for one (SR-7). The message names at most ten
  files and counts the rest, quotes every name, and shows fixed commands
  naming `<file>` rather than any real name, so a name holding a command
  substitution cannot run from it (T7), and says the mark may be the
  user's own: ask before clearing it, and do not commit that file (T8).
  The limits — a base given by name, a marked file deleted under sparse
  checkout, and `core.ignoreStat`, which makes git itself set the
  assume-unchanged mark and set it again — are documented in
  `docs/checks.md`.
- **Hooks run only trusted tools** (`docs/specs/hook-runs-only-trusted-code.md`,
  closing PATH-1 and PATH-2). Hooks run the engine outside the sandbox with
  the user's rights, and an active virtualenv, `npm run` and `npx` put the
  repository's own folders first on `PATH`, so a planted `git` or a `.pth`
  file of a repository virtualenv ran from the hooks (E-1). The engine now
  tells trusted tools (`git`, `go`, `gofmt`, `node`, the helper's Python,
  `bash`, `shellcheck`: they read or check code, in every tier) from
  project tools (the test suites, mypy, `npm`: they run the project's code
  by purpose, in the full tier only, found on and given the user's `PATH`).
  `toolpath.Tools` is the one resolver of trusted tools: it takes a copy
  from `PATH` only when neither its `PATH` folder as written nor any link
  on the way to the file lies in an agent-writable folder (the session's
  folder, `CLAUDE_PROJECT_DIR`, the repository's working tree, its main
  checkout and every worktree), compared by identity (`os.SameFile`) so
  links, letter case and short names hide none; ignores relative and empty
  entries; and starts the tool by absolute path with a `PATH` of the
  folders left (on Windows also `NoDefaultCurrentDirectoryInExePath=1`).
  Git is the first program a hook runs and the one that says where the
  repository is, so `gitrepo` works the folders out from files alone,
  before git first runs, as git finds a repository (the nearest `.git`
  entry at or above the event's cwd, the engine's own directory and
  `CLAUDE_PROJECT_DIR`, each opted-in repository around the project, the
  main checkout and the records under `.git/worktrees/`) (SR-1). Git's
  answer adds no folder: it must agree, by identity, with the repository
  found from files, or the repository is refused as moved (SR-23). The root of a file
  system never counts, since it would leave no tool to trust; outside any
  repository with no git to trust, a hook passes, unless `GIT_DIR` or
  `GIT_WORK_TREE` is set. The helper's Python runs with `-I -S`: `-I` alone
  still runs a virtualenv's `.pth` files and an editable install's
  `sitecustomize.py` (SR-7). A Python found only in the repository's
  `.venv` blocks (U-5). A tool found only where agents write blocks with
  `tool-missing` naming where it is and why; for git every hook blocks.
- **One starter for every program** (SR-22 to SR-22d, U-21, U-24). A
  named pipe an agent leaves where a program reads held a hook until the
  harness gave up, and the agent stopped unchecked (H-1, H-2). Every
  program the engine runs starts through `infrastructure/starter`, a
  package of its own because project tools (`testrunner`, mypy, `npm`,
  `go test`) are not `toolpath`'s, and gitrepo, toolpath and the gates'
  adapters all use it; `toolpath.Tools.Program` is a trusted tool through
  it. `starter.Command` gives the program a limit (10 minutes, the CLI
  cap, unless the context ends sooner; suites set 15), stdin the null
  device and never the engine's stdio; on Linux and macOS its own process
  group, killed whole at the deadline, and a wait delay of 2 s for output
  a process outside the group holds; on Linux `Pdeathsig=SIGKILL`. A
  group is signalled only while its leader is not reaped (Linux waits
  with `waitid(WNOWAIT)`, macOS with a kqueue exit event, before exec
  reaps), and what is left of it is killed when the leader exits. Its
  `Wait` decides how the run ended before any status is read: a deadline
  is a `*TimeoutError` naming the program, its arguments and the special
  files found with `Lstat` alone among its folder, arguments, the ignore
  files on their way and git's own files (SR-22g); a stop is a
  `*StoppedError`; a signal a `*SignalError`, which wraps no exit status,
  so a killed `mypy` no longer passes. `starter.KillAll` kills every live
  group, refuses new programs and says what it killed: `main` calls it
  before exit, and so does the hook watchdog. On Windows only the program
  is killed (no job object yet, U-24). The helpers start with the run's
  context and give each request the smaller of 60 s and what is left of
  it. gitrepo's `gitCall` runs git through `toolpath.Tools.Program` too,
  and keeps git's stderr, which `openError` reads for "not a git
  repository", only from a git that exited by itself; its `Inputs` name
  the files git reads in the git directory and the common directory,
  apart in a linked worktree, the paths after `--`, and the `.gitignore`
  and `.gitattributes` in each folder from the root down to the folder git
  runs in and to each of those paths (MR-3: built from the path text, with
  no file system access on a normal run). A git call that walks the
  working tree (`status`, `ls-files` listing untracked files, a diff of
  the whole tree) also names the root as one of its `Inputs.Trees`
  (CR-5), so an ignore file anywhere in it is found; the tree's listing is
  bounded, which is why the ignore files on the way are named as well. A
  `git version` stopped at its deadline or by a signal is that call's
  error, never an older git (QT-1). A tool that loads
  whole packages or a project names the folder it loads as one of its
  `Inputs.Trees` (goenv's go commands, buildtools' tsc, mypy and npm):
  only on a timeout, the probe lists those folders and the ones below
  them through `strictfile`, skipping what the program skips
  (`Inputs.Skip`: the go command's and tsc's folders by default, `.git`
  alone for git's walks, round 4's CR-3) and following no link, within
  the probe's 4,096 looks and a second, so a named pipe left as a `.go`
  file go vet loads is named at no cost to a normal run.
  A static test
  allows `os/exec`'s `Command`, `CommandContext` and `Cmd`, and the other
  ways to start a process, nowhere else.
- **Hook budgets and the watchdog** (SR-22a, SR-22f). Each hook has a
  budget below its harness timeout (`cli.hookBudgets`: `PreToolUse` 20 s,
  `Stop` and `SubagentStop` 540 s, `SessionStart` and `SubagentStart`
  100 s, any other event 20 s); a unit test reads `plugin/hooks/hooks.json`
  and `pi/src/engine.ts` and keeps each 10 s, 60 s and 20 s below its
  timeout. The hook's context ends 5 s before the budget (`answerTime`:
  the starter's wait delay and the work after it), so a program that does
  not finish is stopped in time for the hook to answer itself, with what
  it found: a hook whose context reached its deadline gives the event's
  out-of-budget answer whatever its work returned, since a timeout is
  never an answer. At the budget a watchdog, a timer independent of that
  context, answers if the hook has not, even when the engine is stuck in
  its own work: it kills every live group (`starter.KillAll`, wired by
  `main`), names what was running as a timeout does, and exits. Its answer
  and the hook's go through one writer: the hook makes its answer in
  memory, the first to claim the answer writes it to the real stdout and
  stderr, and a hook that lost the claim waits for the watchdog's exit.
  The out-of-budget answer is the event's own: the guard denies; a Stop
  is decided as one whose gates did not pass, with the attempt it was
  counted as, so the fourth escalates; a briefing fails with exit 2 as on
  any engine failure. A Stop out of budget is not decided by its own
  work, which would reset the count of one whose gates passed late. The
  policy is the hook protocol's, so it lives in `interface/cli`; `main`
  only wires `starter.KillAll`, `os.Exit` and `SIGHUP`, which ends the
  engine as `SIGTERM` does.
- **A Stop is counted after 10 s** (SR-22f to SR-22f6, user decision
  U-29). Counting every Stop as it started wrote and
  removed a counter file on every passing Stop, against U-12. A Stop is
  now counted once it has run 10 s (`cli.countAfter`, a timer measured
  from the hook's start on the monotonic clock, injected in tests) or when
  it blocks, whichever is first: a Stop the harness kills, or the budget
  ends, after 10 s still counts, and one that passes sooner writes
  nothing. `usecase.StopCount` holds one Stop's count: the timer's
  `Count` and the decision (`Decide`) take one lock, so a Stop is counted
  at most once, a pass that finds a count being written waits for it and
  removes it, and a decided Stop's timer writes nothing. At the budget the
  watchdog decides with `DecideNow`, which takes the lock only if it is
  free and writes nothing: a Stop not counted by then is blocked with the
  JSON block answer and exit 0, saying it could not be counted, never
  exit 2 alone (QT-2). A counter that cannot be read or written blocks
  only a Stop that checked an opted-in repository, or one that could not
  be checked, uncounted; a Stop with nothing to check never touches the
  counter (CR-2). The store reads a counter with `strictfile.ReadRegularIn`
  through its `os.Root` (no final link, no wait on a special file), and
  `Reset` creates no folder. A panic anywhere in the Stop's path once the
  event is read (finding the session, checking, deciding, answering) is
  an engine bug answered as a run that could not decide, counted and
  blocked; one before counting began begins it (CR-4, round 4). An
  uncounted Stop's advice follows its cause: the state folder only when
  the store failed, "stopping again retries" when the budget ran out
  first (CR-5, MR-9).
- **The repository is the one found from files** (SR-23, U-22, U-26).
  `core.worktree`, `GIT_WORK_TREE` or `GIT_DIR` made git check a copy, or
  run in a folder of the attacker's choosing. `gitrepo` finds the
  repository from files first (the nearest `.git` entry at or above the
  directory git runs in, its gitfile and `commondir` followed as git
  does), and accepts git's `--show-toplevel`, `--absolute-git-dir` and
  common directory only when each is, by identity, what the files lead
  to; from then on every call names the root it walked itself as
  `GIT_WORK_TREE`. A mismatch blocks only a repository opted in by its
  committed or local config. `GIT_DIR` or `GIT_WORK_TREE` set in an
  opted-in repository blocks with U-26's message, also when git fails
  with them set (QT-3), naming the variable and how to start the session
  without it.
- **The session's project, always** (SR-24 to SR-24f, U-25; user
  decisions U-28 project always, U-31 fix T3 and T4 now, U-32 accept the
  block message, U-33 never swap, U-34 the walk to the root and pi).
  Three rounds of findings
  showed that deciding which repository a hook checks by comparing the
  working directory with the project (inside it, nested in it, a
  submodule of it) could always be got around: a fake submodule, another
  letter case, a working directory outside the project. Hooks now check
  the session's project wherever the agent works. `gitrepo.FindSession`
  finds, from files and before git runs, the project (the nearest
  repository at or above a validated `CLAUDE_PROJECT_DIR`, plus every
  opted-in repository around it, T3) and the working directory's own
  repository; any folder from there up to the root that holds the config
  but no `.git` is the session's problem, which blocks every hook (T4).
  The walk goes past every `.git` it meets, so `git init` in the
  session's folder plus a renamed `.git` above it hides nothing (U-34).
  Without `CLAUDE_PROJECT_DIR` (pi) the hook's cwd, which pi fixes at the
  session's folder, is the project's folder for these rules (U-34).
  `usecase.CheckSession` combines the repositories' answers: every one of
  the project's repositories is asked, then the working directory's own
  when it is another one; a call any guard denies is denied, and a Stop
  passes only when every kept run passes (a repository not opted in adds
  nothing). No repository ever takes the project's place, and SubagentStop
  is decided as Stop is (U-33). A swap for a subagent's own worktree
  (U-30) drew a high finding in round 4: a folder whose `.git` is a hard
  link or symlink to a real worktree's passed its record check, and an
  agent could move into another agent's real worktree; binding the swap to
  the agent would rest on unverified harness behaviour, so it was removed,
  with its read of the worktree records on every hook. The cost the user
  accepted: a subagent in its own worktree is blocked by failing work left
  in the main checkout, as any agent elsewhere is (U-32), and each of its
  Stops runs the project's gates as well. The guard is never substituted.
  No path text and no submodule recognition decide anything. A failing run
  of the project while the agent works in another repository, or none, is
  headed as the session's project, with the agent's duty and the user's
  way out (U-32); the trade-off the user accepted is that failing work in
  the project blocks agents elsewhere in the session up to 3 times each.
  The CLI acts on its own folder's repository only and never walks
  (SR-24e).
- **Hooks run only genuine TypeScript** (T34, user decision U-1,
  2026-12-14). A planted `node_modules/typescript` ran from the hooks (E-1),
  and even a genuine compiler run in place loads modules from the
  `node_modules` above it (`source-map-support`, E-4). Node's permission
  model is no boundary (E-5) and an OS sandbox would be two untested
  policies that cannot stop a planted compiler from faking a pass (option
  B), so the engine embeds the size and SHA-256 of each file it reads or
  runs of every stable release from 4.0 to 6.0.3
  (`tsrelease/releases.json`; no later release has the classic API, so
  the list is nearly closed), reads the version from `package.json` as
  data, hashes the project's files byte for byte, and runs its own copy of
  exactly those
  files, kept in `$CLAUDE_PLUGIN_DATA/typescript`, else the user cache
  directory, never where agents write and never in a temporary folder,
  since a hook may inherit the sandbox's `TMPDIR` (U-16): when neither can
  be used, the TypeScript checks block with one message naming each place,
  why and what to set (AC-2, SR-12). The copy is built beside its place and
  renamed, and hashed again before every run (SR-4). Node runs the copy behind a module guard
  that loads only Node's built-ins and the files allowed, without
  `NODE_OPTIONS`, `NODE_PATH`, `NODE_ENV`, `TS_ETW_MODULE_PATH`,
  `NODE_COMPILE_CACHE` and `NODE_COMPILE_CACHE_PORTABLE`, and with
  `NODE_DISABLE_COMPILE_CACHE=1`, since a compile cache cannot be checked
  and a planted entry runs code (SR-5, U-15); the scripts node runs are
  files beside the copies whose hash node checks before it runs them,
  since the analyzer does not fit a Windows command line. `tsc` gets
  `--incremental --tsBuildInfoFile <private file> --generateTrace null`
  (4.1 and later), so it writes nothing where `tsconfig.json` says and
  trusts no build-info file of the repository (T-4, T-5, SR-6); the
  private file is new for each run, in an owner-only folder of its own
  beside the copy, removed after the run, so no type check depends on what
  an earlier run left (SR-12, SR-12a, U-19): a kept file hid errors under
  `assumeChangesOnlyAffectDirectDependencies`. No build-info file at all
  (`--incremental false`) was rejected: a `composite` project refuses it
  unless `--composite false` is passed too, which drops the errors only
  `composite` reports (TS6307) and turns `declarationMap` into an error
  (TS5069). The list
  is data made by `scripts/typescript-releases.sh` from the npm registry:
  each release only with a registry signature by one of npm's public keys,
  pinned in `tsrelease/maker/keys.go` and never fetched, and with its
  archive's integrity hash; the key that expired on 2025-01-29 counts only
  for releases published before that day; archives are read in memory and
  nothing in them runs (SR-10). Approving a patched or unlisted compiler
  through the config was rejected: the closed list makes it unnecessary.
- **mypy runs in the full tier only** (U-3). mypy imports the plugins the
  project's config names, and no option turns that off alone (E-6), so the
  fast tier never starts it, and every fast-tier report names it as not
  run (`domain.ToolsNotRun`, `notRun` in JSON), so a pass is not read as
  type-checked.
- **The launcher's own tools** come only from fixed system folders
  (`/usr/bin`, `/bin`, `/usr/sbin`, `/sbin`, `/usr/local/bin`,
  `/run/current-system/sw/bin`, `/mingw64/bin`, `/clangarm64/bin`), never
  from `PATH`, where a planted `sha256sum` would vouch for a planted
  engine (SR-9); the engine gets the user's `PATH` unchanged.
  `MILLENNIUM_CODE_QC` must be the absolute path of an executable regular
  file, never looked up.
- **The Go caches are the user's.** Hooks run outside the sandbox with the
  user's caches; agents inside it have a read-only home, where the go
  command cannot write its default caches. Before the first Go tool of a run,
  and only then, the engine asks `go env GOCACHE` (so `go env -w` counts) and
  probes the location by creating and removing a file of a random name with
  `O_EXCL` there or in its nearest existing ancestor (mode bits lie under
  Seatbelt and on drvfs); when that fails, no Go tool runs and the `go-cache`
  finding gives the export line that points the caches at the session's
  `TMPDIR`. The engine sets no cache variable for the Go tools it runs,
  only the trusted tools' `PATH` (above) and the pinned toolchain's
  `GOTOOLCHAIN=local` and `GOROOT` (below): a redirect to a shared temporary
  directory would have needed seven security requirements of its own (user
  decision U-5, 2026-12-05). `-mod=readonly` goes on the command line,
  where it wins over `GOFLAGS`, rather than replacing the user's
  `GOFLAGS`.
- **Hook-owned state** (stop-attempt counters, gate results) lives in
  `${CLAUDE_PLUGIN_DATA}`, outside the sandboxed Bash tool's writable area;
  `MILLENNIUM_STATE_DIR` overrides it (pi sets it), and without either the
  user cache directory holds it. The last fallback, `millennium-state` in
  the shared temporary directory, is created owner-only and used through
  the opened directory, and only when it is the user's own directory, not
  a link, writable by no one else; on drvfs, which shows 0777, and on
  Windows, whose owners and ACLs the engine does not check, it blocks with
  the `MILLENNIUM_STATE_DIR` fix (SEC-1).
- **Test reports** (Go coverage profiles, the Python helper's report) go
  in a fresh directory per run under the plugin's data directory, else the
  user cache directory, else the temporary directory, removed on every
  return path, and are read only as regular files of at most 256 MiB, never
  through a link or a FIFO (SEC-2). A same-user process that can write that
  base, or Go's work directory, can still forge coverage: documented in
  `docs/checks.md`.
- **GOFLAGS allowlist.** `GOFLAGS` reaches every Go tool the engine runs,
  test flags included, so before the first one the engine checks it, from
  the environment and `go env -json` (`-json` makes go env refuse `-u` and
  `-w`), against an allowlist in `domain` (vendoring, build tags,
  reproducible builds, `-count`, `-p`, `-a`, `-timeout`); anything else
  blocks with `goflags` (F1a-2).
- **GOENV file settings that choose programs** (TM-P2). The GOENV file
  (`go env -w`) outlives the session that wrote it, and its `GOROOT`, `CC`,
  `CXX`, `AR`, `FC`, `GCCGO`, `PKG_CONFIG`, `GOCACHEPROG`, `GOAUTH`,
  `CGO_*FLAGS` and `CGO_*FLAGS_ALLOW` make `go vet` and `go test` run a
  program with the user's rights. Before them, the engine compares each,
  read with `GOTOOLCHAIN=local` and the name unset in the environment,
  with its default (`GOENV=off`), and blocks with `goenv-file` and one
  `go env -u` line (prefixed with the default `GOROOT` when `GOROOT` is
  among them, since go refuses to run while the file names a missing one).
  Finding out starts no program but go (SR-8): the calls name a C compiler
  that cannot exist, below the trusted go's own file, and `PKG_CONFIG` and
  `CGO_*FLAGS`, which go env works out by running the compiler and opening
  the build cache, are asked for only once the rest are clean and the
  cache is writable. A value in the environment is the user's and passes;
  `$GOROOT/go.env` is not read apart, and a setting newer Go adds is
  unknown until the list grows (U-10).
- **Pick, then pin Go's toolchain** (T-16, user decision U-7, 2026-12-16;
  AC-16, SR-11a to SR-11f). A `go.mod`, `go.work` or `GOTOOLCHAIN` asking
  for another Go makes the go command run a `go1.X` from `PATH` (a planted
  `.venv/bin/go1.99.0` ran, E-8) or download one into the
  module cache, where a GOENV file's `file://` `GOPROXY` with `GOSUMDB=off`
  ran an unverified one, and a planted unpacked tree beside its genuine
  `.ziphash` ran too. Always running with `GOTOOLCHAIN=local` was rejected,
  since it breaks projects that rely on switching. So, once per run at the
  first `go vet` or `go test` (never in the guard), the gates' Go
  preflight, after its GOFLAGS, GOENV-file and cache checks, checks the
  trusted go, run with `GOTOOLCHAIN=local`: it must be a release of go1.23
  or newer; its `GOMODCACHE` must be absolute and pass SR-2, the finding
  naming where it was set (environment, GOENV file, GOPATH from either, or
  GOPATH's default) (SR-11b, T-17); and the GOENV file's `GOTOOLCHAIN`
  must not pick an older release than the trusted go, with the fix line
  `GOTOOLCHAIN=local go env -u GOTOOLCHAIN`, since a bare `go env -u` would
  itself switch (U-8, T-21). These hold for the whole run, so they block
  once per gate under `go-toolchain` (MR-1), not once per module; the
  preflight's answer is a `domain.GoRun`, which `go vet` and `go test`
  must hand to the pick, so no pick can run before the checks pass. A
  Go version is compared as the go command reads a toolchain name: a
  release with any suffix after `-`, a space or a tab (a vendor's or a
  distribution's build, `X:` experiments) counts as that release (CR-1).
  Then, per folder and once
  per run, the trusted go picks: `go env -json GOROOT GOVERSION` in the
  folder with the filtered `PATH`, the user's `GOTOOLCHAIN`, `GOSUMDB`
  forced to sum.golang.org unless its first field already names it (by
  name, the google.cn alias or its verifier key; another key would verify
  checksums of its owner's choosing, T-16b), `GOPROXY` empty read as
  `off` and a single `file://` entry given `,off`, which keeps the check
  on (T-16a), and `GIT_HTTP_USER_AGENT` and the
  `GOTOOLCHAIN_INTERNAL_SWITCH_*` variables removed (T-16c) (SR-11c). The
  output is accepted only as exactly those two keys, bounded, an absolute
  clean GOROOT, a release name, and `<GOROOT>/bin/go` (exactly
  `bin\go.exe` on Windows, so `PATHEXT` adds nothing, T-25) passing SR-2
  (SR-11d). `go vet` (filtered `PATH`) and `go test` (the user's) then
  run that file by absolute path with `GOTOOLCHAIN=local` and its own
  `GOROOT` (T-20, SR-11e); every other `go env` runs the trusted go with
  `GOTOOLCHAIN=local`. A toolchain no verified copy of which can be had
  blocks with the version, who asked (`go.mod`, `go.work`, `GOTOOLCHAIN`
  in the environment or the GOENV file) and the fixes: go online once,
  `go install golang.org/dl/go1.X@latest && go1.X download`, or a
  sum.golang.org mirror in `GOSUMDB` (SR-11f, T-23); with `GOTOOLCHAIN` in
  path mode, which never downloads, the install line only, and a copy on
  the user's `PATH` that lies where agents can write is named with where
  and why (QT-1). A per-folder finding is `tool-failed`. Cost: one go
  process per Go folder and one per run, the trusted go's version and
  checksum settings coming with the preflight's first `go env`, about
  10 ms per Stop hook on one module. A module cache outside the
  repository that sandboxed agents may write stays a documented limit,
  with a follow-up (U-9), and an air-gapped `file://` mirror with
  `GOSUMDB=off` no longer supplies toolchains.
- **Config integrity.** The engine verifies that tool configs have not been
  weakened (required tsconfig strict flags present, lint thresholds unchanged)
  rather than trusting them.
- **Suppressions need a reason.** New `eslint-disable`, `@ts-ignore`, `nosec`,
  `# type: ignore`, `//nolint` and similar comments are blocked unless they carry
  a written justification, and every one is listed in the summary. A
  suppression is matched where its tool reads it: most tools read comments,
  but Node's test runner reads `node:coverage` directives from the raw lines
  of a TypeScript file, strings and template literals included, so those
  are matched on raw lines (`domain.NodeCoverageFindings`).

## Changing the rules: proposals and `config apply`

Agents can draft configuration but never make it effective.

```
/millennium:init-project or /millennium:adopt-project
  -> the engine discovers the project; an agent drafts millennium.proposal.json
     (an unprotected, git-ignored file that does nothing by itself)
  -> the user runs: millennium-code-qc config apply
       validates the proposal, shows the diff, and lists every change that
       loosens the rules (a convention removed, a check disabled, a language
       dropped) before asking for confirmation
  -> protected files are written: the config, the AGENTS.md section, the
     project's .claude/settings.json (plugin enabled, sandbox and permission
     rules)
```

`config apply` writes protected paths, so it fails inside an agent's sandbox;
it works from the user's own terminal and from Claude Code's `!` prefix. Dependency approval records in `.millennium/deps/` use
the same path.

**Disabling a check needs a reason (built).** A config may switch a check off
only with a written reason, and every report lists the disabled checks with
their reasons, so nothing is silently off:

```json
"disable": [
  { "check": "complexity", "reason": "upstream style; 80-line handlers are the norm here" }
]
```

A disable can be limited to paths, so a local convention that conflicts with
one rule does not cost every other check on those files (as `exclude` would)
or leave a finding open: `{ "check": "shell/strict-mode", "paths":
["tests/**"], "reason": "..." }`. It hides only that rule's findings about
files the paths match as whole paths (not, as with `exclude`, anything inside
a directory whose name matches, which an agent could create to escape a
check); a finding about no file stays. Per-rule exceptions
live in the config, which the user applies, rather than in inline waivers an
agent can write: `config apply` lists each newly covered path, or a rule
widened to everywhere, as a loosening. Inline waivers stay limited to
`secret` and `banned-construct`, where the exception is about one line.

## Adopting an existing project

`/millennium:adopt-project` (built) onboards a project that already has code:

1. **Mode:** committed (`.millennium/config.json` in the repo, for projects the
   user owns) or local (see below).
2. **Discovery (engine, deterministic):** `millennium-code-qc discover` reports module
   roots (`go.mod`, `package.json`, `pyproject.toml`, `setup.py`,
   `requirements.txt`), code and test files per language, React use, code
   outside any module, and how many files each pack's default layout already
   places in a layer. It reads file names and `package.json` only, and drafts
   a proposal that is validated as a config.
3. **Matching:** the agent confirms fits with `config explain`, maps layers
   onto a differing layout with `layers` overrides, or leaves a module without
   a convention, with a reason. (Drafting whole custom packs, an import graph,
   and running a project's own lint commands through the gate are not built.)
4. **Review and apply:** `millennium-code-qc audit --proposal <file>` shows what the
   rules find in today's code without applying anything; the user reviews it
   and runs `millennium-code-qc config apply`. `/millennium:init-project` is the same flow for
   a new project, with an optional layout skeleton.

**Existing code does not block adoption (built).** Gates look at what a change
touches: new code meets every rule, existing functions that are modified must
not get worse (longer, deeper, more complex), and only new imports are held to
the layer rules.

**Auditing existing code (built).** `millennium-code-qc audit [--path PATH]` runs every
check over existing code with no allowance for code that was already over a
limit, and summarises findings per rule. It is the starting point for
refactoring: the tech lead turns the report into work packages for parallel
engineers, and the existing-code rule keeps each improvement from slipping
back. Hooks never run it.

**Local mode, for projects the user does not own (built).** The config lives on the
user's machine at
`<user config dir>/millennium/projects/<repo-key>/config.json`, not in the repo
(not the plugin's data directory, which an uninstall deletes).
`<repo-key>` derives from git's common directory, so every worktree of a repo
(including parallel engineers') resolves to the same config. A committed config
always wins over a local one. Agents cannot write there; only the user creates
or changes it, with `millennium-code-qc config apply --local`. Local mode is not
shared across machines; `millennium-code-qc config export --local` and applying the
export elsewhere move it.

## Monorepos: components (built)

Agreed over per-directory configs: one root file keeps the whole policy in one
place to review and protect, and a pattern such as `services/*/api` covers new
services automatically, where a forgotten per-directory file would leave a new
service unchecked. Nested overrides can be added later without breaking
existing configs. `millennium-code-qc config explain <file>` shows which component,
layer and limits apply to any file.

A config can list components, each mapping paths to languages, conventions and,
where the layout differs from the pack's default, layer paths:

```json
{
  "version": 1,
  "components": [
    { "paths": ["services/*/api"], "languages": ["go"],
      "conventions": ["clean-architecture"] },
    { "paths": ["services/identity/api", "services/ai-agent/api"], "languages": ["typescript"],
      "conventions": ["clean-architecture"] },
    { "paths": ["services/kokoro-tts/app"], "languages": ["python"],
      "conventions": ["clean-architecture"],
      "layers": { "domain": ["*/domain.py"], "application": ["*/service.py"] } },
    { "paths": ["services/game-dashboard", "services/porto-webapp/web"], "languages": ["typescript"],
      "conventions": ["react-feature-based"] },
    { "paths": ["services/websearch/api"], "languages": ["go"], "conventions": [],
      "reason": "older flat package, not the template" }
  ],
  "exclude": ["**/node_modules/**", "**/dist/**"]
}
```

- Every changed file belongs to exactly one component; the most specific path
  wins, and two equally specific matches are a config error, not a guess.
- Layer paths are relative to the component root.
- A file outside every component still gets the checks that apply to any code
  (secrets, suppressions, TODOs, dependencies), but no convention rules.
- A single-project repo keeps top-level `languages` and `conventions` and no
  `components`.

## Gate engine

### Language: Go, stdlib only

The engine runs on every user's machine, so its runtime is a hard requirement
for every user regardless of project language.

| Option | User must install | Problem |
|---|---|---|
| Bash | Nothing on Linux/WSL | macOS ships bash 3.2 (no `mapfile`, no associative arrays); no JSON parsing without jq; hard to keep readable and tested |
| Python | Python 3.11+ | Not preinstalled on Windows or current macOS |
| Node | Node | Claude Code's native installer no longer requires it |
| **Go binary** | **Nothing** | Must be built and distributed per OS/arch |

Most checks parse structured data (JSON config and hook input, lockfiles,
source code, coverage reports, registry responses); in Bash that would need
extra tools such as jq and curl on every machine, or the security-sensitive
logic written three times in each project's runtime. Go compiles to one static
binary with no runtime, and its standard library parses Go source natively.

### Engine design: analyzers and packs

The engine separates two concerns, so new languages and conventions are
additions, not rewrites:

- **Language analyzers** turn code into facts: imports per file, functions with
  length, nesting and cognitive complexity, comments, calls, and the file's
  runtime code (the lines that hold runtime tokens, and a SHA-256 digest of
  the runtime token sequence), which the tests gate uses so that comments,
  whitespace and erased TypeScript types need no test and no coverage. Each
  language's own scanner or compiler classifies, erring toward runtime: Go's
  `go/scanner`, the TypeScript compiler's comment-free `transpileModule`
  output and source map (plus the syntax it can drop that still runs, such
  as value imports and `const enum`), and Python's `tokenize`. Runtime facts
  are known or unknown; unknown (an analysis failure, a helper answer
  without them, content a helper cannot number as git does) counts every
  line as runtime and every file as changed. Runtime facts are computed
  only on request (`port.RuntimeAnalyzer`), which only the tests gate makes,
  for its candidates and their base: the TypeScript transpile costs several
  times a plain analysis, and every other gate reads every changed file on
  every Stop hook. The analysis cache keys a result by what was asked, so a
  plain result never answers a request for runtime facts; a plain failure
  does, since the runtime analysis would fail the same way after its costly
  part. `port.AnalyzeRuntime` is the one place where an analyzer without
  the method gives unknown runtime code. Lines are physical, as git numbers
  them: Go's `//line` directives (their own fact, `FileFacts.LineDirectives`,
  not a risky construct) move none. They do move cover-profile positions,
  and cover credits the code after one to the base name it gives, in the
  directive's own directory. So the test runners report coverage as the
  tool wrote it (a Go profile naming a file outside the module is still an
  error), and the tests gate checks the coverage of the files it judges
  only. For a Go file whose suite passed, whatever ran it (`go test` or a
  recipe around cover), it asks `port.ForeignCoverageSource` which code the
  Go sources of that file's directory credit to another file, once per
  directory; names `go build` never reads (a leading `_` or `.`, a
  directory) lend nothing, and a source it cannot read blocks the judged
  files of its directory only (`tool-failed`). The checks are: no line
  past the end of the file (`tool-failed`, for every coverage source, by
  `domain.LineCount`, with a message naming the causes of the file's
  language), no
  directive in a tested-layer file (`line-directive`), and no other file's
  code credited to it, an excluded file's included (`foreign-coverage`).
  Generated code elsewhere, goyacc's `//line yaccpar:1` for one, blocks
  nothing. Go is analysed in
  the engine (`go/ast`); TypeScript and Python by two small helpers of ours (a
  JS file using the project's TypeScript compiler API, a stdlib Python script
  using `ast`), run with a trusted `node` and Python (see the enforcement
  model), because a correct TS or Python parser in Go would be a large
  source of bugs. The compiler is found as the first `node_modules/typescript`
  in the folders from the file's project up to the repository root, judged
  by name so a linked `node_modules` (pnpm) counts, never above the
  repository, on `NODE_PATH` or in Node's global folders (L-2, AC-16 of
  `docs/specs/eval-scoring-and-hardening.md`); the helper then loads, by
  absolute path, the engine's own copy of that package, a genuine listed
  release (T34, see the enforcement model). A new language is a new analyzer
  producing the same facts.
- **Convention packs** are rules over those facts, written as data, with a
  guide for the agents. A project adds its own without an engine release
  (see Convention packs). The engine only changes when a convention needs a
  new kind of rule; that rule type is then available to every pack.

### Checks

Every change (hooks and the lead's runs):

| Check | How |
|---|---|
| Config validation | Strict JSON: unknown fields, duplicate keys, trailing data, symlinks and oversized files are errors |
| Change detection | git, NUL-separated output, special files skipped, the sandbox's placeholders left out (below), any other listed path that is gone or cannot be inspected blocking, git's calls hardened (fsmonitor disabled, locations and the worktree's own index pinned, replacements refused, filter drivers neutralised, nested repositories not entered, no fetch, no bare discovery; see the enforcement model's git rule); the index's marks (`assume-unchanged`, `skip-worktree`, and a file carrying both, one `git ls-files -v -z`) are listed in `Hidden` and refused by `gate` and `scope` as an error, not a finding (the gate sees the real change above); changed gitlinks (new-side mode 160000 in `git diff --raw`, a directory by `Lstat`) and untracked nested repositories (listed by `git ls-files --others` with a trailing `/`, a directory by `Lstat` whose `.git` is a directory or a regular file, neither followed nor opened) are left out and named on every report, while a nested repository a component's root overlaps, and any other entry listed with a trailing `/`, blocks (R2-QT-3, R2-QT-4, U-7: no gate is loosened for code the gates build) |
| Toolchain | Required tools present, trusted ones from no folder agents can write; a missing one blocks, mypy only in the full tier |
| Format and types | `gofmt`, `go vet` (trusted tools), `tsc --noEmit` from the engine's copy of a genuine release, optional mypy in the full tier only (a project tool) |
| Config integrity | tsconfig (comments and `extends` chains included) and lint thresholds not weakened |
| Architecture | Layer import rules from the active packs |
| Complexity | Function length, nesting depth, cognitive complexity |
| Banned APIs | `eval`, `shell=True`, `InsecureSkipVerify`, string-built `exec`, ... from real parsing, so comments and strings do not count |
| Suppressions | Need a written reason |
| TODOs | Need a linked follow-up |
| Secrets | High-confidence patterns, binary files skipped, bounded reads |
| Tests required | Changed code in tested layers comes with changed tests |
| Changed-line coverage | Changed lines covered by the suite |
| Ownership | Each package's change, from the commit its worktree was dispatched from, stays inside its package's paths; protected paths untouched |

Claude Code's sandbox mounts a device over each protected path that does
not exist while a sandboxed command runs. Inside the sandbox git lists a
device, which change detection skips as a special file; outside it, where
hooks run, git lists an empty untracked file that vanishes when the command
ends, often while the gates run. So an untracked path that is empty or gone
is left out when it has a protected name at any depth (shell profiles, git
and editor config, `.mcp.json`) or sits directly in a `.claude` directory,
whose protected set grows between releases. Tool config such as `.npmrc` is
not exempt: even empty, it changes how a tool behaves. Claude Code's
settings files directly in `.claude` are exempt too, although they are
protected paths: an empty one holds no settings, agents cannot write them
(the guard and the sandbox both refuse), and excluding them would bring the
false blocks back for every project that has none.

What exempts a file in a tested layer depends only on what agents cannot
change: the config's `exclude` and the layer the config and packs assign.
A generated-code marker is file content, which any agent can write, so in a
tested layer it exempts the file from neither the tests gate nor the limits;
a finding on a marked file there says so and points to `exclude`. Outside
tested layers the marker still exempts a file from the limits, a residual
risk accepted because only the limits are at stake there.

Hooks:

| Check | How |
|---|---|
| Hook input | JSON on stdin: tool, file, calling agent |
| Per-agent rules | Engineer cannot edit acceptance tests; qa-tester cannot read source; edit content checked for new suppressions |
| Protected paths | Edit/Write on protected paths (`.millennium`, `.claude/settings.json`, `.claude/settings.local.json`, `.pi/settings.json`, `.pi/extensions`, since user decision U-6 of 2026-12-05 `.git/config` and `.git/hooks`, which this row claimed before the code listed them, and since user decision U-11 of 2026-12-05 (R1-SEC-1) the files that choose which git directory, and so which config and hooks, git reads: `.git/commondir`, `.git/config.worktree`, a linked worktree's `.git/worktrees/*/commondir`, `gitdir` and `config.worktree`, everything under `.git/modules/` (submodules' git directories), and `.git` as a path's last segment (a `.git` file or symlink names the git directory itself), rather than all of `.git/`, which git writes as it works (`.git/objects`, `.git/worktrees/<id>/HEAD`): matched anywhere, they cover the common git directory every worktree shares, but not a git directory named otherwise, such as a bare `repo.git` or one placed with `--separate-git-dir`; for git's files the guard is defense in depth, since Claude Code's sandbox lets an agent write its own worktree's `.git` file and `.git/worktrees/<id>` directory, and the engine's own git calls are the boundary (see the enforcement model's git rule)) denied for every agent in an opted-in checkout, matched as a segment sequence anywhere in the path, as named and with symlinks resolved, without regard to case and with each segment read as Win32 opens it (trailing dots and spaces stripped, cut at a `:` stream, and the 8.3 short names of every protected segment that is not a valid 8.3 name itself worked out by Windows' rule: `CLAUDE~1`, `MILLEN~1`, `PI~1`, `SETTIN~1.JSO`, `EXTENS~1`, `GIT~1`, `COMMON~1`, `WORKTR~1`, `CONFIG~1.WOR`; a short name Windows makes up from a hash is still not matched, a documented limit) on every OS, so they are protected in every checkout whether or not git lists it (enumerating checkouts kept leaking: a worktree moved with `mv`, a path with a newline); for every write, each protected location of the acting checkout and of every listed worktree is resolved too, and a target inside where one leads is named by the location (`.pi` a symlink to `conf` makes `conf/extensions` protected); a location that is a dangling link is followed as it reads, one below a file or through more links than the OS follows in one path (a loop; 40 on Linux, 63 on Windows) reaches nothing, and one whose lead is unknown (a directory the engine may not search, a link it cannot read, a per-process path such as `/proc/self`, `/proc/<pid>` or `/dev/fd`, which the engine would resolve in its own process) blocks every write while it is unknown, whichever listed checkout it belongs to, since it may lead anywhere (user decision, 2026-11-18, R5-SEC-1); a worktree root that reaches nothing (a dangling link, a file or a loop on its way) is compared as named, and one that cannot be resolved for any other reason (a directory the engine may not search, such as `chmod 000` on `.claude/worktrees`, a link it cannot read, a per-process or device target) blocks every write, and every read a role rule checks, with a message naming the worktree and the way out (user decision, 2026-11-19, R6-SEC-1, replacing R2-SEC-2's rule that compared every unresolvable root as named). The engine walks paths and follows links itself rather than with `filepath.EvalSymlinks`, which on Windows walks through a directory junction unfollowed: junctions are followed via `os.Readlink`, and a name-redirecting reparse point it cannot read blocks; a volume target (`\\?\Volume{GUID}\`, what `os.Readlink` gives for a volume mount point since Go 1.23) goes on from where Windows mounts the volume, listed by kernel32's `GetVolumePathNamesForVolumeNameW` through the standard library's `syscall`, and blocks when it is mounted nowhere; a CI job on a Windows runner runs this code (docs/releasing.md); a tool path with a `..` part blocks, since the OS follows a symlink before `..` and text cleaning does not, and so does a Windows path that is neither absolute nor plainly relative. A session whose own checkout is not opted in is not guarded (user decision, 2026-11-18; deciding opt-in by each target's checkout is a follow-up). `scope`'s `protected-path` uses the same matching, and also flags a changed path that ends with a leading part of a protected path (`.pi`, `.claude`), which in git is a file or symlink in place of the directory. The shell guard is a floor with one way out (user decision, 2026-11-19, round 7, after rounds 5 and 6 narrowed it by enumerating writers and each let through forms round 4 denied): it denies a command that can write (a write-like word anywhere, a replacing command, or a git whose own options set its config) and names a protected path or a word ending in `.pi`, `.claude`, `.git`, `.git/worktrees` or `.git/worktrees/<name>` (replacing `.git` wholesale is as dangerous as writing its hooks; this denies commands such as `rm -rf .git` or `tar --exclude=.git … > f` too), read in its text, in the fields between white space, quotes, operators, `=` and expansion characters, and in the words the shell reads (quotes removed, `$'…'` decoded, redirection targets included, and every word that holds shell syntax read as a script, four levels deep), so it never allows what round 4 denied; and it lets through a command that is provably read-only: its text made only of characters known to be inert in bash and zsh, a whitelist rather than a list of refused syntax, since every round found another syntax the engine's scanner read otherwise than a shell (comments, here-document bodies and line continuations hid writes in round 7; zsh's glob qualifiers run code, `ls *(e:'…':)`, and subshells, `(( … ))` and function definitions set variables, round 9, R9-SEC-1, R9-SEC-2; zsh's numeric glob `<->` read as two redirections and extendedglob's `^` and `~` hid options, round 10, R10-SEC-1, R10-SEC-2): outside quotes only ASCII letters and digits, spaces, tabs, `. _ / : , @ + -`, the globs `* ? [ ]`, `=` but at a word's start (zsh's `=cmd`) or after another `=` or a `:` (zsh's `MAGIC_EQUAL_SUBST`, round 11, R11-SEC-4), `~` only at a word's start before `/` or the word's end, and the operators `| || ; && > >>` and `>&` only before one digit or `-` that ends the word (`2>&1`, `>&-`), with at most one descriptor digit before a redirection, since zsh reads `10>x` as the word `10` and a redirection (round 11, R11-SEC-2), and no other `&`: the scanner ended the command at the `&` of `&>` and `&>>`, where bash and zsh go on with it (`find x &>/dev/null echo -delete` runs `find x echo -delete`, round 11, R11-SEC-1); inside closed quotes, printable ASCII but `$`, backquote, backslash, `!`, `#`, `(` and `)`, and no `''` inside single quotes (zsh's `RC_QUOTES`); so no unquoted `<` in any form (a quoted one is literal, R11-CR-2), `^`, `!`, `%`, `{`, `}`, newline or character outside ASCII; every simple command named literally from a short read-only allowlist, each with an allowlist of read-only options (`find` only its tests and `-print`, so bfs's `-rm` and every action fail; `rg` only its searching and printing options, so `--pre`, `--hostname-bin`, `-z` and any option not listed fail, and a value given as the next word must not start with a dash; each `git` read-only subcommand only its listed reading options, written in full, so `--output`, `--ext-diff` and any option not listed fail, round 9, R9-CR-2, each value attached (`--since=x`, `-n5`), never the next word, since `git log` reads its own options in an earlier pass and a skipped value word shifts what the rest reads (`git log --before --decorate --after --output=<f>` writes `<f>`), and any `--output`, `--output=…` or abbreviation of it after `git`, after `--` too, fails on its own as defense in depth against such parser-pass differences, round 10, R10-CR-1, and `-<n>` only after `log`, round 11, R11-CR-1; `grep`, `egrep` and `fgrep` only the options GNU grep and ugrep (Claude Code's grep) both read as searching and printing, so ugrep's `--filter` (runs a program), `--save-config` (writes a file), `--config`, `-z`, `-Z` and any option not listed fail, round 11, R11-SEC-3; `test` and `[` without `-v` or an argument holding `[`, whose array subscript bash evaluates and can assign; `cd` and `pushd` with one explicit directory, absolute or starting `./` or `../`; `printf`, `file` and `popd` are not on the list), and every redirection to a file descriptor or a literal path outside protected paths, `.pi`, `.claude` and `.git` (round 8, R8-SEC-1 to R8-SEC-6). In doubt, a command is not read-only. The refusal says how to go on in a few words, since agents, smaller models included, act on it at once and otherwise retried variations (field report, 2026-12-05): a command naming the path must be provably read-only, so run the part that names it as its own command of read-only commands (`ls`, `cat`, `head`, `grep`, `find`, `git log`, `git diff`, `git show` and the like) with no `$`, no `<` or `>` and no redirection to a file, and the rest separately; the floor itself is unchanged. A sweep test over every writer, wrapper and target spelling checks that nothing round 4 denied is allowed and that no writer is read-only. A git command that writes git's config or hooks without naming them is denied as writing `.git/config` or `.git/hooks` (R2-SEC-4, P1-3, U-7): `git config` but in an allowlisted reading form, read as git reads it (without a subcommand, options only before the first name, so `git config core.hooksPath x --get` is a write, SEC-1; an option value spelled as a subcommand, or more than 32 words, is not a read), `git remote` but bare/`-v`/`show`/`get-url`, a non-built-in git command with injected config or exec path (`-c`, `--config-env`, `--exec-path`, any `GIT_CONFIG*`/`GIT_EXEC_PATH` word, a word setting `HOME` or `XDG_CONFIG_HOME`, SEC-5), `git init`/`clone` with a template, `--separate-git-dir` (SEC-4), injected config or a computed option word, any `GIT_TEMPLATE_DIR`, `git clone --config`, and `git sparse-checkout`/`git maintenance` but their reading forms; branch, push and submodule upstream settings, and a typo `help.autocorrect` runs as a guarded command (SEC-3), stay residuals. Each simple command's words are read once for these rules (where git's command stands past its own options, and the next computed word, `--` or template option after each index), so the work stays linear however often `git` repeats (PERF-1, PERF-2). A git command found in text read as a script (a quoted argument, a here-document line) is refused with the way out for text, rewording it or passing it in a file (QT-1); a provably read-only script runs none of its words, so the git commands in them are not read (QT-2). Spliced names (`.p${X}i`, `-t.pi`), globs and braces, relative paths that resolve into a protected location without naming it (R8-N1-1), and programs that write on their own stay documented limits (R7-SEC-4) |
| Role rules in every worktree | The engineer's acceptance-test rule and the qa-tester's black-box rule apply, with the acting session's config, to each path placed in the worktree it lies in (the innermost, as worktrees nest); the worktrees are listed for every write and for the qa-tester's reads in an opted-in repository with linked worktrees, read from git's records (`<common dir>/worktrees/*/gitdir`) as git's worktree.c reads them, with no git process (R2-PERF-2): a `gitdir` that is not a regular file, over 64 KiB, holding a NUL, a relative one with `..` past a missing part, more than 10,000 records, or on Windows a path rooted without a drive, blocks the call; a common directory not named `.git` falls back to `git worktree list`, whose list must be unambiguous and name no more worktrees than there are records with a `gitdir` file git can read a byte of. A worktree moved with plain `mv` is outside the role rules (git lists its old path); its protected paths stay protected. Each rule declares which of a call's located paths it reads, and what the hook locates is derived from those declarations, so no rule gets fewer paths than it reads |
| Stop gating | Block "done" while gates fail; escalate after repeated attempts |

Supply chain: see [Supply chain](#supply-chain).

The analysis tools per language:

| | Go | TypeScript | Python |
|---|---|---|---|
| Parser | `go/ast` in the engine | TypeScript compiler API, via a small JS helper run with a trusted `node` and the engine's copy of the project's genuine `typescript` | `ast`, via a stdlib-only helper run with a trusted Python (`-I -S`) |
| Format / vet / types | `gofmt`, `go vet` | `tsc --noEmit` with verified strict flags, a private build-info file | optional mypy (`"typeCheck": "mypy" \| "off"`), full tier only; when on, a missing mypy blocks the full tier |
| Coverage | `go test -cover` | Node's built-in test coverage | own `sys.monitoring` helper on 3.12+; coverage.py (vetted) below 3.12, blocking with an install hint when absent |

Initial limits come from `server-scripts`: a function fits on one screen
(about 50 lines), nests at most three levels, and stays under cognitive
complexity 15.

### Config: `.millennium/config.json`

JSON because Go's standard library parses it; the JSON Schema in
`schema/millennium.schema.json` gives editors autocompletion and validation,
which compensates for the lack of comments. Only `version` and `languages` are
required; `run.healthUrl` must be a loopback address so qa-tester can never be
pointed at a shared deployment.

```json
{
  "$schema": "https://.../millennium.schema.json",
  "version": 1,
  "languages": ["go", "typescript", "python"],
  "conventions": ["clean-architecture", "react-feature-based"],
  "testing": "tests-required",
  "dependencyPolicy": "strict",
  "python": { "typeCheck": "off" },
  "paths": {
    "acceptanceTests": "tests/acceptance"
  },
  "run": {
    "start": "...",
    "healthUrl": "http://127.0.0.1:8080/health"
  }
}
```

### Distribution and releases

- Reproducible release builds (`CGO_ENABLED=0`, `-trimpath`, pinned Go version)
  for linux/darwin/windows on amd64/arm64, from this repository; no separate
  release repository.
- The engine has its own tags (`code-qc/v0.1.0`), so a plugin release does not
  force an engine release.
- The shipped plugin carries a lock file with the engine version and the
  SHA-256 of each platform's binary. A launcher script detects the OS and
  architecture itself (users never pick a build), downloads the matching
  release binary into `${CLAUDE_PLUGIN_DATA}` on first use, and refuses
  anything whose hash does not match. It takes its own tools only from
  fixed system folders, never from `PATH`, and runs an override
  (`MILLENNIUM_CODE_QC`) only by absolute path.
- Hashes first, then the release: a reviewed PR records the new version and
  hashes; the tag is pushed; the release workflow rebuilds from the tag and
  fails if any binary's hash differs from the committed one, which also proves
  every release was built from the reviewed source.
- The release workflow has minimal permissions (write only in the publishing
  job), actions pinned to full commit SHAs, and tag protection on `code-qc/v*`;
  build-provenance attestation is optional.
- Users with Go installed can build from source instead.
- Binaries stay out of the plugin's top-level `bin/`, which claude.ai and Cowork
  refuse to install; skills reference the launcher through `${CLAUDE_PLUGIN_ROOT}`.
- pi installs the whole repository as a git package (`pi install
  git:github.com/BudiartoSalim/millennium-hq`); the root `package.json` only
  names the extension and the skills, and has no dependencies or scripts,
  because pi runs `npm install` in the clone. The same launcher and lock
  fetch the engine.

## pi

Decided with the user on 2026-11-13. pi has an extension API with the hook
points millennium needs, but no subagents and no sandbox.

- **One adapter, the same engine.** The extension (`pi/src/`, TypeScript, Node
  standard library only) translates pi's `tool_call`, `agent_before_settle` and
  `session_start` events into the engine's hook protocol (Claude Code's format)
  and runs the launcher. Every decision stays in the engine.
- **Agents: millennium's own tool**, not pi's example subagent extension
  (third-party code) and not a single-session workflow (which would lose
  fresh-context review and black-box QA). `millennium_agent` starts each agent
  as a `pi --print --mode json` process from the same `plugin/agents/*.md`, with
  the agent's skills appended to its system prompt, its tools mapped to pi's,
  its role in its environment for the guard, and a worktree under
  `.pi/worktrees/` when the agent is isolated in Claude Code. Agents load the
  extension explicitly and get no agent tool themselves.
  Moving to `pi-subagents` is a possible later change (D11, 2026-12-25): in
  0.91.0 it reported agents as completed before their finish check had ended,
  so work that fails the gates could look done. See E-8 in the
  [decisions](specs/small-model-phase-2.decisions.md).
- **No sandbox: accepted and documented.** Shell writes to protected paths are
  caught by pattern matching only; the docs recommend a container for hard
  guarantees. Tamper detection after the fact was considered and rejected: it
  adds engine work and someone with shell access could forge its record.
- **Protected in every harness:** `.pi/settings.json` and `.pi/extensions/`,
  since a project extension runs inside pi and could switch the guard off.
- **Skills stay single-source.** Instead of pi copies, the session's
  `millennium` system prompt section says how to read the Claude Code terms
  (`${CLAUDE_PLUGIN_ROOT}`, `$ARGUMENTS`, `/millennium:`, agents, SendMessage).
- **Type checking without dependencies.** The extension declares the parts of
  pi's API and of Node it uses (`pi-api.ts`, `node.d.ts`) instead of depending
  on pi's packages or `@types/node`; tests run against the real Node, and the
  extension was run end to end against pi 1.5.2 with its scripted test model.

## Measurements

The engine measures the development loop locally, so optimization targets are
chosen from evidence: where the loop spends time (gates against tools and
subagents) and tokens. It records four kinds — `gate_run` (every run of the
gates that executed gates, direct or through a Stop/SubagentStop hook, with
the whole run's time and each gate's own), `tool_call` (every completed tool
call), `agent_run` (subagent runs: duration, tool count, token counts) and
`llm_usage` (assistant messages' token usage) — and
`millennium-code-qc stats` aggregates them by kind, per gate and in token
totals (`docs/cli.md`).

- **Local only, no network** (user decision U-1): records are appended to
  per-day JSONL files in the engine's plugin data directory, through the same
  trusted-directory rules as the hooks' state folder (the directory is opened
  and owner-checked before use, and every file is reached through it), so the
  store cannot be swapped between check and use. The engine performs no
  network I/O for anything measurements does; the measurements and stats
  packages' imports are asserted, in a test, to be an allowlist that holds
  no network package.
- **Content-free records** (U-6): a record carries a timestamp, kind,
  harness, project path, session id, gate/tool/model names, durations, token
  counts and outcome — and no field that could hold prompts, tool arguments,
  tool results, command text or file contents. Handlers copy only bounded
  values of the named fields, and a test asserts the serialized records of
  full events contain none of the events' content.
- **Fail-open** (U-5): measurements are the one explicit exception to
  fail-closed. A write failure — an unwritable folder, a full disk, a
  corrupt store — never changes a gate verdict, never exits 2 and never
  prints on a hook's stderr: the record is dropped silently, and a panic in
  the record path is recovered and dropped too, since measurements must
  never turn a Stop into a block. `stats` degrades instead of failing:
  bounded reads, malformed lines skipped, a corrupt store reported from
  what could be read.
- **The hook protocol is a superset.** `hookInput` ignores unknown fields, so
  an old engine release answers the new events 0 neutrally (its unknown-event
  default), and a new release accepts old events unchanged. The observe
  events are Claude Code's `PostToolUse` plus millennium's own `MessageEnd`,
  which pi's extension emits and Claude Code does not. Observe events run no
  gates and load no config: they append one line and answer 0 with no output,
  whatever the store does. Their measurement fields decode leniently — a
  malformed value drops the field, never an error answer — and even an event
  too large or malformed to parse answers 0 with no output when its bytes
  leniently name it an observe event (with no record); every event that
  decides something keeps the strict parse, so a malformed core field of one
  exits 2, as it always has.
- **Retention.** The first append of each UTC day removes the day files whose
  date is 90 or more days back — the store keeps the last 90 days — so it
  cannot grow without bound; a day holds a few hundred kilobytes at most.

Two Claude Code details are documented where the records are described: its
`PostToolUse` fires on successful completions only (failures are
`PostToolUseFailure`, which millennium does not wire), and its subagent
`totalTokens` covers the final API request only, not the whole run.

## Convention packs

The engine is convention-agnostic: a convention is data (a **pack**), and
nothing in the engine names one. Not every project follows the same
conventions, so a project can add its own without an engine release.
Decided with the user on 2026-11-15.

### A pack

```
<name>/
  pack.json   the enforced rules: languages, layers and their import rules,
              tested and isolated layers, default layer paths per language,
              default function limits, discovery hints
  guide.md    the soft rules, for agents: what belongs in each layer, where to
              look before writing (kinds of code and layers, not function
              names), naming, what reviewers look for
```

- **pack.json** (format 1): `name`, `languages`, `layers` (`name`,
  `mayImport`, `thirdParty`, `tested`, `isolated`), `paths` (language ->
  layer -> patterns, `composition` reserved), `limits` (`functionLines`,
  `nesting`, `cognitive`; omitted fields take the engine's defaults of 50, 3
  and 15), and `suggest.dependencies` (package names that make `discover`
  suggest the pack for a module). Read strictly, like the config: unknown
  fields, duplicate keys and trailing data are errors.
- **guide.md** is required and at most 8,000 characters. It is what agents
  are told about the convention, so it has to be short enough to always be
  in their context (see Guides below).

### Where packs come from

| Source | Location | Who changes it |
|---|---|---|
| Built in | embedded in the engine (`infrastructure/packs/builtin/<name>/`) | an engine release |
| Project | `.millennium/conventions/<name>/` | the user, through `config apply` |
| Local mode | `<local config dir>/conventions/<name>/` | the user, through `config apply --local` |

Project packs sit inside `.millennium/`, so they have exactly the config's
protection: the guard denies agents' writes, Claude Code's sandbox denies
shell writes, and changes arrive only as proposals the user applies.

- **No extending.** To vary a convention, copy it under a new name
  (`millennium-code-qc convention new <name> --from <pack>`) and edit the
  copy. One pack is the whole rule set, so there are no merge rules to
  reason about.
- **No shadowing.** A project pack with a built-in pack's name is an error.
- **Fail closed.** A pack that cannot be read, is too large, is a symlink,
  has unknown fields, or whose folder name differs from its `name` blocks
  every check with a message, as a broken config does.

### Using packs in the config

- A component's `conventions` must name packs that exist (built in, or a
  project pack); an unknown name is a config error. Each pack must govern at
  least one of the component's languages.
- **Limits:** a file's limits come from its component's `limits`, field by
  field, else the strictest value among its conventions' packs, else the
  engine defaults. A component `limits` override needs a `reason`. A
  single-project config takes `limits` at the top level.

### Proposals and `config apply`

A proposal adds or replaces project packs with
`"packs": {"<name>": "<folder relative to the proposal>"}`. The folder holds
`pack.json` and `guide.md`; `convention new` writes one at
`millennium.proposal/conventions/<name>/`, git-ignored like the proposal.
The confirmation digest covers the packs' files. `config apply` writes them
to `.millennium/conventions/<name>/` and lists what they loosen next to the
config's own loosenings:

- a layer removed, or a language removed;
- a layer gaining `mayImport` entries or `thirdParty`, or losing `tested` or
  `isolated`;
- layer paths changed;
- a limit raised, in a pack or a component.

A pack the proposal does not name is left as it is. Removing one is a manual
step, after no component uses it.

### Guides reach every agent

The guides of the conventions a repository uses are part of the session
briefing, with nothing for the user to set up:

- **Claude Code:** the SessionStart hook (the main session) and a
  SubagentStart hook (every subagent, the qa-tester included: knowing the
  layout does not expose the implementation, and it helps with acceptance
  test structure).
- **pi:** the briefing section of every run's system prompt; agents started
  by `millennium_agent` get it through their own session start.

Claude Code caps a hook's context at 10,000 characters and replaces anything
longer with a file path and a preview. So the briefing includes whole guides
while they fit, and names the rest with the command that prints them
(`millennium-code-qc convention show <name>`). The skills no longer carry
convention-specific prose: they tell agents to follow the guides.

### Commands

- `convention list`: every available pack and where it comes from.
- `convention show <name>`: the pack's rules, effective limits and guide.
- `convention new <name> [--from <pack>]`: a draft pack to edit, copied from
  an existing one (default `clean-architecture`), with every limit written
  out so the knobs are visible.

### What still needs the engine

A pack can express only the rule types the engine knows: layer imports,
third-party imports, tested layers, isolated units, and function limits. A
new kind of rule (naming, required files, calls banned in a layer, every
`http.Server` setting timeouts) is added to the engine once, and is then
available to every pack as data. Rules stay declarative: no scripts in
packs.

### Built-in packs

- **clean-architecture** (Go, TypeScript, Python backends): `domain` ->
  `application` (ports + use-cases) -> `infrastructure` (adapters) and
  `interface` (delivery), dependencies pointing inward, `main` as the only
  composition root. Ported from the `server-scripts` rules.
- **react-feature-based**: `app/` (routes, providers), `features/<name>/`
  (components, hooks, api, types), shared `components/`, `lib/`, `hooks/`.
  Imports flow shared -> features -> app; features never import each other
  (an `isolated` layer: each match of `src/features/*` is a unit no sibling
  may import). Shared code and features both need unit tests, components
  included; keeping components thin keeps that cheap. Suggested by
  `discover` for modules that depend on `react`.

Candidates for later packs: hexagonal, Feature-Sliced Design.

## Testing

- **Unit tests required (gated).** Changed production code in the layers a
  convention marks as tested (`domain`, `application`, React logic modules)
  must come with added or changed tests in the same change, and its changed
  lines must be covered by the suite. Writing the tests first is welcome but
  not enforced (`"testing": "tests-required"`).
- **Test quality (reviewed).** correctness-reviewer `correctness-review`, see Roles.
- **Acceptance tests.** qa-tester writes black-box regression tests in the
  developed project's `tests/acceptance/`, committed with the project and part
  of its test suite. The engineer cannot change them (agent hook + merge-time
  diff check). API and CLI acceptance tests use the language's built-in runner;
  browser end-to-end tests need Playwright and are opt-in under the dependency
  policy.
- **Built-in runners first:** `go test`, `node:test`, `unittest`.

### Evals of the skills

The user chose a committed eval harness, so that every skill change can be
measured again on the same cases rather than judged by reading. `evals/`
holds two tools (see [docs/evals.md](evals.md)):

- **Single-turn cases per role**: each case is one request to a model behind
  an OpenAI-compatible endpoint, with the role's agent file and skills as
  the system prompt, scored by mechanical text checks into per-check pass
  rates over several runs.
- **An end-to-end pilot**: a small fixture project and request for a full
  tech-lead run through pi, run by hand, which shows how far a real run gets.

Constraints: Node's standard library only, like `pi/`. Model output is
data: the harness never runs, imports or saves what the model writes, and
escapes control characters before printing it. The endpoint's key comes
only from the user's environment (`MILLENNIUM_EVAL_API_KEY`), never from a
flag or a case, and is removed from everything the harness prints.
`verify.sh` runs the harness's own tests offline against a fake endpoint;
it never calls a model.

## Supply chain

Carried over from `server-scripts`: stdlib first, exact pins, committed
lockfiles, `npm ci` with `ignore-scripts`, `min-release-age`, hash-pinned Python
requirements without sdists, digest-pinned images, the `/vet-dependency`
procedure. Turned into gates or added:

- **Approval records (built).** A lockfile change blocks unless
  `.millennium/deps/` holds a vetting record for each new name and version.
  Agents draft records; approving one goes through `config apply`.
- **Lockfile diff.** New or changed transitive packages are reported and need
  approval too.
- **Release-age cooldown for every ecosystem.** Publish times come from
  proxy.golang.org and PyPI as well as npm, with a security-patch exception.
- **Install scripts block.** New packages flagged `hasInstallScript` in
  `package-lock.json` are refused.
- **Vulnerabilities.** The engine queries OSV for every locked package itself
  (no scanner to install); an unreachable OSV is a block at the final gate.
- **Integrity.** `npm audit signatures`; Go with `GOFLAGS=-mod=readonly` and the
  checksum database on.
- **The plugin practises what it preaches.** The engine is stdlib-only Go and the
  helpers are stdlib-only; the plugin itself has no third-party dependencies.

## Repository layout

```
millennium-hq/
  .claude-plugin/marketplace.json  this repository as the millennium-hq marketplace
  package.json, .npmrc           this repository as a pi package (manifest only)
  pi/                            the pi extension (TypeScript, Node stdlib only)
  evals/                         the eval harness (TypeScript, Node stdlib only):
                                 role cases and the end-to-end pilot fixture
  plugin/                        what users install
    .claude-plugin/plugin.json   Claude Code adapter
    agents/                      thin agent definitions that preload skills
    hooks/hooks.json             hook wiring, all calling the launcher
    skills/                      portable core (Agent Skills format)
    scripts/millennium-code-qc           launcher: verifies and runs the locked engine
    code-qc.lock                  engine version and per-platform SHA-256
  code-qc/                        Go source of the gate engine (stdlib only);
                                 convention packs, the TS and Python helpers
                                 and the list of genuine TypeScript releases
                                 are embedded in it, so they cannot be edited
                                 on disk
  schema/                        JSON Schema of the project config
  scripts/                       verify, file-mode check, launcher tests, platform refusal test,
                                 the list of TypeScript releases, reproducible release builds
  .github/workflows/             the engine release workflow, and the engine's Windows tests
  docs/
  AGENTS.md                      rules for developing this plugin
```

The shipped plugin lives in `plugin/` rather than at the repo root, so users
install only what runs, and the repo's own `CLAUDE.md` (which imports
`AGENTS.md`, because a `CLAUDE.md` above the repo disables the `AGENTS.md`
fallback) does not trigger `claude plugin validate`'s warning about a
`CLAUDE.md` at the plugin root.

## Lessons from server-scripts

What the v1 gates fix in the earlier hooks:

- The stop hook exits 0 when `stop_hook_active` is set, so a second stop passes
  with errors still present.
- Missing toolchains (`node_modules`, `gofmt`) are skipped, which is a silent
  pass.
- Per-edit checks only see the Edit/Write tools; files changed through Bash are
  never checked. v1 checks the diff.
- Only gofmt, go vet and tsc run automatically; the function-size, nesting and
  complexity limits are prose.
- `stop-check.sh` calls `git diff` and `git ls-files` without disabling
  `core.fsmonitor`, so a repository config could make the hook run a program
  outside the sandbox.
- `to_posix` maps `D:\x` to the Git Bash form `/d/x`, which is wrong on WSL.

## Shell support

Agreed for v1. Shell files are `.sh` files and extensionless files with a bash
or sh shebang (such as `bin/*`).

- `bash -n` on every changed script.
- shellcheck, **on by default and required (blocking) when on**, with
  `"shell": { "lint": "off" }` for projects that cannot install it. It catches
  the bugs that break shell (unquoted expansions, word splitting, ignored exit
  codes) and nothing in a standard library replaces it.
- Rules that need no parser: a required `set -euo pipefail` (or the variant a
  pack names), banned patterns such as `eval` and `curl ... | sh`, and
  `# shellcheck disable=` needing a reason like every suppression.
- Function length, nesting and complexity for shell need a parser; the known
  Go shell parser is a third-party module, so they wait for a tokenizer of our
  own after v1. Until then the maintainability reviewer covers them.

## Known limitations

- **TypeScript 7.** The TypeScript analyzer parses with the project's own
  `typescript` package through the classic compiler API. TypeScript 7 (the
  native port, July 2026) no longer ships that API; projects on it block with
  a message saying so. Supporting them means moving to TypeScript 7's AST API
  once it is stable, or letting a project point the helper at a TypeScript 6
  install.

- **Trusted tools are trusted by where they lie** (`docs/specs/hook-runs-only-trusted-code.md`,
  Non-goals). The engine refuses tools in the session's folder, the
  repository and its worktrees only. It trusts version-manager shims
  outside them that obey repository files (asdf's `.tool-versions` and
  `path:` versions; U-6, a backlog follow-up), other folders a sandbox lets
  agents write, and under pi every folder; it cannot reach what Claude Code
  itself starts from `PATH`, and it does not confine project tools in the
  full tier, which agents run in their sandbox. A session started in the
  root of a file system protects only the repository around its working
  directory. GOENV settings that choose programs and that Go adds after
  1.26 are not checked until the list grows (U-10). A Go module cache
  outside the repository that sandboxed agents may write is trusted (U-9,
  a follow-up), and an air-gapped `file://` Go mirror with `GOSUMDB=off`
  no longer supplies toolchains.

- **Windows** is supported through Git Bash (the hooks run in shell form,
  starting the launcher with `/bin/sh`, and the launcher recognises Git Bash's
  `uname`), but has not been tried on a
  real Windows machine. Without Git Bash, Claude Code runs shell-form hooks
  in PowerShell and the launcher cannot start: the guard then blocks every
  tool call (it fails closed), while stop hooks cannot block.
- **Lockfiles read**: `package-lock.json` v2/v3, `go.sum` and
  `requirements*.txt`. `pnpm-lock.yaml`, `yarn.lock`, `uv.lock`,
  `poetry.lock` and `Pipfile.lock` get pinning checks only, no approvals.
- **Shell scripts without an extension** are found by their shebang in the
  gates, but `millennium-code-qc discover` counts files by extension only.
- **pi** has no sandbox, so shell commands are kept off protected paths by
  pattern matching only; an extension the user installs can change a tool
  call after the guard; only pi's built-in tools are guarded; `millennium_agent`
  waits for its agents rather than running them in the background. pi on
  Windows is untested.

## Approved dependencies

- **`typescript@6.0.3`, a test-only fixture (approved by the user,
  2026-10-31).** The TypeScript analyzer's tests need a TypeScript compiler,
  so it is pinned in `scripts/fixtures/typescript/package-lock.json`
  (Microsoft, Apache-2.0, no dependencies, no install scripts, published
  2026-04-16). It is installed outside the repository by
  `scripts/setup-fixtures.sh` and never shipped. Its record is
  `.millennium/deps/npm/typescript@6.0.3.json`. Since 2026-11-13 the same
  version is the pi extension's dev dependency (`pi/package-lock.json`), for
  type checking only; `verify.sh` links the fixture's install there, and pi
  never installs dev dependencies. The eval harness's dev dependency
  (`evals/package.json`, `evals/package-lock.json`) is the same version,
  for type checking only, linked the same way.
- **`typescript@4.0.8`, a test-only fixture for the acceptance tests
  (approved by the user, 2026-12-17, U-11 in
  `docs/specs/hook-runs-only-trusted-code.decisions.md`).** The oldest
  listed release, which the `trusted` acceptance tests run beside 6.0.3
  (Microsoft, Apache-2.0, no dependencies, no install scripts, published
  2021-06-16). It is installed by hand outside the repository with
  `npm install --ignore-scripts --save-exact typescript@4.0.8` (see
  `tests/acceptance/README.md`) and never shipped; the engine itself runs
  it only when its bytes match the release on its list.

## Pending

None.

## Open decisions

None.

## Verified platform details

- The sandbox write-deny key is `sandbox.filesystem.denyWrite`, and network
  hosts are allowed with `sandbox.network.allowedDomains`; `config apply`
  writes both into the project's `.claude/settings.json`.
- Hooks run outside the Bash tool's sandbox, so hook-owned state is out of
  the agents' reach.
- Commands run with Claude Code's `!` prefix are unsandboxed in most
  sessions, so the user can run `config apply` without leaving the session.
- Exec-form hooks need a real executable on Windows; shell-form hooks run
  through Git Bash there, so the hooks use shell form.
- No plugin install hook exists: the SessionStart hook downloads the engine
  on the first session.
- Subagent worktrees branch from the default branch unless
  `worktree.baseRef` is `"head"`, which `config apply` sets.
- GitHub serves release assets for a tag containing a slash at the plain path
  (`releases/download/code-qc/v0.1.0/<asset>`), so the lock's URL needs no
  escaping; checked against a public project that tags this way.
- Binaries built with the official `go1.26.10` tarball, which the workflow
  uses, are byte-identical to those from a local install of the same version.
- pi 1.5.2 (checked end to end with its scripted test model): `tool_call`
  handlers may mutate `event.input` and see codemode's nested calls;
  `agent_before_settle` returning `continue: true` with a `custom_message` entry
  sends the agent back; a `before_agent_start` handler adding to
  `systemPromptOptions.sections` reaches the model and the transcript, while a
  returned `systemPrompt` reaches only the model; `--session <path>` creates
  the session file when missing and continues it later; tool parameters may
  be plain JSON Schema; `pi install` of a git package runs `npm install
  --omit=dev` at the clone's root; print mode waits for piped stdin to end.

## Build order

1. **Done:** this repo's `AGENTS.md`, the config schema, and the engine
   skeleton (config loading, change detection, the toolchain gate, the report
   model, fail-closed plumbing).
2. **Done:** components, `config explain`, the Go analyzer, the TypeScript
   and Python analyzer helpers, the clean-architecture pack for all three
   (embedded in the engine), function limits with the existing-code rule,
   `millennium-code-qc audit`, and the user docs in `docs/`. The engine audits its own
   source, and its Python helper, in `scripts/verify.sh`.
3. **Done:** shell support: `bash -n`, strict mode, shellcheck on touched
   lines (`--norc`), shebang detection for extensionless scripts, and a
   line-based shell analyzer for comments and risky constructs.
4. Hooks and protection layers; `config apply`; the tests-required gate.
   **4a done:** the `hygiene` gate (secrets in any text file, banned constructs,
   suppressions without a reason, TODOs without a link, `millennium:allow`
   waivers), with an analysis cache so each file version is parsed once.
   **4b done:** the `build` gate (gofmt and go vet per touched module, the
   project's own tsc, tsconfig strictness through `tsc --showConfig`,
   optional mypy).
   **4c done:** the `tests` gate (changed logic in tested layers needs changed
   tests; the full tier runs the suites and requires every changed executable
   line to run), tiers (`--tier fast|full`), test recipes with lcov, and packs
   that declare the languages they govern.
   **4d done:** `disable` entries (one gate/rule, a reason, listed on every
   report; fail-closed rules cannot be disabled), gates that declare their
   rules, and undeclared rules treated as an engine bug.
   **4e done:** `millennium-code-qc hook` (PreToolUse guard for protected paths,
   acceptance tests and black-box qa-tester; Stop and SubagentStop run the
   fast tier, three attempts then an escalation to the user; SessionStart
   context), `onFailure: "block"` on the guard, `millennium-code-qc scope` for
   engineer branches, and `plugin/hooks/hooks.json` with a first launcher.
   Verified: hooks run outside the sandbox, the sandbox already protects
   `.git/config` and `.git/hooks`, `!` commands are unsandboxed, and Stop
   hooks cannot block when they fail to run.
   **4f done:** `millennium-code-qc config apply` (strict proposal parsing, the
   loosenings listed, confirmation by a typed yes at a terminal or a
   matching `--confirm` digest, piped input refused; writes the config,
   merged project settings, the AGENTS.md section and .gitignore) and
   `config export`. Local mode is built with it: local configs under the user
   config directory, keyed by git's common directory, used when nothing is
   committed, protected by the hooks.
5. Supply-chain gates. **Done:** the `deps` gate (approval records, one
   file per package version, covering transitive packages; install scripts;
   pinning of package.json, requirements, `.npmrc`, workflow actions and
   container images on touched lines; in the full tier the release-age
   cooldown from npm, the Go proxy and PyPI, OSV for every locked package,
   `go env` integrity and `npm audit signatures`); approvals carried in
   proposals and written by `config apply`. A failing registry blocks.
   `go.sum` `/go.mod`-only lines need no approval (they never build).
6. Agents, skills, and the tech-lead playbook. **Done:** seven agents and
   eleven skills (lead playbook, engineering standards, a shared review
   protocol with a JSON report, correctness, security review, threat model,
   security research, maintainability, performance, qa-testing modes,
   vet-dependency). `config apply` also sets `worktree.baseRef: "head"` (so
   engineer worktrees start from the lead's commit), ignores
   `.claude/worktrees/`, and allows the registries the full tier contacts
   through the sandbox. The session-start context names the launcher, since
   the plugin has no `bin/`. qa-tester may read documents inside components.
7. react-feature-based pack, qa-tester, `/millennium:init-project`, `/millennium:adopt-project`,
   local mode. **Done:** the react-feature-based pack with `isolated` layers
   (features may not import each other, aliases included), `millennium
   discover`, `millennium-code-qc audit --proposal` as a dry run, and the `init-project` and `adopt-project` skills. Local mode was built in step 4f, qa-tester in step 6.
8. `plugin/` layout, launcher and engine lock, release workflow. **Done:**
   the marketplace file, the launcher (download, SHA-256 check on every run,
   kept beside the plugin where sandboxed agents can run but not change it),
   `code-qc.lock`, reproducible builds for six platforms
   (`scripts/release-build.sh`, verified byte-identical across build caches
   and checkout paths), and a release workflow without third-party actions
   that publishes only binaries matching the reviewed lock. Hooks moved to
   shell form for Windows (Git Bash).
9. pi support (after the user asked for it, 2026-11-13). **Done:** the pi
   package manifest, the extension (guard, gates when an agent finishes,
   session briefing, `millennium_agent`), `.pi/settings.json` and
   `.pi/extensions/` protected, `.pi/worktrees/` git-ignored by `config
   apply`, and `MILLENNIUM_PLUGIN_ROOT` for the engine command. The extension
   is a component of this repository's config, so the self-audit type-checks
   it and runs its tests with full coverage. The first engine release,
   `code-qc/v0.1.0`, includes these engine changes.

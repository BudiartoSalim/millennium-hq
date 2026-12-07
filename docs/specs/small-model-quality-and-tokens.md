# Small-model quality, token savings and field blockers

## Goal

Two field reports on millennium 0.4.0 (a Discord-polls feature in two
TypeScript services, and a Go translation API for one LAN client) found the
gates and the fresh-context reviewers worth keeping. They also found runs
that added nothing, a design step that missed the simplest integration, and
blockers that are not safeguards. This change does three things without
lowering the bar on delivered code:

1. **Small-model quality.** The skills must deliver good results when every
   role, the lead included, runs on a smaller model (the user's ~100B model
   behind an OpenAI-compatible endpoint that serves one request at a time).
   A committed eval harness measures each role on single replies. An
   end-to-end pilot runs a whole millennium run on that model through pi.
   Phase 2 of this change reshapes the skills that the baseline and the
   pilot show failing.
2. **Token savings.** Remove agent runs that duplicate others, and context
   no agent needs. A risk tier sets the review panel. The lead runs the
   smoke check. Fixes are batched. The decision log leaves the spec. The
   security engineer is split into three single-purpose agents.
3. **Blockers.** Fix the ones that are not safeguards: an unwritable Go
   cache, worktree removal in the sandbox, a stale main, an applied proposal
   left uncommitted. Make the shell guard's refusals say how to proceed. Also
   close a gap the threat model found: the guard does not protect
   `.git/config` and `.git/hooks`, although the design says it does.

## Acceptance criteria

Prompt-content criteria are checked by reading the named file at the head
commit; engine, pi and eval criteria by named tests.

### Engine (`code-qc/`)

- AC-1: Before the engine runs a Go tool, it checks that the build cache the
  go command would use can be written. The location is the one
  `go env GOCACHE` reports, so a `go env -w` setting counts. When it cannot
  be written, the engine blocks without running the tool. The finding names
  `GOCACHE` and its location, and gives the line that fixes it for the
  session: `export GOCACHE="$TMPDIR/go-cache" GOMODCACHE="$TMPDIR/go-mod"
  GOPATH="$TMPDIR/go"`. When a Go tool fails and its output names the
  module cache or `GOPATH` location as unwritable, the finding gives the
  same line.
- AC-2: The engine never sets, overrides or appends a Go environment
  variable. Whatever the user has set reaches the tool unchanged.
- AC-3: `docs/install.md` (sandbox section) and `docs/checks.md` say how to
  set the caches in a sandbox, and that a cache under the session's
  `TMPDIR` is shared with every agent of that session.
- AC-4: The shell guard's refusal of a command that names a protected path
  names the path and says the command must be provably read-only. It says
  how to proceed: run the part that names the path as its own command, made
  only of read-only commands (`ls`, `cat`, `head`, `grep`, `find`,
  `git log`, `git diff`, `git show` and the rest of the allowlist), with no
  `$`, no `<` or `>` and no redirection to a file, and run the rest
  separately.
- AC-5: `.git/config` and `.git/hooks` are protected paths. No agent may
  write them through Edit, Write or the shell guard's floor, matched as the
  other protected paths are: as a segment sequence anywhere in the path,
  case-insensitively, as named and resolved. This covers the common git
  directory that worktrees share. `docs/design.md` and `docs/hooks.md`
  match the code.
- AC-6: Apart from AC-5, what the guards allow and deny does not change.
  The shell guard's sweep and probe tests pass, with no expected verdict
  edited except to add AC-5's denials.

### Review process (`plugin/skills/tech-lead`, `plugin/agents`)

- AC-7: The spec template's Risk section carries `Tier: low` or
  `Tier: standard` with its reason. The lead proposes it and the user
  confirms it. A change is `low` only when all of these hold: only trusted
  users reach it (one user, a LAN or the local machine); it handles no
  secrets other than its own credentials, no money and no other people's
  data; it cannot lose data the user cannot recreate; and Constraints name
  no scale beyond one client. Otherwise it is `standard`, the default.
- AC-8: The panel by tier. `standard` is today's panel. `low` runs no
  exploratory QA: the qa-tester runs the acceptance tests only. Both tiers
  run the performance reviewer only when its triggers apply. The triggers
  are restated as conditions the lead checks against the spec and the diff.
  The threat model and security review rules are the same in both tiers.
- AC-9: Edge-case depth by tier. In `low`, engineers' unit tests and the
  qa-tester's acceptance tests cover the acceptance criteria, the security
  requirements and the error paths a trusted client can reach. Inputs only
  an attacker would send are tested where a security requirement asks for
  them. Unit tests and coverage stay required in both tiers
  (`engineering-standards`, `qa-testing` and `correctness-review` say so,
  reading the tier from the spec).
- AC-10: Fix batching, both tiers. A triage round's `fix` findings go to
  one engineer per owning area, with every finding for that area, not one
  engineer per finding. In fix rounds, only fixes of medium or higher
  findings, or fixes that rewrite a significant part of the change, get a
  fresh reviewer. The lead checks the rest against the gates, the tests and
  the diff.
- AC-11: The smoke check (step 7) is the lead's own. It runs the acceptance
  tests and the software's start command and main path, as
  `tests/acceptance/README.md` describes, and sends a failure to the owning
  engineer. The lead does not start a qa-tester for it. The `qa-testing`
  skill keeps its smoke mode for direct use.
- AC-12: The decision log and research evidence live in
  `<spec dir>/<slug>.decisions.md`, not in the spec. The spec template has
  no Decision log section. The lead gives reviewers the spec, never the
  decisions file. `review-protocol` tells reviewers not to open
  `*.decisions.md`.
- AC-13: `security-engineer` is replaced by three agents. Each preloads
  only what its mode needs:

  | Agent | Preloads | Tools |
  |---|---|---|
  | `threat-modeler` | threat-model | Read, Grep, Glob, Bash, Skill, WebFetch, WebSearch |
  | `security-reviewer` | review-protocol, security-review | Read, Grep, Glob, Bash, Skill |
  | `security-researcher` | review-protocol, security-research | Read, Grep, Glob, Bash, Skill, WebFetch, WebSearch |

  No file under `plugin/`, `docs/` (except `docs/specs/`, which is history)
  or `README.md` names `security-engineer` except to say it was replaced.
- AC-14: `performance-reviewer` runs in its own worktree
  (`isolation: worktree`) with no Edit or Write tool. Its skill says that
  it writes benchmarks and measurement scripts only inside that worktree,
  through Bash, never as part of the change, and reports each number with
  the command that produced it.

### Run hygiene (`plugin/skills/tech-lead`)

- AC-15: Preflight. When the default branch has a remote, the lead fetches
  it. If the local default branch is behind, the lead asks the user before
  branching. After the user applies a proposal, the lead commits the
  applied `.millennium/` change on the feature branch, in its own commit.
  The skill shows how to get past the shell guard: stage the paths with a
  plain `git add` as its own command, commit in a separate command, and
  never quote the apply command in a commit message.
- AC-16: Worktree removal. When `git worktree remove` or the branch delete
  fails (the sandbox makes `.git/worktrees` read-only, or the harness still
  holds a lock), the lead records the path and branch and carries on. The
  summary ends with the commands that remove every recorded worktree and
  branch, for the user to run.
- AC-17: A stopped agent (usage limit, error, an end before its report) is
  resumed with SendMessage to the same agent, not replaced. The lead then
  checks its worktree with `git merge-base --is-ancestor <start> HEAD`
  before integrating.
- AC-18: The summary's "could not be run" list is a checklist. Each item
  names the check, the environment it needs (the deploy host, a real
  outside service), the command or step the operator runs, and the decision
  that depends on the result.

### Planning (`plugin/skills/solution-design`, `plugin/skills/tech-lead`)

- AC-19: An acceptance criterion that rests on an experiment quotes the
  measured artefact word for word and links its evidence (solution-design
  and tech-lead). `engineering-standards`: an engineer who finds a criterion
  that does not match its evidence reports it instead of building either
  version.
- AC-20: The spec template has a Re-checks section: verifications specific
  to the project that a kind of change triggers (for example, "changed
  model-facing text in `prompts/` → run probe X"). The package block has a
  `Re-checks` field, copied into fix packages too. The lead runs the
  re-checks in step 6, before merging.
- AC-21: The package block has an `Exclusive resources` field: an outside
  service, device or port that only one package may use at a time. The lead
  runs the packages that share one in sequence. A model endpoint that
  serves one request at a time is the skill's example. When the session's
  own model is such an endpoint, the lead dispatches one agent at a time.
- AC-22: When the change serves a client or consumer, solution-design asks
  which protocols and integration points the consumer already supports, and
  whether serving one of them makes custom client-side work unnecessary. The
  options say so.

### Eval harness (`evals/`)

- AC-23: `node evals/src/main.ts --endpoint URL --model NAME [--case GLOB]
  [--runs N] [--body-extra FILE] [--format text|json]` runs each matching
  case N times (default 3) against an OpenAI-compatible
  `/v1/chat/completions` endpoint, one request at a time. It prints each
  case's pass rate per check: text to stderr, and JSON to stdout with
  `--format json`. It exits 0 when every run completed, whether or not
  checks failed. It exits 2 when it could not run: the endpoint is
  unreachable (no connection could be made: refused, no route, no such
  host), an argument is bad, or a case is malformed. A request that times
  out, at the connection, before the headers or during the body, fails
  its run and the harness goes on with the next run (U-17): a model that
  thinks for too long, or without end, is an accepted risk the report
  shows as a timeout.
- AC-24: Checks read only the reply's `content`. A separate reasoning field
  (llama.cpp's `reasoning_content`) is never scored. The report gives its
  length per run, beside the content's length and the request's duration.
  `--body-extra FILE` merges a JSON object into every request body (for
  example, thinking off), and the report records it.
- AC-25: The system prompt for a case's agent is built from
  `plugin/agents/<agent>.md` and the skills it preloads, as pi's
  `systemPrompt` builds it, except that skill locations are rendered
  against a fixed root (SR-8). A test pins the result for one agent. A case
  may name a skill instead of an agent, for the roles that run as skills
  (the tech lead, solution-design).
- AC-26: A case is a directory holding `case.json` (the agent or skill, the
  task file, the checks) and the files the task inlines (a spec, a diff, a
  tree). The check kinds:
  - `review-json`: the reply holds a JSON report in the `review-protocol`
    format;
  - `finding`: a finding matches a file, a line range and a minimum
    severity;
  - `matches` and `not-matches`: regular expressions;
  - `package-plan`: every package block has every field, and no two
    packages' paths overlap;
  - `sections`: named headings are present.
- AC-27: Cases cover every role, at least:
  - tech lead: a spec from a short request; a package plan for a spec with
    three separable parts; triage of a findings list into the decision log,
    with a disposition and reason for each; an integration check that spots
    an out-of-scope file in a package's diff;
  - solution-design: options with trade-offs and a recommendation, asking
    rather than deciding;
  - threat-modeler: a small spec with an outside input;
  - software-engineer: a package block and a small codebase, answered with
    a change that names its tests and stays in its paths;
  - qa-tester: acceptance tests from a small spec, reading no
    implementation;
  - correctness-reviewer: a diff with a planted off-by-one;
  - maintainability-reviewer: a diff with a planted layer violation;
  - performance-reviewer: a diff with a planted quadratic loop over input;
  - security-reviewer: a diff with a planted path traversal;
  - security-researcher: a variant hunt for a known bug across three files.
- AC-28: The harness never executes, imports or writes model output. It
  caps each response at 1 MiB and times each request out (default 300 s).
- AC-29: Unit tests run offline against a fake endpoint (`node:http`):
  prompt assembly, each check kind, and the failure paths (endpoint down,
  non-200 status, malformed or oversized body, timeout). `scripts/verify.sh`
  runs them, and never calls a real model.
- AC-30: `docs/evals.md` covers running the harness, writing a case, the
  limits (single replies with inlined inputs, no tools), and the pilot.

### End-to-end pilot (`evals/pilot/`)

- AC-31: `evals/pilot/` holds a fixture project: a small repository with a
  millennium config, plus a short feature request with two separable parts
  and one outside input. `docs/evals.md` gives the steps to run it outside
  the sandbox:
  1. copy the fixture to a temporary directory and `git init` it;
  2. point pi at the user's model as an OpenAI-compatible provider;
  3. run `/skill:tech-lead` with the request.
  
  It also says what to bring back for analysis: the repository's git
  history, its spec and decisions file, and the final gate's report.
- AC-32: The pilot's result is recorded in the decisions file: how far the
  run got, where it went wrong, and the final gate's verdict. It feeds
  Phase 2.

### pi (`pi/`)

- AC-33: pi's `millennium_agent` tool starts `threat-modeler`,
  `security-reviewer` and `security-researcher`, and refuses
  `security-engineer` as an unknown agent. Under pi, `performance-reviewer`
  gets its own worktree and no edit or write tool. `docs/pi.md` says that
  pi agents, having no sandbox, can write the user's real Go caches.

### Phase 2: skills for smaller models (after the baseline and the pilot)

Phase 2, the pilot (AC-32) included, runs in a follow-up session on the
released 0.5.0 (U-19). This change delivers AC-34's baseline only.

- AC-34: A baseline of every case on the user's model is recorded in the
  decisions file. Each skill that a failing case or the pilot exercises is
  revised, and the case is run again. The summary reports each case's pass
  rate before and after. No case's pass rate falls, and each revised case's
  rises. Phase 2 gets its own package plan, shown to the user before
  dispatch.

## Non-goals

- Mixing models per role (user decision U-4). This change makes every role
  work on the small model alone.
- Redirecting Go caches automatically (U-5).
- Loosening any guard. AC-5 only tightens one.
- Per-agent token reports, an engine lint of the decision log, and loading
  only the convention guides of the components a change touches.
- Reviewing per package by default above a diff size.
- Multi-turn evals with tools inside the harness. The pilot covers the
  agentic loop.

## Constraints

- No third-party dependencies. The harness uses Node's standard library
  only, TypeScript run by Node's type stripping, as in `pi/`.
- The cache check runs once per engine run and probes only when a Go tool
  is about to run.
- The model endpoint serves one request at a time. The harness never runs
  two requests at once, and the pilot dispatches one agent at a time.
- An eval request times out after 300 s by default. A response is capped
  at 1 MiB.

## Runtime

- Engine: Linux, macOS and Windows; WSL2 on an NTFS drive (drvfs shows
  every file as the user's, mode 0777, without `metadata`); Claude Code's
  sandbox (bubblewrap on Linux, Seatbelt on macOS, where mode bits can say
  "writable" when the policy denies the write) with a read-only home and a
  per-session writable `TMPDIR`. Hooks run outside the sandbox. The engine
  runs no staticcheck. The Go toolchain is as installed. `go env -w`
  settings live in the `GOENV` file, with no variable set. `GOTOOLCHAIN`
  defaults to `auto` for users.
- Harnesses: Claude Code (agents from `plugin/agents`, worktree isolation;
  Edit and Write sit outside the sandbox, limited by permission mode and
  hooks) and pi 1.5.2 (the extension's `millennium_agent`,
  `pi/src/worktree.ts`; no sandbox; WebFetch and WebSearch map to curl).
- Evals: Node 24 on the dev box (type stripping on by default since Node
  23.6 and 22.18); undici `fetch` follows redirects and decompresses by
  default, and has its own 300 s headers and body timeouts, which only the
  `undici` package (not the standard library) can change: a non-streamed
  reply slower than 300 s failed as "fetch failed: Headers Timeout Error"
  whatever `--timeout` said (E2E-1). `node:http` and `node:https` have no
  such timeouts.
- The model, from 2026-12-06: llama-server serving
  `C:\models\qwen4\Qwen4-35B-A3B-UD-Q4_K_XL-00001-of-00002.gguf` (a
  mixture of experts, about 3B active, Q4_K_XL, `n_ctx` 262144), measured
  at about 1.7 tokens/s: one request can take tens of minutes. It may
  think long or without end (U-17). It has no web search or other tools,
  so a skill run on it cannot research (U-18).
- The model server, checked 2026-12-05 with `GET /v1/models`, has the
  shape of llama.cpp's `llama-server`: model
  `qwen3.8-flash-next-unsloth-ud-iq4_xs`, `n_ctx` 262144, one request at a
  time. It is a Qwen3-family model, which may think before it answers.
  Only commands outside the sandbox can reach it.
- Terminals can act on C1 controls and OSC 52 (clipboard writes), and bidi
  controls reorder what is shown.
- git: checking an opted-in repository needs git 2.31 or later
  (`GIT_CONFIG_COUNT`, `--path-format`); a repository that is not opted in
  works with any git (SR-30). `GIT_ALLOW_PROTOCOL` (2.12) blocks every
  transport on every supported git; `safe.bareRepository` takes effect
  from 2.38 and `GIT_NO_LAZY_FETCH` from 2.45. Ubuntu 22.04 ships 2.34, 24.04 ships 2.43, Debian 12 ships 2.39;
  the dev box has 2.53. The repository the hooks audit is found from the
  agent's `cwd`. Claude Code's sandbox lets an agent write its own
  `.git/worktrees/<id>` directory and its worktree's `.git` gitfile, so
  for those only the guard stands in the way: the guard is defense in
  depth, and the engine's own git calls are the boundary.

## Risk

Tier: standard.
- **Guard.** The engine's guard gains protected paths.
- **Harness.** It reads case files that agents and pull requests write, and
  sends repository text and an optional key to a URL the user names. It
  prints untrusted model output.
- **Agents.** The split changes which agent holds which tools.
- **Summary.** It prints commands for the user's unsandboxed shell.

No auth, money or crypto.

## Approach

The user's decisions are in the decisions file, U-1 to U-8:
- risk tiers;
- the security split;
- a committed harness;
- no per-role model mixing;
- Go caches by message, not redirect;
- `.git` protected now;
- the performance reviewer on Bash only;
- single-turn cases for every role plus a pi pilot.

Blockers were triaged against their design. The shell guard's refusals of
compound commands (14 forms reproduced, decisions file E-1 and E-4) are
the floor the user chose in round 7. That floor stays, and only the
message changes.

## Security requirements

From the threat model (decisions file, T-1 to T-30).

- SR-1 (AC-1, AC-2): The cache location is the go command's own answer
  (`go env GOCACHE`, run with the user's environment), never computed by
  the engine. The tool's environment is the engine's, unchanged.
  Test: a test-owned `GOENV` file that sets `GOCACHE` to a writable
  directory, with `HOME` read-only, passes. With `GOCACHE` set, the fake
  runner gets an environment equal to the engine's.
- SR-2 (AC-1): Writability is decided by creating and removing a file with
  `O_EXCL` in the location, or in its nearest existing ancestor, once per
  run. The probe leaves nothing behind, and the probe file's name is
  unpredictable. Test: a 0555 location blocks with the message; a writable
  one passes and leaves no file.
- SR-3 (AC-5): A test fails when `.git/config` or `.git/hooks` is removed
  from the protected paths. Edit and Write to `.git/hooks/pre-commit`,
  `.GIT/Hooks/x`, a symlink into `.git/hooks`, and the common directory's
  hooks from inside a worktree are denied. So is `echo x > .git/hooks/x`
  through the shell floor.
- SR-4 (AC-26): Every file a `case.json` names is checked before anything
  is read or sent:
  - it is relative, with no `..` segment;
  - it resolves inside the case directory, and it is a regular file, not a
    symlink;
  - it is under a per-file size cap, and the case under a per-case cap.
  
  `case.json` cannot name the endpoint, the model, headers or a key, and an
  unknown field makes the case malformed (exit 2). Test: a `../` path, an
  absolute path, a symlink out of the directory, an oversized file and an
  unknown field each exit 2, and the fake endpoint receives no request.
- SR-5 (AC-25): Agent and skill names match `^[a-z][a-z0-9-]*$` and exist
  under `plugin/agents` or `plugin/skills`. Anything else exits 2 before any
  request. Test: traversal names.
- SR-6 (AC-23): The key and the endpoint.
  - The key comes only from `MILLENNIUM_EVAL_API_KEY`, never a flag, and is
    sent only in `Authorization`.
  - Its value is removed from everything printed.
  - No redirect is followed: a 3xx fails the run and nothing is sent to
    its target (`node:http` follows none).
  - The endpoint is `http:` or `https:`, with no userinfo.
  - With a key, it must be https or a loopback host. Otherwise the harness
    exits 2 before connecting.
  
  Test: against a fake server:
  - a 401 body that echoes the header leaks no key to stdout or stderr;
  - a 302 to a second fake server sends that server nothing, and the run
    fails;
  - a userinfo URL exits 2 without printing the password;
  - a key with a non-loopback http endpoint exits 2 with no connection;
  - `data:` and `file:` endpoints exit 2.
- SR-7 (AC-23): Everything printed in either format, whether text from the
  network (reply, error body, status text) or a case name, has removed or
  visibly escaped:
  - C0 controls except newline and tab;
  - DEL;
  - C1 controls (U+0080 to U+009F);
  - the bidi controls U+202A to U+202E and U+2066 to U+2069.
  
  Reply excerpts in the text report are capped (4 KiB) and delimited as
  model output. Test: ESC[2J, an OSC 52 sequence, a `\r` overwrite, U+009B
  and U+202E are absent from both formats, and excerpts are capped.
- SR-8 (AC-25): The assembled prompt contains no absolute path of the
  machine. Test: assembling from two checkout paths gives identical bytes,
  which contain neither the home directory nor the working directory.
- SR-9 (AC-28): The size cap counts decoded bytes as they arrive and aborts
  past 1 MiB, whatever `Content-Length` or `Content-Encoding` say. The
  timeout covers the connection, the headers and the whole body. Test: a
  chunked body past the cap and a gzip body that inflates past it each
  fail the run; a one-byte drip after the headers times out.
- SR-10 (AC-23): A reply that timed out, was cut at the cap, came with a
  non-200 status or was malformed fails every check of its run,
  `not-matches` included. Test: an oversized reply on a case whose only
  check is `not-matches` has a pass rate of 0.
- SR-11 (AC-28): Model output is data.
  - `evals/src` imports no `node:child_process`, `node:vm` or
    `node:worker_threads`.
  - It has no `eval`, `new Function` or non-literal `import()`, and writes
    no file.
  - Parsed model JSON is read field by field, never merged or spread.
  
  Test: a source scan of `evals/src`, and a review JSON holding
  `{"__proto__":{"polluted":1}}` leaves `({}).polluted` undefined.
- SR-12 (AC-26): Case regular expressions are compiled when the case
  loads; an invalid one exits 2 before any request. Test: an invalid
  pattern.
- SR-13 (AC-29): The harness tests start their own server on 127.0.0.1,
  port 0, with `MILLENNIUM_EVAL_API_KEY` replaced by a test value, and
  contact only loopback. Test: assert both; `verify.sh` is read for the
  rest.
- SR-14 (AC-30): `docs/evals.md` covers three things:
  - exactly what is sent: the agent file, its skills and the case's files;
  - that the key is visible to every process and agent that inherits the
    environment;
  - to use no key for a local server, or a key scoped to that endpoint.
  
  It also says the pilot runs pi without a sandbox, so the fixture copy
  goes in a throwaway directory. Test: read the docs.
- SR-15 (AC-33): A pi test pins each agent's tools and worktree flag from
  `plugin/agents`:
  - `security-reviewer`: no edit, no write, no worktree;
  - `threat-modeler` and `security-researcher`: no edit, no write;
  - `performance-reviewer`: a worktree, with no edit or write;
  - `security-engineer`: refused.
  
  Test: the pi test fails if a security agent or the performance reviewer
  gains edit or write.
- SR-16 (AC-13): The tech-lead skill sends security work only to the three
  agents, by name, never to a general-purpose agent or to
  `security-engineer`. When an agent type is unavailable, the lead stops
  and tells the user. Test: read the skill.
- SR-17 (AC-14): The performance-reviewer agent and its skill write only
  inside its own worktree. They never write to the lead's checkout, another
  worktree or `tests/acceptance`. The tech-lead skill never merges, picks
  or copies a performance-reviewer branch. Test: read the agent file and the
  skills.
- SR-18 (AC-8): After the review panel returns and before triage, the lead
  checks that `git status --porcelain` in its checkout is unchanged and that
  `git rev-parse HEAD` equals the head commit it gave the reviewers. Any
  difference is a blocking finding. Test: read the skill.
- SR-19 (AC-16): The removal commands in the summary use the names recorded
  from the dispatch results, single-quoting each path and branch. A name
  that starts with `-` or has a character outside `[A-Za-z0-9._/-]` is not
  printed as a command; it is reported for the user to inspect. Test: read the
  skill, plus a tech-lead eval case.

- SR-20 (R1-SEC-2, U-10): every filter driver the pinned effective config
  names is neutralised (`clean=`, `smudge=`, `process=` empty,
  `required=false`) through `GIT_CONFIG_COUNT`/`GIT_CONFIG_KEY_n`/
  `GIT_CONFIG_VALUE_n`, appended after any inherited count, which carries
  any subsection name (`-c` misreads a name holding `=`). Test (gitrepo,
  real git): drivers named `a=b`, `-x` and `A.B`, each with a
  marker-touching `clean` and `process`, `.gitattributes`, and stat-dirty
  same-size files: `Changes` and `ChangedLines` succeed and no marker
  exists; dropping any one override makes its marker appear.
- SR-21: the listing is `git config --null --get-regexp '^filter\.'` (or
  `config list -z`), split as git splits keys (section to the first dot,
  variable after the last). A key it cannot split, a listing error, or more
  drivers than a cap blocks with the reason. Test: a parser table, and a
  malformed config that makes `Changes` return the reason.
- SR-22: `required=false` is set for every listed driver. Test: a
  `required=true` driver, neutralised, passes; without the override it
  fails with git's "clean filter ... failed".
- SR-23: both working-tree diffs pass `--ignore-submodules=dirty`, so git
  starts no `git status` in a nested repository. Test: a gitlink to a nested
  repository whose own config has a marker filter and a stat-dirty file: no
  marker; a change of the gitlink's commit still shows.
- SR-24 (U-15, U-16): every git call runs with `GIT_ALLOW_PROTOCOL=%`
  and `GIT_NO_LAZY_FETCH=1`, so no call fetches on any supported git,
  whatever makes a remote a promisor (`remote.<r>.promisor`,
  `extensions.partialClone`, `remote.<r>.partialclonefilter`) or names its
  transport. The allowlist holds one word, `%`: an empty value is the list
  of one empty name, which allows a remote helper named `` (from
  `remote.<r>.vcs` = empty or a `::x` URL) and so a repository alias
  `alias.remote-`; `%` names no helper git ships, and before git 2.54 no
  alias can be named `remote-%` (git refuses the key). Git 2.54 added
  subsection aliases (`[alias "remote-%"] command = ...`), so every call
  also passes `-c alias.remote-%.command=` (U-20): command-line config
  wins over the repository's, and git refuses to run an empty alias. Test: a `file://` blobless clone whose only
  promisor setting is `partialclonefilter`, with `protocol.allow=always`,
  `protocol.file.allow=always` and a marker `remote.origin.uploadpack`;
  and, separately, `remote.origin.vcs` set to empty, to `none` and to `%`,
  and `remote.origin.url` set to `::x`, each with a matching
  `alias.remote-<name>` that drops a marker where git accepts the key:
  with `GIT_NO_LAZY_FETCH` removed, reading a missing blob errors and
  leaves no marker; with the empty allowlist, the empty-helper cases leave
  the marker.
- SR-25: one `rev-parse` pins the git dir, common dir and top level; the
  listing and every later call run with `GIT_DIR`, `GIT_COMMON_DIR` and
  `GIT_WORK_TREE` set to them. Test: open a worktree, rewrite its gitfile to
  a git dir whose commondir has a marker filter, call `Changes`: no marker,
  and the root is unchanged.
- SR-26: every git call passes `-c safe.bareRepository=explicit`. Test:
  opening a bare-layout directory with `core.worktree` elsewhere errors
  instead of returning the decoy; a linked worktree still opens.
- SR-27 (U-13): the engine checks git's version and blocks below 2.31 with
  a message, in an opted-in repository. Test: fake version strings at and
  below the bound.
- SR-30 (R2-CR-1, R2-CR-2): a repository that is not opted in exits 0 on
  every hook, whatever its git config (filter keys without a driver, more
  drivers than the cap, a malformed inherited `GIT_CONFIG_COUNT`) and
  whatever the git version; only the two working-tree diffs need the filter
  listing, and calls that read only objects never list it. Test: hook
  tests in a repository that is not opted in, with each of those configs
  and with a fake git 2.30, allow writes and stops.
- SR-28 (R1-SEC-1, U-11): Edit, Write and the shell floor deny, everywhere,
  case-folded, read as Win32 reads names (8.3 `git~1` included), as named and
  as resolved: `.git/commondir`, `.git/config.worktree`,
  `.git/worktrees/*/{commondir,gitdir,config.worktree}`, everything under
  `.git/modules/`, and any path whose final segment is `.git`. Test: a
  `guard_test.go` table: denied `.GIT/Worktrees/x/CommonDir`,
  `.git./commondir`, `.git/worktrees/x/gitdir::$DATA`, `sub/.Git.`,
  `.git/modules/s/config`, `.git/commondir`, `.git/config.worktree`, a
  symlink resolving to `sub/.git`, `GIT~1/config`; allowed
  `.git/objects/ab/cd`, `.git/worktrees/x/HEAD`, `.gitignore`, `.github/x`,
  `x.git`; removing any entry fails its row.
- SR-29: the shell floor denies writing commands that name the SR-28 paths
  or their leads (`echo x > .git/worktrees/a/commondir`,
  `cd .git/worktrees/a && echo x > commondir`, `ln -s /e sub/.git`,
  `echo x > ../.GIT/modules/s/config`) and still allows
  `cat .git/worktrees/a/commondir`. Test: `guardshellfloor_test.go`;
  `TestShellGuardConverges` changes only by these denials (AC-6).

## Re-checks

- A change to `plugin/agents/` or `plugin/skills/`: run the eval cases of
  the changed roles against the user's model, when it is reachable, and
  report the pass rates.
- A change to `pi/src/agents.ts`: `node --test` in `pi/` and the type
  check, as `scripts/verify.sh` runs them.
- A change to the guard's protected paths: the shell guard's sweep test
  (`TestShellGuardConverges`) and the Windows CI workflow.

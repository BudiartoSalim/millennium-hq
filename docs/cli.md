# Commands

```
millennium-code-qc gate [--base REV] [--require-config] [--proposal FILE] [--tier fast|full] [--format text|json]
millennium-code-qc audit [--path PATH] [--proposal FILE] [--tier fast|full] [--format text|json]
millennium-code-qc discover [--format text|json]
millennium-code-qc scope --base REV --allow PATTERN [--allow PATTERN ...] [--format text|json]
millennium-code-qc hook
millennium-code-qc stats [--project PATH] [--days N] [--format text|json]
millennium-code-qc config validate
millennium-code-qc config explain PATH
millennium-code-qc config apply [--local] [--confirm DIGEST] [PROPOSAL]
millennium-code-qc config export [--local]
millennium-code-qc convention list [--local]
millennium-code-qc convention show [--local] NAME
millennium-code-qc convention new [--local] [--from PACK] NAME
millennium-code-qc version
```

Run them anywhere inside the repository. Paths are relative to the current
directory. Each command acts on the repository of the current directory
and on no other: `CLAUDE_PROJECT_DIR` never
points a command at the session's project, and a command never looks for
repositories in the folders above its own. The variable only adds to the
folders whose tools the engine does not trust (see
[Checks: the programs the engine runs](checks.md#the-programs-the-engine-runs)).

## Exit status

| Status | Meaning |
|---|---|
| `0` | The check passed, or the repository is not opted in (no config). |
| `2` | Anything else: findings, an invalid config, a missing tool, an internal error, a usage error. |

The engine never exits 1. Claude Code hooks block only on exit status 2 and
treat 1 as a non-blocking error, so a check that could not run must not look
like one that only warned. Any caller that treats non-zero as failure (a git
hook, a CI step) works unchanged.

## `millennium-code-qc gate`

Checks a change: everything that differs from a base revision, staged,
unstaged and untracked files alike. This is what the plugin's hooks and the
tech lead run.

Device files and other special files hold no code and are not part of the
change. Claude Code's sandbox protects paths such as `.mcp.json`, `.bashrc`,
`.vscode` and `.claude/agents` where they do not exist by mounting a device
over them while a sandboxed command runs; outside the sandbox these show up
as empty untracked files that vanish when the command ends. So an untracked
path with one of those names (shell profiles, `.gitconfig`, `.gitmodules`,
`.ripgreprc`, `.mcp.json`, `.vscode`, `.idea`) at any depth, or directly
inside a `.claude` directory, is left out when it is empty or already gone. Any other path that git lists but that
is gone when the engine looks blocks the gate; run it again.

A changed gitlink (a submodule's commit) and an untracked nested repository
outside every component hold no file of the repository: they are left out,
and every report names each (`left out: "<path>", <why>`). One inside a
component, at its root or holding it blocks; see
[Nested repositories and gitlinks](checks.md#nested-repositories-and-gitlinks).
`audit` treats them the same way, with every gitlink in the index, and
`audit --path` also sees the one that holds its path.

| Flag | Default | Meaning |
|---|---|---|
| `--base REV` | `HEAD` | Compare against REV instead, for example `--base main` to check a whole branch. An empty value (`--base ""`, from an unset variable, say) is refused rather than read as `HEAD`. |
| `--require-config` | off | Block when the repository has no config. Use it where a missing config must never look like a pass, such as the tech lead's final run or your own CI. |
| `--proposal FILE` | | Check the change against the config in a proposal instead of the repository's, for a change that only passes once the proposal is applied (code moved to a convention's default paths, say, with the `layers` override that mapped the old ones dropped). The proposal is validated as `config apply` would, and nothing is written. Its config and the packs it adds are used (a proposal of packs alone is checked with the committed config, so it needs one); its dependency approvals and a local config are not. The report says it ran against a proposal, since the hooks keep the repository's config until you apply it. The repository's own config must still be readable, or absent and never committed: a config that is broken, or deleted from the working tree, blocks. `--require-config`, which is about the repository's own config, cannot be combined with it, and an empty value is refused. |
| `--tier` | `full` | `fast` skips the test runs and the other checks that run the project's own code, such as mypy (what hooks use on every agent turn); `full` also runs the tests and measures coverage of the changed lines. A check the config asks for that the fast tier does not run is named on every report (`not run: mypy ...`). |
| `--format` | `text` | `text` writes a report to stderr; `json` writes a machine-readable report to stdout. |

Existing code is judged leniently, new code strictly:

- new files and new functions must meet every limit;
- an existing function that already exceeded a limit may stay over it, but
  must not get worse;
- only imports the change adds are held to the layer rules.

Example:

```
$ millennium-code-qc gate
millennium-code-qc: BLOCKED (findings: 2, changed files: 3)
  by rule: structure/function-length 1, structure/layer-import 1
  [structure/function-length] internal/application/usecase/sync.go:40: Sync.Execute has a length in lines of 72; the limit is 50
  [structure/layer-import] internal/domain/user.go:5: domain code must not import application code ("svc/internal/application/port"); domain may import no other layer
```

## `millennium-code-qc audit`

Checks existing code instead of a change, holding every file to the full
rules, with no allowance for code that was already over a limit. Use it to plan
a refactor: the report's "by rule" line shows where the work is.

It audits the files in the working tree: tracked files deleted from it,
special files and the sandbox's empty placeholders (see `gate`) are left out.

| Flag | Default | Meaning |
|---|---|---|
| `--path PATH` | whole repository | Audit only this directory or file. An empty value is refused. |
| `--proposal FILE` | | Audit against the config in a proposal instead of the repository's: a dry run before `config apply`. The proposal is validated as `config apply` would, and nothing is written. Works in a repository without a config; a config that is broken, or deleted from the working tree while committed, still blocks. The report says it ran against a proposal. |
| `--tier` | `full` | As for `gate`. In an audit the full tier requires every executable line of tested layers to be covered. |
| `--format` | `text` | As for `gate`. |

An audit needs a config, or a proposal; without either there are no rules to
audit against.

## `millennium-code-qc discover`

Inspects a repository that has no config yet, for `/millennium:adopt-project` and
`/millennium:init-project`, and drafts a proposal:

```
$ millennium-code-qc discover
millennium-code-qc discover: 2 modules
  services/game/api (go.mod): go 42 files, 12 test files
    clean-architecture: 30 of 30 go files in its layers
  services/game/web (package.json): typescript 18 files, its dependencies suggest react-feature-based
    react-feature-based: 4 of 15 typescript files in its layers
  outside any module: shell 3 files
```

followed by the draft proposal. A module root is a directory with `go.mod`,
`package.json`, `pyproject.toml`, `setup.py` or `requirements.txt`. A
convention is drafted where its default layout places at least half of a
module's non-test files in a layer, the one placing the most where several
do. A pack whose `suggest.dependencies` names a package in the module's
`package.json` (react-feature-based names `react`) is preferred: such a
module is matched only against the packs it hints at, and other modules only
against packs without hints. The project's own packs in
`.millennium/conventions/` take part. Modules that fit no pack get no
convention and a reason. In JSON, each module's `hints` lists the packs its
dependencies suggest. Each top-level directory with code outside
any module, such as `scripts`, gets a component of its own.

It reads file names and `package.json` only, runs nothing from the
repository, and writes nothing. `--format json` prints the modules, the
counts and the draft (`proposal`) as JSON.

## `millennium-code-qc scope`

Checks that a branch stays inside its work package. The tech lead runs it in
an engineer's worktree before merging, so it holds however the files were
written. A gitlink the branch changes and an untracked nested repository
are changed paths too, though no gate reads them: each must be inside the
package's paths, and one at a protected path is flagged.

| Flag | Meaning |
|---|---|
| `--base REV` | The revision the change started from: the feature branch's base, such as `main`, or, for one engineer's worktree, the commit it was dispatched from, so other packages merged before it are not reported. |
| `--allow PATTERN` | A path the package may change; repeat it. `**` matches any depth: `services/game/api/internal/domain/**`. |

| Rule | Fires when |
|---|---|
| `scope/out-of-scope` | A changed file matches no `--allow` pattern. |
| `scope/acceptance-test-changed` | The branch changes an acceptance test. |
| `scope/protected-path` | The branch changes a protected path (see [Hooks](hooks.md)): `.millennium/`, the project's Claude settings (`.claude/settings.json`, `.claude/settings.local.json`), pi's project settings or extensions (`.pi/settings.json`, `.pi/extensions/`), git's config and hooks (`.git/config`, `.git/hooks/`), the files that choose which git directory git reads (`.git/commondir`, `.git/config.worktree`, a linked worktree's `.git/worktrees/<name>/commondir`, `gitdir` and `config.worktree`), a submodule's git directory (`.git/modules/`), or a path whose last segment is `.git` (a gitfile or a symlink). They are matched as the guard matches them: anywhere in the path (`sub/.millennium/config.json`, `pkg/.pi/extensions/a.ts`), without regard to case (`.Claude/Settings.json`), and with each name read as Windows opens it (`settings.json.`, `settings.json::$DATA`, the short names `GIT~1` and `SETTIN~1.JSO`). It also fires for a changed path that ends with a leading part of a protected path, `.pi`, `.claude`, `.git/worktrees` or `.git/worktrees/<name>` (`.pi`, `sub/.Claude`), matched the same way: in git such a path is a file or a symlink in place of the directory that holds protected paths, and a symlink `.pi` to `conf` makes the branch's `conf/extensions/x.ts` an extension pi loads. It fires even inside the `--allow` patterns. |

## `millennium-code-qc hook`

Handles one hook event from stdin, in Claude Code's hook event format. The
plugin's hooks call it, and millennium's pi extension translates pi's events
into the same format; see [Hooks](hooks.md) and [pi](pi.md). It exits 0 with
its answer on stdout, and 2 when it cannot decide, which blocks. Unlike
the other commands it checks the session's project as well as the
repository of the event's `cwd`: the repository `CLAUDE_PROJECT_DIR` lies
in, or, when that is not set (as under pi), the one the event's `cwd` lies
in, with every opted-in repository around it (see
[Which repositories the hooks check](hooks.md#which-repositories-the-hooks-check)).
`Stop` and `SubagentStop` are answered alike.
The engine command named in the session briefing is the launcher under
`MILLENNIUM_PLUGIN_ROOT` (set by the pi extension) or `CLAUDE_PLUGIN_ROOT`
(set by Claude Code).

`PostToolUse` and `MessageEnd` are **observe events**: the engine records
them — a tool call, a subagent run, or a message's token usage, see
[`stats`](#millennium-code-qc-stats) — and exits 0 with no output. They run
no gates and load no config. Their measurement fields (`duration_ms`,
`tool_use_id`, `harness`, the `tool_response` counters, `model`, `usage`)
are all optional and decoded leniently: a malformed value drops the field,
never an error answer, and unknown fields are ignored, as always. The
`MessageEnd` `usage` fields are `input_tokens`, `output_tokens`,
`cache_read_tokens` and `cache_write_tokens`; the `tool_response` counters
are Claude Code's own names (`totalTokens`, `totalDurationMs`,
`totalToolUseCount`, `usage`, `modelsUsed`). An observe event's answer
never depends on its parse: the engine reads the event's name leniently
from the event's bytes, and one named `PostToolUse` or `MessageEnd`
answers 0 with no output however broken the rest of its bytes are —
malformed or missing core fields included — with no record, whenever its
own name lies within the first 4 MiB the engine reads, as every real
event's does: both harnesses serialize the name early. An event too large
or malformed for the engine to read its name that way, and one the bytes
do not name that way, keeps the strict answer it always had: the core
fields (`cwd`, `hook_event_name`, `tool_name`, …) of every event that
decides something are strictly parsed, and a malformed or
oversized `Stop`, `PreToolUse` or other enforcing event exits 2. See
[Measurements](design.md#measurements).

## `millennium-code-qc stats`

Reports what the engine measured. The engine appends records of gate runs,
tool calls, subagent runs and token usage to local files — one JSON line per
event, one file per day, kept for 90 days — in the engine's plugin data
directory, through the same trusted-directory rules as the hooks' state
folder. Records hold no content: timestamps, kind, harness, project path,
session id, gate/tool/model names, durations, token counts and outcome, and
nothing that could hold prompts, tool arguments, tool results, command text
or file contents. Nothing is ever sent anywhere: the engine performs no
network I/O for measurements. Measurements are best-effort: a store that
cannot be written changes no verdict, no report and no exit status. See
[Measurements](design.md#measurements).

The fields a record copies from a hook event are bounded, and a value past
its bound is dropped, never truncated, so no record holds a fragment of
something longer:

| Field | Bound (bytes) |
|---|---|
| tool name | 512 |
| model name | 128 |
| session id | 200 |
| project path | 512 |
| `tool_use_id` | 200 |
| harness | 64 |

A dropped tool name leaves the event with nothing to record, so the tool
call is not recorded at all; the other dropped fields leave the record,
empty of that field.

| Flag | Default | Meaning |
|---|---|---|
| `--project PATH` | every project | Only records of this project: the path itself, or paths under it. A relative path is resolved against the current directory; an empty value is refused. Projects are compared as cleaned paths: no case folding, no symlink resolution. |
| `--days N` | `30` | How many days back to aggregate, from 1 to 366. |
| `--format` | `text` | `text` writes the report to stderr, where the other text reports go; `json` writes a machine-readable report to stdout. |

What is recorded: a `gate_run` for every `gate` and Stop/SubagentStop run
that executed gates (one per repository a Stop checked); a `tool_call` for
every `PostToolUse` hook — successful completions only, since Claude Code
reports failures as `PostToolUseFailure`, which millennium does not wire;
an `agent_run` from the `Task`/`Agent` `tool_response` counters; an
`llm_usage` from a `MessageEnd` event, which pi's extension emits and Claude
Code does not. Claude Code's subagent `totalTokens` covers the final API
request only, not the whole run; the record says so by carrying it as given.

The report gives the counts and durations by kind, a per-gate time table
(most time first) and the token totals, and exits 0. Usage errors exit 2 like
every other command. A corrupt or unreadable store degrades the report —
malformed lines are skipped and reads are bounded — it never crashes the
command.

```
$ millennium-code-qc stats
millennium-code-qc stats: 139 records, last 30 days (every project)
  gate_run: 3, 45210 ms
  tool_call: 120, 32100 ms
  agent_run: 4, 9000 ms
  llm_usage: 12
  gates:
    "structure": 3 runs, 12000 ms total, 4000 ms avg
    "tests": 3 runs, 9000 ms total, 3000 ms avg
  tokens: 1650 total (100 in, 50 out, 10 cache read, 5 cache write)
```

With `--format json`, one JSON object on stdout carries the same numbers —
exact integer sums of the recorded lines: `records`, `days`, `project` (when
filtered), `counts` and `duration_ms` by kind, the `gates` table and
`tokens`.

## `millennium-code-qc config validate`

Validates `.millennium/config.json` and reports every problem at once. Exit
status 2 when the config is invalid or missing.

## `millennium-code-qc config apply`

Applies a proposal (default `millennium.proposal.json` at the repository
root), a new config, convention packs, dependency approvals, or several of
them, after showing what it writes and what it loosens; see
[Configuration](configuration.md#changing-the-config-proposals-and-config-apply),
[Proposing a convention pack](configuration.md#proposing-a-convention-pack)
and [Approving a dependency](configuration.md#approving-a-dependency). Pack
folders named in the proposal are read relative to the proposal's own
folder.

| Flag | Meaning |
|---|---|
| `--local` | Apply as this machine's local config, outside the repository. |
| `--confirm DIGEST` | Confirm without a terminal, with the digest a previous run printed. A digest that does not match the proposal is refused. |

## `millennium-code-qc config export`

Prints the config (`--local`: the local config) as a proposal on stdout.

## `millennium-code-qc config explain PATH`

Shows which rules apply to one file: whether it is excluded, its language, the
component that owns it and that component's root, its layer under each
convention, and the limits. Use it when a finding is surprising.

```
$ millennium-code-qc config explain services/game/api/internal/domain/server.go
services/game/api/internal/domain/server.go
  language:  go
  component: services/*/api (root "services/game/api")
  clean-architecture: layer domain
  limits:    function length 50 lines (test files exempt), nesting depth 3, cognitive complexity 15
```

## `millennium-code-qc convention list`

Lists every convention pack a config can name: its name, where it comes from
(`builtin`, `project` for `.millennium/conventions`, `local` beside a local
config) and the languages it governs. `--local` lists the packs beside this
machine's local config instead of the repository's.

```
$ millennium-code-qc convention list
clean-architecture       builtin  go, typescript, python
hexagonal                project  go
react-feature-based      builtin  typescript
```

## `millennium-code-qc convention show NAME`

Prints one pack: its languages, function limits, discovery hints, each layer
with what it may import, whether it may import third-party code, needs tests
or is isolated, the default paths per language, and its guide. Agents use it
to read a guide that did not fit in their briefing.

## `millennium-code-qc convention new NAME`

Writes a new pack to edit, copied from an existing one, to
`millennium.proposal/conventions/NAME/` (git-ignored), and prints a proposal
that adds it; see [Writing a convention](conventions/writing-a-convention.md).
It refuses a name a pack already has, and an existing draft. Flags may come
before or after NAME.

| Flag | Default | Meaning |
|---|---|---|
| `--from PACK` | `clean-architecture` | The pack to copy. |
| `--local` | off | Look up names among the packs beside the local config. |

Agents may run it: it writes only the draft. Only `config apply` adds the
pack to the rules.

## JSON reports

With `--format json`, `gate` and `audit` write one JSON object to stdout:

```json
{
  "status": "blocked",
  "files": 3,
  "gates": ["toolchain", "structure"],
  "findings": [
    {
      "gate": "structure",
      "rule": "layer-import",
      "message": "domain code must not import application code (...)",
      "file": "internal/domain/user.go",
      "line": 5
    }
  ]
}
```

`status` is `pass`, `blocked`, `not-enabled` or `error`; an `error` report
carries an `error` message instead of findings. `disabled` lists the checks
the config switched off, each with its `reason`, its `paths` when it is
limited to some, and the number of findings it `suppressed`. `proposed` is `true` when the run used a proposal's config
(`--proposal`) rather than the applied one. `leftOut` lists the nested
repositories and gitlinks no gate read, each with its `path` and its
`reason` (`nested-repository` or `gitlink`), and is absent when there are
none. `notRun` lists the project tools the config asks for that the run's
tier did not start, each with its `tool` and the `reason` the config asks
for it (`{"tool": "mypy", "reason": "python.typeCheck is \"mypy\""}` in the
fast tier), and is absent when there are none: a pass that lists them was
not checked by them. `file` and `line` are left out when a finding is not
about one place.

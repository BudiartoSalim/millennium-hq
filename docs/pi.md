# millennium in pi

[pi](https://github.com/earendil-works/pi) is a terminal coding agent with an
extension API but no subagents and no sandbox. millennium supports it through
a pi package: the same engine, skills and agent definitions as the Claude
Code plugin, wired in by a small extension (`pi/src/`). This page covers what
works the same, what differs, and what pi cannot enforce.

Tested against pi 1.5.2.

## Install

You need pi (Node.js 22.19 or newer), git, `curl` or `wget`, and `sha256sum`
or `shasum`, plus your languages' toolchains as for Claude Code (see
[Getting started](README.md#getting-started)). On Windows, install Git for
Windows: the extension runs the engine's launcher with Git Bash.

```
pi install git:github.com/BudiartoSalim/millennium-hq
```

This installs for your user. Add `-l` to install it for the project only
(`.pi/settings.json`, which pi reads once you trust the project). To pin a
version, add `@<commit>` to the source.

The engine is fetched the same way as in Claude Code: on the first session,
the launcher downloads the release named in `plugin/code-qc.lock`, refuses it
unless its SHA-256 matches, and keeps it beside the package. To use an engine
you built, set `MILLENNIUM_CODE_QC` to its absolute path before starting pi.

## Use

Skills are pi skill commands: `/skill:<name>` where Claude Code has
`/millennium:<name>`.

1. **Opt a repository in** with `/skill:init-project` (new project) or
   `/skill:adopt-project` (existing code). Apply the proposal yourself with
   the command the agent gives you; pi's `!` prefix runs it from the session.
   `config apply` also writes Claude Code's settings, which pi ignores.
2. **Work.** Every session in an opted-in repository is checked: the guard
   blocks tool calls that break the rules, and an agent that finishes while
   the fast gates fail is sent back with the findings.
3. **Lead a change** with `/skill:tech-lead <task>`. In pi the tech lead runs
   in your session; it starts the other agents with the `millennium_agent`
   tool.

## How it works

The extension translates pi's events into the engine's hook protocol (the
format Claude Code's hooks use) and runs `millennium-code-qc hook` through
the plugin's launcher, exactly as the Claude Code hooks do.

| pi event | What happens |
|---|---|
| `session_start` | The engine briefs an opted-in session (the same text as Claude Code's SessionStart hook, with the guides of the repository's conventions). The briefing, plus how to read the skills in pi, becomes a `millennium` section of every run's system prompt. Agents started by `millennium_agent` load the extension, so they get it too. |
| `tool_call` | The guard checks `read`, `edit`, `write`, `grep`, `find`, `ls`, `bash` and `powershell`, including calls a codemode script makes. A call the guard cannot check (no engine, a timeout, unexpected output) is blocked. |
| `agent_before_settle` | When an agent finishes, the fast tier of the gates runs. While it fails, the findings go back to the agent and pi continues the run, up to 3 times in a row; then you get a warning that the work is **not** done. |
| `tool_execution_end` | Local measurements, main session only: the engine records every successful tool completion as a tool call (tool, duration). The `millennium_agent` tool's result carries the agents' summed token usage, which the engine records as a subagent run. A failing engine call is dropped silently: the session never sees it, and nothing is retried. |
| `message_end` | Local measurements, main session only: each assistant message's model and token usage are recorded by the engine. A failing engine call is dropped silently. |

The measurements are local only — records live in the engine's plugin data
directory and hold no content — and are reported by
[`millennium-code-qc stats`](cli.md#millennium-code-qc-stats). Every event
pi sends names `harness: "pi"`, so pi's records are never labelled as Claude
Code's. A process started as an agent (`MILLENNIUM_AGENT` set) sends no
observe events: the parent's `millennium_agent` tool summarizes that
process's tool time and token usage once, into the `agent_run` record, so
they are never counted twice; the agent's own Stop still records its gate
runs.

Each hook checks the repositories that
[Which repositories the hooks check](hooks.md#which-repositories-the-hooks-check)
describes. pi sets no `CLAUDE_PROJECT_DIR` and runs every hook in the
folder its process started in, so that folder stands for the session's
folder: the repository it lies in, and every opted-in repository around
it, are checked on every tool call and every finish, and a folder from
there up to the root that holds `.millennium/config.json` but no `.git`
(a renamed `.git`) blocks every hook. An agent that `millennium_agent`
starts in a worktree under `.pi/worktrees/` is a pi process of its own,
so its worktree is its session's folder, with your checkout around it:
when it finishes, the gates run in both, and failing work left in your
checkout sends it back too.

The guard resolves each tool's path the way pi does (`@` prefix, `~`,
`file://` URLs, relative paths) and writes the absolute path back into the
call, so the tool touches the file that was checked.

pi's `ls` is guarded like a search: the qa-tester agent may not list a
component's files any more than it may search them.

### Agents: the `millennium_agent` tool

pi has no subagents, so the extension adds one tool that runs millennium's
agents as separate pi processes (`pi --print --mode json`). The agents come
from the same files as in Claude Code (`plugin/agents/*.md`): each process
gets the agent's instructions and preloaded skills as an appended system
prompt, the pi tools matching the agent's Claude Code tools, and its role.

The tool starts software-engineer, correctness-reviewer,
maintainability-reviewer, performance-reviewer, threat-modeler,
security-reviewer, security-researcher and qa-tester. Any other name,
including the former `security-engineer`, is refused as an unknown agent.

Nothing else has to be installed. Agents started by another package, such as
`pi-subagents`, are not covered by millennium's promise that an agent's work
is checked before it counts as finished: the package may report an agent as
completed before the check ends.

- **Checked skills.** Each skill an agent's file lists must be a plain name,
  after an optional `millennium:` prefix: lower-case letters, digits and
  `-`, starting with a letter, at most 64 characters. Its `SKILL.md` must be
  a regular file (not a link) that resolves inside the plugin's `skills/`
  folder, of at most 128 KiB. Otherwise the agent is not started, and the
  task fails with an error naming the agent's file and the skill's name.
  The prompt gives each skill's location as an absolute path, since the
  agent opens a skill's references by it.
- **Fresh context.** An agent sees only the task text.
- **Parallel.** Up to 4 tasks in one call run at once.
- **Worktrees.** The agents whose definition says `isolation: worktree`
  (software-engineer, correctness-reviewer, performance-reviewer, qa-tester)
  get a git worktree at `.pi/worktrees/<id>` on a branch `millennium/<id>`,
  created from `HEAD`. Commit before starting them; `config apply`
  git-ignores `.pi/worktrees/`. The others work in your session's directory.
- **Tools.** maintainability-reviewer, performance-reviewer and the three
  security agents get no `edit` or `write` tool. The performance reviewer
  writes its benchmarks through `bash`, in its worktree.
- **Roles.** Each process carries `MILLENNIUM_AGENT` and `MILLENNIUM_AGENT_ID`
  in its environment, and the guard applies that role's rules: the engineer
  cannot change acceptance tests; the qa-tester cannot read code.
- **Resume.** The result names each agent's id; `resume` with that id
  continues the agent with its context (Claude Code's SendMessage), one task
  at a time. Sessions are kept in `~/.pi/agent/millennium/state/agents/`.
- **Measured.** The tool result carries the agents' summed token usage, so
  the engine records each run's duration and tokens as a subagent run.
- **Every agent is guarded.** Each process loads this extension with
  `--extension`, whatever your pi settings say, and gets no agent tool of its
  own.
- **The model** is your session's model.

The tech-lead agent is not offered: in pi the tech lead is the `tech-lead`
skill in your session.

## Differences from Claude Code

| | Claude Code | pi |
|---|---|---|
| Skills | `/millennium:<skill>` | `/skill:<skill>` |
| Agents | subagents | the `millennium_agent` tool (separate pi processes) |
| Protected paths for shell commands | the OS sandbox denies writes | best-effort command matching only |
| Web access for agents | WebFetch, WebSearch | none built in; agents use `curl` |
| Engine command in the skills | `${CLAUDE_PLUGIN_ROOT}` is filled in | the session's `millennium` section names the command |
| Background agents | yes | the tool waits for its tasks to finish |

The engine treats `.pi/settings.json` and `.pi/extensions/` as protected
paths in every harness: a project extension runs inside pi and could switch
millennium's off.

## What pi cannot enforce

- **No sandbox.** pi does not restrict what a shell command can write, so
  `.millennium/`, `.pi/settings.json` and `.pi/extensions/` are protected from
  shell commands only by pattern matching, which a determined command can
  evade. The edit and write tools are blocked reliably. For hard guarantees,
  run pi in a container or VM with those paths read-only (see pi's
  `docs/containerization.md`). The tech lead's final full gate
  (`millennium-code-qc gate --tier full --require-config`) still decides
  whether work is done.
- **Your real Go caches.** With no sandbox, every agent's shell commands,
  and the gates the extension runs for them, use your own Go build cache
  (`go env GOCACHE`, such as `~/.cache/go-build` on Linux) and module cache
  (`go env GOMODCACHE`, by default `~/go/pkg/mod`). An agent can write
  there, and what it writes is used by the gates and by your own builds
  afterwards. Agents inherit pi's environment, so to keep them out of your
  caches, start pi with `GOCACHE` and `GOMODCACHE` pointing at scratch
  directories, or run pi in a container.
- **Tools outside the repository.** The engine runs no `git`, `go`,
  `node`, Python, `bash` or `shellcheck` from the repository or its
  worktrees (see
  [Checks: the programs the engine runs](checks.md#the-programs-the-engine-runs)),
  but with no sandbox an agent can write any folder you can, such as
  `~/.local/bin`, and a tool it puts there on `PATH` runs from the gates.
  pi sets no `CLAUDE_PROJECT_DIR`, so the folders agents write are worked
  out from the working directories alone (each hook's is the folder its pi
  process started in), and the engine keeps its copies
  of TypeScript in your user cache directory. The extension's own git
  calls, which make agents' worktrees, take `git` from pi's `PATH`.
- **A renamed session folder leaves the project unchecked.** pi sets no
  `CLAUDE_PROJECT_DIR`, so the hooks take the folder pi started in, each
  hook's working directory, as the session's folder, and find the project
  from it as it is when the hook runs. With no sandbox, an agent that can
  rename that folder, or replace it with a link to an empty folder, leaves
  the project unchecked: its Stops pass and the guard applies none of the
  project's rules. The extension will pin the session folder's identity
  when the session starts, in the next change. Until then, run pi in a
  container or VM where the folder that holds the project is read-only, so
  that no agent can rename the project's folder, and run the final
  `millennium-code-qc gate --tier full --require-config` yourself in the
  project before you take the work. See
  [Hooks: which repositories the hooks check](hooks.md#which-repositories-the-hooks-check).
- **Your own extensions and settings.** An extension you install runs inside
  pi with full access and can change any tool call after the guard has
  checked it. Files outside the repository, such as `~/.pi/agent/`, are not
  protected.
- **Only built-in tools are guarded.** A tool another package adds that
  writes files is not checked (as in Claude Code, where only the matched
  tools are).
- **Gates that cannot run do not block finishing.** If the engine cannot run
  when an agent finishes, you are warned and the work is marked unchecked,
  because pi cannot send an agent back to fix a missing engine.

## Testing the extension

`scripts/verify.sh` type-checks the extension and runs its tests
(`node --test`, Node's standard library, with fakes for pi and the engine),
and the engine's self-audit requires every line of it to run in a test.

End-to-end runs against a real pi use pi's scripted test model (`fauxProvider`
from `@earendil-works/pi-ai`) loaded as a second extension, with
`MILLENNIUM_CODE_QC` set to a local engine build. They are run by hand: pi is
not a dependency of this repository. Run pi with stdin closed (`< /dev/null`):
in print mode it waits for piped stdin to end.

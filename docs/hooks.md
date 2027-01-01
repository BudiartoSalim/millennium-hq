# Hooks

The Claude Code plugin wires the engine into every session through hooks
(`plugin/hooks/hooks.json`). They run in every session where the plugin is
enabled, for the main session and every subagent alike, whether or not the
tech lead is used, and they do nothing in a repository without a config —
with one exception: `PostToolUse` records tool usage locally wherever the
plugin runs, since the observe path loads no config (see its row below).

All hooks run `millennium-code-qc hook`, which reads the event Claude Code sends on
stdin and answers on stdout. Hooks run outside the agents' sandbox, with your
access, which is why the engine treats every repository file and git output
as untrusted.

## What each hook does

| Event | What happens |
|---|---|
| `SessionStart`, `SubagentStart` | In an opted-in repository, tells the session, and every subagent as it starts, how its work is checked, so agents do not discover the gates by tripping over them: from the working directory's repository when it is opted in, else from the session's project (see [Which repositories the hooks check](#which-repositories-the-hooks-check)). The briefing includes the guide of each convention the repository uses (see [Convention guides](#convention-guides)). |
| `PreToolUse` (file edits, reads, searches, shell) | Guards the call (below). A denial reaches the agent with the reason. If the hook itself fails, times out or cannot start, the tool call is blocked (`onFailure: "block"`). |
| `PostToolUse` (every tool) | Records the completed tool call locally, as one JSON line in the engine's plugin data directory, and exits 0 with no output — whatever the store does and whatever the event holds: an oversized or malformed `PostToolUse` still exits 0 with no output, with no record, as long as its own event name lies within the first 4 MiB the engine reads, as every real event's does — one too large or malformed to be named that way keeps the strict answer; measurements never block (see [`hook`](cli.md#millennium-code-qc-hook)). An oversized or malformed `Stop` still exits 2. See [Measurements](design.md#measurements) and [`stats`](cli.md#millennium-code-qc-stats). It guards nothing and checks nothing: the tool has already run, and measurements never block. Recording does not depend on the repository's config — the observe path loads none — so a session with the plugin enabled records its tool usage wherever it works. Only successful completions are recorded: Claude Code reports failures as `PostToolUseFailure`, which millennium does not wire. A subagent (`Task`/`Agent`) run is recorded with its duration, tool count and token counts from the event's counters. |
| `Stop`, `SubagentStop` | Runs the **fast tier** of `millennium-code-qc gate` in the session's project and, when that is another repository, in the agent's working directory's repository (an engineer's worktree for a subagent, which is checked as well as the project, never instead of it; see [Which repositories the hooks check](#which-repositories-the-hooks-check)). While anything fails, the agent is sent back with the findings, up to 3 times in a row; after that the turn ends with a warning to you that the work is **not** done. The gates are never passed. A Stop whose repository cannot be opened or checked at all (git fails or hits its deadline, the config cannot be read) is sent back the same way, with the reason. |

A Stop counts as an attempt once it has run 10 seconds, or when it blocks,
whichever comes first, and at most once. So a Stop that the harness kills
at its time budget, or that crashes, after 10 seconds still counts toward
the 3, and the next Stop after 3 that did not pass escalates; a Stop that
passes removes the count, and one that passes within 10 seconds writes
nothing at all. A Stop in a folder with no repository to check never
touches the counter. A counter that cannot be read or written (a state
folder you cannot write, a counter file that is not a regular file) blocks
a Stop that checked an opted-in repository, saying so: such a Stop is not
counted, so it cannot escalate until you fix the counter; elsewhere it
passes. A Stop whose budget runs out before it is counted is blocked
uncounted too, saying that stopping again retries; nothing needs fixing
then. One whose count was still being written when its budget ran out is
blocked uncounted as well, but that write in the state folder had run for
minutes, so the message names the folder, says its file system may be
hung, and that only you can fix it. A Stop on which the engine itself
fails (a panic, an engine bug), anywhere from finding the session to
answering, is blocked and counted like one that could not be checked,
so it escalates after 3. The
counter of blocked stops is kept per session and agent in
the plugin's data directory, where sandboxed agents cannot write. `MILLENNIUM_STATE_DIR`
sets another folder (see
[Where the engine keeps its state](configuration.md#where-the-engine-keeps-its-state)).

## What the hooks run

A hook runs no program, and loads no code, from a place agents write. The
engine finds `git`, `go`, `gofmt`, `node`, the Python of its analyzer
helper, `bash` and `shellcheck` on `PATH`, but never uses a copy in, or
reached through, the folder the session started in, the repository's
working tree, its main checkout or any other worktree, so a planted `git`
in the repository's `.venv/bin` or `node_modules/.bin` does not run, even
first on `PATH`. It works these folders out from files before it runs git
at all, reading each worktree record once a hook (the guard's list of
worktrees comes from the same reading), several at a time, and writing
nothing; nothing is kept between runs. It starts each tool by its absolute
path with a `PATH` of the folders that are left. When `git` is found only there, every hook blocks
with a message saying where it is; for the other tools the gate blocks
with `tool-missing`.

A worktree record (`.git/worktrees/<name>/gitdir`) is a file anyone who
can write the repository can change, so a folder counts as a worktree only
when it is one, as git itself checks: the main checkout when its `.git` is
the repository's git directory, and a linked worktree when its `.git` file,
followed if it is a link, names that record, by an absolute path or one
relative to the worktree. A record naming `/usr/bin`, or a folder whose
`.git` is missing, is a directory or names another record, adds nothing;
so does a record, `commondir` or `.git` file whose path goes through a
path that leads somewhere else for each process (`/proc/self`,
`/proc/<pid>`, `/dev/fd`), such as `/proc/self/root/usr/bin`.
A worktree inside a folder that counts already, such as
`.claude/worktrees/<name>` in the main checkout, counts without that look,
unless a link lies on the way. A `.git` that cannot be read (no permission,
a named pipe, which is never waited on, a device, a file too large or
holding a NUL byte, or no `gitdir:` line) keeps its folder counted. Every
file and folder read there is opened without following a link in its
last name and without waiting on a named pipe: a records directory
(`.git/worktrees`) that is a link, a named pipe or a file, even one
swapped in while it is read, blocks every write at once, with a message
naming it, rather than holding the hook. When a
tool is refused because of a folder that only a record names, the message
names the record and the fix: `git worktree remove --force <path>` for a
worktree you no longer need, or delete the record and run
`git worktree prune`.

Each record is read on every hook, before git may run, since nothing is
kept between runs. On a Linux or macOS file system that costs little; on a
Windows drive under WSL (drvfs), where each file look is a round trip to
Windows, it costs about 0.75 ms per worktree record, more for a linked
worktree outside the main checkout, whose `.git` is read too. Remove the
worktrees you no longer need (`git worktree remove <path>`, and
`git worktree prune` for ones whose folder is gone) to keep hooks quick. A Go toolchain that `go.mod`, `go.work` or
`GOTOOLCHAIN` asks for runs only from outside those folders, and is
downloaded only with its checksum checked against sum.golang.org; the
guard runs no go at all. TypeScript runs only as a genuine release, from
the engine's own copy, and mypy, which runs the project's code, only in
the full tier, which no hook runs. See
[The programs the engine runs](checks.md#the-programs-the-engine-runs),
[Go toolchains](checks.md#go-toolchains) and
[Genuine TypeScript only](checks.md#genuine-typescript-only).

## Deadlines

No program the engine starts may hold a hook without end: a named pipe an
agent leaves as a `.gitignore`, a `.go` file or `.git/HEAD` makes git,
`go vet` or `gofmt` wait for a writer that never comes. So every program
runs until a deadline, 10 minutes, or less when the run has less time
left, and a test suite 15 minutes. At the deadline the engine kills the
program, and on Linux and macOS every process it started with it, waits at
most 2 more seconds for its output, and blocks with `tool-failed`, naming
the program, its arguments, the deadline and any named pipe, device or
socket where it reads (see
[Programs that do not finish](checks.md#programs-that-do-not-finish)). A
timeout is never an answer: what the program printed before it is not
read as a pass or a finding, and neither is the status of a program a
signal ended. No program gets the engine's stdin, stdout or stderr; on
Linux a program dies with the engine, and on `SIGINT`, `SIGTERM` or
`SIGHUP` (a closed terminal) the engine answers, stops every program it
started and exits. A process that leaves its program's process group
(`setsid`) is not killed with it and may outlive the hook: a known limit.

Each hook also has a budget, below the time Claude Code and pi give it,
so that its answer always arrives in time: a guard that outlives its 30 s
lets the call through on Claude Code releases before 2.1.295, and a Stop
that outlives its 600 s lets the agent stop unchecked.

| Event | Harness timeout | Budget |
|---|---|---|
| `PreToolUse` | 30 s | 20 s |
| `Stop`, `SubagentStop` | 600 s | 540 s |
| `SessionStart`, `SubagentStart` | 120 s | 100 s |
| `PostToolUse` | 10 s | 6 s |

An observe event (`PostToolUse`) has no decision to protect — it answers 0
with no output whatever happens — so its margin is smaller than the others':
its watchdog still answers before the harness gives up, and an answer that
arrives late costs one measurement, never a block.

Every program a hook runs has until 5 s before the budget, at most; then
the engine stops it as above, and the hook answers with what it found. A
hook that reaches that point answers as one out of budget, whatever its
work returned, with a message that starts `the <event> hook ran out of its
budget of <budget> before it could decide` and goes on with what stopped
it, such as git's timeout naming a named pipe at `.git/HEAD`:

- the guard denies the tool call, with that message as the reason;
- a Stop sends the agent back, with the findings of the gates that
  finished, what stopped the rest and that message, and counts as an
  attempt like any Stop that did not pass, so after 3 in a row the next
  one lets the agent stop with the warning to you that the work is not
  done; a Stop not counted by then (its count was still being written,
  which the hook does not wait for, or could not be) is sent back saying
  so, as a block Claude Code holds the agent to;
- a `SessionStart` or `SubagentStart` fails with the message, as it does
  on any engine failure: the session starts without its briefing, and
  the message is shown;
- a `PostToolUse` answers 0 with no output, as one that finished does:
  measurements never block, and never noise a session.

At the budget itself a watchdog, which does not depend on the engine's
work, answers if the hook has not, even when the engine is stuck in its
own work rather than in a program: it kills every program the engine
started, with their process groups, gives the same answer, naming what was
still running, or saying that nothing was (run the check again if the
machine was busy, and otherwise report it as an engine bug), and ends the
engine. The hook answers once: either its own answer or the watchdog's,
never both. The budget starts once the engine has read the event: a harness that
never closes the engine's stdin would hold the hook until it gives up,
which neither Claude Code nor pi does.

On Windows the engine kills only the program itself: a process the program
started (Git for Windows' `git.exe` and `bash.exe`, `py.exe` and `go`
start others) may outlive it, and the engine stops waiting for its output
2 seconds after the kill. Under WSL a Windows program killed from Linux
may likewise leave its Windows process running. Both are known limits.

## A working directory that is gone

Every event names the session's working directory, and the engine handles
it in the repository that contains that directory. When the directory no
longer exists, typically a worktree removed while a session was still in it,
the engine uses the nearest parent that does exist instead. For a worktree
under `.claude/worktrees/` that is the main checkout: the guard and the gates
apply as they do there, `.millennium/` stays protected, and the session can
`cd` back into the repository. A parent outside any git repository passes,
as any directory outside a repository does.

The engine moves up only past directories that do not exist at all, at most
32 levels, and only from an absolute path in clean form (no `.` or `..`
parts, no trailing separator); any other missing working directory blocks
every event, with a message asking you to change to a directory that
exists. A working directory that exists
but cannot be used, such as a file, a dangling symlink, or a directory git
cannot enter or refuses, blocks every event with git's message, as before.

## Convention guides

Every convention pack carries a `guide.md`: what belongs in each layer, where
to look for existing code before writing more, and what reviewers look for,
the part of a convention no gate can check (see
[Writing a convention](conventions/writing-a-convention.md)). The briefing
lists each component's conventions and includes their guides, so every
agent, the qa-tester included, knows the conventions without anyone pasting
them in.

Claude Code caps the context a hook adds at 10,000 characters and shows a
longer one only as a file path with a preview. So the briefing includes
whole guides while they fit, and names the rest with the command that
prints them (`millennium-code-qc convention show <name>`); a guide has at
most 8,000 characters. Keep guides short when a repository uses several
conventions.

## The guard

| Rule | Applies to | Denied |
|---|---|---|
| Protected paths | every agent, the main session included | writing `.millennium/` (the config, dependency approvals), `.claude/settings.json`, `.claude/settings.local.json`, pi's `.pi/settings.json` and `.pi/extensions/` (a project extension runs inside pi and could switch millennium's off), git's `.git/config` and `.git/hooks/` (they name programs git runs for you, outside any sandbox: `core.hooksPath`, `core.fsmonitor`, a `pre-commit` hook), and the files that choose which git directory, and so which config and hooks, git reads: `.git/commondir`, `.git/config.worktree`, a linked worktree's `.git/worktrees/<name>/commondir`, `gitdir` and `config.worktree`, everything under `.git/modules/` (submodules' git directories), and a `.git` file or symlink, wherever they lie |
| Acceptance tests | the software-engineer agent | writing under `paths.acceptanceTests` (default `tests/acceptance`), in any worktree of the repository: the engineer cannot change the tests that judge its work |
| Black-box testing | the qa-tester agent | reading code inside a component, and searching (Grep, Glob) inside a component or a directory that contains one, in any worktree of the repository; the acceptance tests, anything outside the components, and documents inside them (Markdown and text, JSON and YAML such as API descriptions, images, PDFs, README) stay readable by path |
| Git config | every agent | shell commands with a git command that writes git's config or hooks without naming them: `git config` but in a reading form (`git config core.hooksPath x`), `git remote` but bare, `-v`, `show` or `get-url` (`git remote add`), a git command that is not built in with config injected (`GIT_CONFIG_PARAMETERS="'alias.x=config'" git x …`), `git init` or `git clone` with a template or `--separate-git-dir`, `git sparse-checkout` and `git maintenance` but their reading forms; see [git's config and hooks](#what-the-hooks-cannot-do) |
| Rule changes | every agent | running `millennium-code-qc config apply`, and shell commands that can write and name a protected path, or `.pi`, `.claude`, `.git`, `.git/worktrees` or `.git/worktrees/<name>`, which hold protected paths, however it is spelled (`cp x '.claude'/settings.json`, `ln -s conf $'\x2epi'`, `D=.claude; tee $D/settings.json`, `echo 'ln -s conf .pi' \| sh`, `env -C .claude …`, `chmod 000 .claude`, `echo x > .git/hooks/x`, `rm -rf .git`, `echo x > .git/worktrees/a/commondir`, `cd .git/worktrees/a && echo x > commondir`, `ln -s /e sub/.git`, `echo x > ../.GIT/modules/s/config`), unless the command provably only reads (`ls -la .claude 2>/dev/null`, `git diff -- .claude > /tmp/x`); see [What the hooks cannot do](#what-the-hooks-cannot-do) |

The guard checks every path a tool names twice: as written, and with its
symlinks resolved in the longest part of the path that exists (a write may
create the rest). So a symlink to a protected file, or a path through a
symlinked directory, is denied like the protected path itself. A relative
path is taken from the event's working directory, even one that no longer
exists, never from the engine's own. A path the engine cannot resolve,
such as one through a dangling symlink, below a file, or in a directory it
may not search, blocks the call with the reason, because it might lead to
a protected path. So does a path with a `..` part: the OS follows a
symlink before it takes `..`, so such a path can lead elsewhere than it
reads. Name the path without `..`, such as by its absolute path. On
Windows, so does a path that is neither absolute nor plainly relative: a
rooted one (`\repo\file`, on the current drive) or a drive-relative one
(`C:file`, from that drive's own working directory), which the OS does not
read from the session's directory. Name such a path in full.

On Windows a directory junction (`mklink /J`, which needs no privilege)
is followed like a symlink, though Go's own symlink resolution walks
through junctions without following them. A reparse point that redirects
a name but whose target the engine cannot read blocks the call with the
reason, since where a path through it leads is unknown. The engine also
spells each resolved path by its long names, so a short 8.3 name
(`PROGRA~1`) is no other spelling of a protected path. A volume mount
point, or a junction to a volume, reads as the volume's device path
(`\\?\Volume{...}\`); the engine goes on from where Windows mounts that
volume: the mount point itself for a second disk, VHD or Dev Drive
mounted at a folder such as `C:\dev`, so a repository there works as on
any drive. A volume Windows lists no drive letter or folder for, and any
other device path (`\\?\C:\...`, `\??\...`), which no other spelling of
the same file matches, blocks.

On Linux and macOS, a path through `/proc/self`, `/proc/thread-self`,
`/proc/<pid>`, `/dev/fd`, `/dev/stdin`, `/dev/stdout` or `/dev/stderr` is
unknown: each leads somewhere else for each process that opens it, so the
engine, in its own process, cannot tell where it leads for pi or a tool.
A tool's path through one blocks the call, and a protected location that
leads through one blocks every write (see below).

A protected path is protected wherever it lies: `.millennium` as any
segment of a path, and `.claude/settings.json`, `.claude/settings.local.json`,
`.pi/settings.json`, `.pi/extensions`, `.git/config`, `.git/hooks`,
`.git/commondir`, `.git/config.worktree`, `.git/worktrees/*/commondir`,
`.git/worktrees/*/gitdir`, `.git/worktrees/*/config.worktree` (`*` is any
one name) and `.git/modules` as segments one after another anywhere in
it, and `.git` as its last segment. So an agent in an opted-in
checkout writes the rules of no checkout: not those of the repository, of
any of its worktrees (the main checkout, a linked worktree, one moved with
plain `mv` that git no longer lists, or one whose path git cannot list
clearly), nor of any other checkout on the machine. A directory of yours
that merely has such a segment in its path is protected too. Git's config
and hooks are those of the common git directory that every worktree of a
checkout shares (`<main checkout>/.git`), so an agent in a linked worktree
cannot write them either. Nor can it write the files that tell git where
to find them: a git directory's `commondir` names the common directory, a
`config.worktree` adds config once `extensions.worktreeConfig` is set (it
can set `core.hooksPath`), a linked worktree's records under
`.git/worktrees/<name>/` tie it to its checkout, a submodule's git
directory under `.git/modules/` has its own config and hooks, and a `.git`
file (a linked worktree's or a submodule's gitfile, `gitdir: <path>`) or
symlink names the git directory itself. The rest of the git directory
(`.git/info/exclude`, `.git/objects/`, `.git/worktrees/<name>/HEAD`) is
not protected, nor is a git directory that is not named `.git`: a bare
repository (`repo.git`), or one placed elsewhere with
`--separate-git-dir`.

Each segment is read as Windows opens it, on every OS: Windows strips a
name's trailing dots and spaces, and opens `name:stream` (`::$DATA`
included) as the file `name`, so `.claude\settings.local.json.`,
`.pi\extensions.\x.ts` and `settings.json::$DATA` are the protected paths
themselves. On a volume that makes 8.3 short names, Windows also opens
each segment that is not a valid 8.3 name by its short name, which
neither a path as named nor a shell command spells by its long name. The
engine derives each one from the protected path by Windows' rule: drop
the leading dots, split at the last dot, keep the first six characters
of the base, then `~` and a number (1, or up to 4 when other names took
the lower ones), then the first three characters of the extension. So
`.git` is also `GIT~1`, `.claude` `CLAUDE~1`, `.millennium` `MILLEN~1`,
`.pi` `PI~1`, `settings.json` and `settings.local.json` `SETTIN~1.JSO`,
`extensions` `EXTENS~1`, `commondir` `COMMON~1`, `config.worktree`
`CONFIG~1.WOR` and `worktrees` `WORKTR~1`: `GIT~1\config` is
`.git/config`, and `.git\WORKTR~1\a\COMMON~1` is a linked worktree's
`commondir`. A valid 8.3 name (`config`, `hooks`, `gitdir`, `modules`)
has no other short name, and a short name is protected only where its
long name would be (`docs/COMMON~1` is not). Elsewhere this denies a few
more names.

A protected location reached through a symlink is protected by its real
path too. If `.pi` is a symlink to `conf`, pi loads `conf/extensions` as
the project's extensions, so a write of `conf/extensions/x.ts` is denied
like one of `.pi/extensions/x.ts`; the same holds for a symlinked
`.millennium` or `.claude`, and for a settings file that is itself a
symlink. For every write, whoever makes it, the engine resolves each
protected location of the acting checkout and of every worktree
`git worktree list` names (each protected path up to its first `*`, so
`.git/worktrees` for a linked worktree's records, and `.git` itself), and
denies writes inside where they lead: from
a linked worktree, the main checkout's `conf/extensions/x.ts` is denied
as well as the worktree's own.

A protected location that leads nowhere blocks nothing. A dangling
symlink, such as a committed relative link that dangles in a worktree, is
followed as it reads, and what it would lead to is protected: with `.pi`
a dangling link to `conf`, creating `conf/extensions/x.ts` is denied. A
location below a file (a file named `.claude`), and one through more
links than the OS follows in one path (40 on Linux, 63 reparse points on
Windows), such as a link to itself, reach nothing: the OS creates nothing
there, so nothing needs protecting. Each call resolves the locations
anew, so once such a location leads somewhere, that place is protected.

A location whose lead is unknown blocks every write, in every checkout,
until it can be resolved: one through a directory the engine may not
search (`chmod 000` on a worktree), a link it cannot read, or a
per-process path. Such a location might lead anywhere, the main
checkout's `conf/` included, so no write can be checked. The message
names the location and the way out: restore access to it, fix or remove
the link it leads through, or remove a linked worktree you no longer need
(`git worktree remove --force <path>`). Reads are not affected.
A worktree whose root reaches nothing is not looked at, and one whose
root cannot be resolved otherwise blocks every write (see below).

The guard and the Stop gate act for the session's project, wherever the
agent works, as well as for the working directory's repository (see
[Which repositories the hooks check](#which-repositories-the-hooks-check)).
Without `CLAUDE_PROJECT_DIR` (pi does not set it) the hook's working
directory stands for the session's folder: pi runs every hook in the
folder its session started in, which does not follow `cd`.

## Which repositories the hooks check

The session's project is the repository that `CLAUDE_PROJECT_DIR`, the
folder Claude Code started the session in, lies in: the nearest repository
at or above that folder, found from its files before git runs, together
with every repository around it that is opted in (its working tree holds
`.millennium/config.json`). Without `CLAUDE_PROJECT_DIR`, as under pi,
the hook's working directory is that folder; pi gives every hook its
session's folder. Every Stop and SubagentStop of the session runs
the fast tier of each of them, and every tool call is guarded by each
one's rules, wherever the agent works: inside the project, in a repository
an agent made inside it (`git init nested`), in a submodule, in a
worktree, or in a folder outside every repository. A repository made in
the session's folder (`cd mono/svc && claude`, then `git init`) does not
hide the opted-in one around it. When the working directory lies in
another repository that is opted in, that repository is checked as well:
its gates run, each report named by its repository, and its rules are
protected. A Stop passes only when every run passes, a tool call any guard
denies is denied, and one Stop counts once toward the 3, whichever run
blocked it. Repositories are told apart by file identity, never by how
their paths are spelled, so another letter case or a link changes nothing.

No repository ever takes the project's place. A subagent working in a
linked worktree of the project (`.claude/worktrees/<name>`) has its
SubagentStop check the project and its worktree, as any Stop does: the
project's failing work blocks it, and so does its own. Nothing in the
worktree, the project's `.git/worktrees/` records included, changes what
is checked, so a folder that only claims to be a worktree of the project
(a `.git` file and a `commondir` naming the project's git directory, or a
`.git` linked to a real worktree's) is one more repository, never a way
around the project. Each such Stop runs the project's gates as well as
the worktree's.

When the project's gates block while the agent works outside the
project's checkout, the reason heads the project's findings
``in the session's project "<P>" (`CLAUDE_PROJECT_DIR`), which every Stop
of this session checks`` (without `CLAUDE_PROJECT_DIR`, ``(the hook's
`cwd`, as under pi, which sets no `CLAUDE_PROJECT_DIR`)`` says where the
project's folder came from instead), tells the agent that one whose task
did not change those files must not change them and should report them
instead, and gives your way out: commit or stash the project's own
changes, or start the session in the task's folder. The agent is sent
back up to 3 times, then the turn ends with the warning, as for any
failing Stop: so failing work in the project, your own uncommitted edits
included, blocks agents working anywhere else in that session. A
repository around the project is named the same way, as ``"<R>", an
opted-in repository around the session's project``, wherever the agent
works, and so is the first one checked when the nearest repository at
the session's folder is left out (its `.git` cannot be read and it holds
no config). A tool call the project's guard denies from there names the
project, and a guard that cannot decide because of the project's own
files (its config, its worktree records) names them and says that only
you can fix it.

`CLAUDE_PROJECT_DIR` is checked before anything else: a value that is not
an absolute path, has a `..` part or names no folder blocks every hook,
naming the variable; start the session again from the project's folder
without setting the variable yourself, or leave it empty (an empty value
counts as unset). A folder from the session's folder (`CLAUDE_PROJECT_DIR`,
or the hook's working directory without it) up to the root that holds
`.millennium/config.json` but no `.git` blocks every hook too: the
project's `.git` is missing or moved, and only you can put it back. The
walk goes on past every `.git` it meets, so a repository an agent makes
below the moved one hides nothing. A Stop blocked so counts like any
other, so it escalates after 3.

A known limit, without a sandbox (pi, and Claude Code with its sandbox
off or, as on native Windows, not available): the hooks find the project
from the session's folder as it is when each hook runs, and do not yet
remember which folder that was when the session started. An agent that
can rename the session's folder, or put a link to an empty folder in its
place, can leave the project unchecked: its Stops pass and its guard
applies none of the project's rules. Claude Code's sandbox prevents
this, since agents cannot write the folder that holds the session's
folder. The pi extension will pin the session's folder when the session
starts, in the next change. Until then, run pi in a container or VM
where the folder holding the project is read-only (see
[millennium in pi](pi.md#what-pi-cannot-enforce)), keep Claude Code's
sandbox on, and run the final
`millennium-code-qc gate --tier full --require-config` yourself, in the
project, before you take the work.

Commands you run (`gate`, `audit`, `scope`, `config explain`, `config
apply`, `discover`) act on the repository of their own folder only, and
never walk to the folders above it; `CLAUDE_PROJECT_DIR` only adds to the
folders whose tools the engine does not trust.

The role rules (acceptance tests, black box) apply in every worktree of
the repository: each path is placed in the worktree it lies in, the
innermost one where worktrees nest (Claude Code's lie inside the main
checkout's `.claude/worktrees/`), and checked there; a searched directory
that holds a whole worktree reaches all of it. They apply the acting
session's config, the rules that session is checked against, to every
worktree: another worktree's acceptance tests are those under the acting
session's `paths.acceptanceTests`, and its components those of the acting
session's config. The worktrees are those `git worktree list` names,
listed for every write (whose protected locations in each worktree may
lead where it lands) and for the qa-tester's reads, in an opted-in
repository whose git directory has linked worktrees; other reads never
list them. The engine reads git's records itself, as git does, and starts
no git process for this, which costs a tenth of a second or more on some
file systems: the main checkout is where the common git directory lies
(`<main checkout>/.git`, its links resolved), and each entry under
`.git/worktrees/` (a directory, or a link to one) whose `gitdir` file can
be read and is not empty is a linked worktree, at the path that file
holds with trailing white space (spaces, tabs, `\r`, `\n`) and `/.git`
removed. A relative path, which git 2.48 writes with
`worktree.useRelativePaths`, is taken from the entry's directory with its
links followed. An entry git skips (no `gitdir`, an empty one, one that
may not be read, or a file in place of the directory) is skipped. A record
git would block on or misread blocks every write, and every read a role
rule checks, with a message naming the file and the way out (remove the
file or its record directory, then run `git worktree prune`, or
`git worktree remove --force <path>` for a worktree you no longer need):
a `gitdir` that is not a regular file (a named pipe, which would hold git
and the hook until something wrote to it, a directory, a device or a
symlink), one larger than 64 KiB or holding a NUL byte, a relative one
with a `..` after a part that does not exist, a relative one that goes on
below a file, more than 10,000 entries under `.git/worktrees`, and on
Windows a path rooted without a drive (`/mnt/d/...`, which WSL's git
writes into the same records as Windows' git). A repository whose common
git directory is not named `.git` (a bare `repo.git`, or one placed with
`--separate-git-dir`) is listed by `git worktree list` instead, since git
names its main checkout otherwise. Its records are read first, as above,
so a `gitdir` that is a link, a named pipe, a directory or anything but a
regular file blocks there too, before git could wait on it; each read
refuses a named pipe at once, even one put in the file's place after it
was looked at. That list must be read unambiguously:
one with a worktree whose path holds a newline blocks the call with the
reason, every write included, until you remove that worktree, and the
list may name no more worktrees than git keeps records for (entries with
a `gitdir` file git can read at least one byte of). A worktree
whose root reaches nothing (its parent replaced by a dangling symlink, a
file, or a link loop) holds no file the OS can open, so it is compared
as git names it and blocks nothing; nor does one whose directory is
simply gone. A
worktree whose root cannot be resolved for any other reason, such as
`chmod 000` on the `.claude/worktrees` that holds it, a link on its way
that cannot be read, or a link to a per-process or device path, may hold
protected locations that lead anywhere, the main checkout's `conf/`
included: every write blocks, and so does every read a role rule checks
(the qa-tester's), until it can be resolved. The message names the
worktree, why it cannot be resolved, and the way out: restore access to
it (such as with `chmod`), or, if it is a linked worktree you no longer
need, remove it (`git worktree remove --force <path>`, or
`git worktree prune` once its directory is gone). Other reads are not
affected. A protected location below a root that resolves blocks while
its lead is unknown (see above).

The role rules reach only the worktrees `git worktree list` names. A
worktree moved with plain `mv` rather than `git worktree move` is listed
at the path it left (as prunable), so its new path lies outside the role
rules: the software engineer can write the acceptance tests there, and
qa-tester can read its code. Its protected paths stay protected all the
same, since they are matched wherever they lie. Move worktrees with
`git worktree move`, or run `git worktree repair` after a plain `mv`.

Every path rule matches without regard to case, on every OS: on a
case-insensitive file system (macOS, Windows, WSL on a Windows drive)
`.MILLENNIUM/config.json` is the config, and `SRC/Main.go` is code in the
`src` component. On a case-sensitive one this denies a few extra paths.
The one exception is the acceptance tests for the qa-tester, which only
allow: they match as spelled, so another spelling never allows more.

The local configs, which lie outside the repository, are matched the same
way: as written and with symlinks resolved, without regard to case, so a
symlink in the repository does not reach them. Paths are compared
absolute, so `MILLENNIUM_LOCAL_DIR`, when set, must be an absolute path; a
relative one blocks every event with a message saying so.

If the config cannot be read, every file change is denied until a human fixes
it, because the protected paths are unknown; reads stay allowed.

## What the hooks cannot do

- **Shell commands are matched best-effort.** A command can write a file in
  ways no pattern recognises. The OS sandbox is what stops that, for the
  paths it covers: `millennium config apply` writes a sandbox rule that
  denies every command writes to the rules directory, `.millennium/`, and
  Claude Code's sandbox already protects `.git/config`, `.git/hooks` and
  its own settings. No sandbox rule covers pi's `.pi/settings.json` and
  `.pi/extensions/`. The match is coarse on purpose, a
  floor with one way out. For the files that choose which git directory
  git reads, the guard is defense in depth: Claude Code's sandbox lets an
  agent write its own `.git/worktrees/<name>` directory and its
  worktree's `.git` file, and the floor cannot see a path a command
  derives when it runs (see what it misses, below), so the boundary is
  how the engine runs git itself (see
  [Reading the repository with git](checks.md#reading-the-repository-with-git),
  with its one known gap):
  - **The floor.** A command that can write and names a protected path,
    or `.pi`, `.claude`, `.git`, `.git/worktrees` or
    `.git/worktrees/<name>`, is denied. The refusal names the path,
    says that a command naming it must be provably read-only, and says how
    to go on: run the part that names the path as its own command, made
    only of read-only commands (see the way out below) with no `$`, no `<`
    or `>` and no redirection to a file, and run the rest separately. It
    can write when a write-like word
    appears anywhere in it: a redirection (`>`), `tee`, `sed -i` or
    `--in-place`, `perl -i`, `awk -i inplace`, `mv`, `cp`, `rm`, `ln`,
    `chmod`, `truncate`, `install`, `dd`, `unlink`, `link`, `rsync`,
    `tar`, `patch`, `sponge`, `git checkout`, `restore`, `rm`, `mv` or
    `apply`, find's `-delete`, `-fprint`, `-fprint0`, `-fprintf`, `-fls`
    or bfs's `-rm`, an option starting `--ou` (git's `--output` and its
    abbreviations), or a git whose own options set its config (`git -c …`,
    `--config-env`, `--exec-path`), since any git command can then be an
    alias. It names one when a word, or a part of one between white
    space, quotes, operators, `=`, `$`, `{` and `}`, is a protected path or
    ends in `.pi`, `.claude`, `.git`, `.git/worktrees` or
    `.git/worktrees/<name>` (`sub/.pi`, `~/.claude/`, `D=.claude`,
    `"$(echo .pi)"`, `--exclude=.git`, `cd .git/worktrees/a && …`), read as written and as the shell reads it: quotes
    removed, a backslash-newline joining what it splits (`.p\⏎i`), `$'…'`
    strings decoded (`$'\x2epi'`), redirection targets included. Every
    word that holds shell syntax is read as a script as well, whatever
    runs it (`bash -c -- '…'`, `echo '…' | sh`, `sh <<< '…'`,
    `env -S '…'`, `su -c`, `ssh`, a git alias, `"$(…)"`), as are `eval`'s
    arguments and each line of a command of several lines (so a quote in
    a comment or a here-document hides no line after it), four levels
    deep; deeper scripts are read as text. The write may go elsewhere and
    still be denied (`cp .claude/settings.json /tmp/x`); split such a
    command in two.
  - **The way out: provably read-only commands pass.** A command passes
    the floor only when the guard reads it exactly as bash and zsh do, so
    its text must be made only of characters known to be inert in both;
    anything else, whatever it is, keeps it from passing. Each review
    found another syntax the guard read otherwise than a shell (comments,
    here-documents, line continuations, zsh's glob qualifiers, which run
    code, `ls *(e:'rm -rf x':)`, its numeric glob `<->`, extendedglob's
    `^x` and `a~b`), so the guard accepts what it knows rather than
    refusing what it knows. Outside quotes, a command may hold only:
    - ASCII letters and digits, spaces, tabs, and `.` `_` `/` `:` `,`
      `@` `+` `-`;
    - the globs `*`, `?`, `[` and `]` (and the `[` command), which the
      rules for globbed words below still apply to;
    - `=`, except at the start of a word that is longer than `=` itself
      (zsh replaces `=ls` by the path of `ls`, and reads `==` as one) or
      right after another `=` or a `:` (`x==ls` and `x=a:=ls`, with
      zsh's `MAGIC_EQUAL_SUBST`), so `[ a = b ]` passes and `[ a == b ]`
      does not;
    - `~` only as the first character of a word and followed by `/` or
      the word's end (`~/.claude`, `cd ~`): `~x`, `~+`, `~-` and `a~b`
      name other directories or are extendedglob's exclusion;
    - the operators `|`, `||`, `;`, `&&`, `>` and `>>`, and `>&` only
      before one digit or `-` that ends the word (`>&2`, `2>&1`, `1>&2`,
      `>&-`), each redirection with at most one digit before it as its
      file descriptor (`2>`, `2>>`): zsh reads only one, so `10>x` is
      the word `10` and a redirection there, and descriptor 10 in bash.
      Any other `&` is not: a lone `&`, `|&`, zsh's `&|` and `&!`, and
      `&>` and `&>>` (write `>x 2>&1`), after which bash and zsh go on
      with the same command, so a word after the target is one more
      argument (`find x &>/dev/null echo -delete` runs `find x echo
      -delete`). Nor are `;;`, `>|` or `>& file`;
    - quoted strings, closed, that hold only printable ASCII and spaces
      but `$`, backquote, backslash, `!`, `#`, `(` and `)`; a single
      quote right after a closing one (`'a''b'`, which zsh's
      `RC_QUOTES` reads as one quote) is refused too.

    So no unquoted `<` in any form (a redirection from a file, `<&0`, a
    here-document or here-string, zsh's `<->`; inside quotes it is
    literal, `grep '<x>'`), and no `^`, `!`, `%`,
    `{`, `}`, `(`, `)`, `#`, `$`, backquote, backslash, newline, other
    control character or character outside ASCII, quoted or not where
    the list above says so. A command with a subshell, with `!` or
    `'('` among `find`'s arguments (write `-not`), or with an unquoted
    `%` (`git log --format=%h`; write `'--format=%h'`) is never
    read-only. Then every simple command in it, in pipelines and
    lists alike, must be named literally and be one of:
    - `ls`, `cat`, `head`, `tail`, `wc`, `du`, `stat`, `readlink`,
      `realpath`, `basename`, `dirname`, `echo` or `true`, with any
      arguments: none of them has an option that writes, runs a program
      or sets a variable. `printf` (`-v` sets one) and `file`
      (`--compile` writes) are not on the list;
    - `grep`, `egrep` or `fgrep` whose every option is one of `-r`,
      `-R`, `-n`, `-i`, `-l`, `-L`, `-c`, `-w`, `-x`, `-v`, `-E`, `-F`,
      `-G`, `-P`, `-s`, `-q`, `-H`, `-h`, `-o`, `-a`, `-I`, `-A`, `-B`,
      `-C`, `-e`, `-f`, `-m` (short options may be bundled, `-rnA3`), or
      `--null`, `--line-number`, `--ignore-case`, `--files-with-matches`,
      `--files-without-match`, `--count`, `--word-regexp`,
      `--line-regexp`, `--invert-match`, `--extended-regexp`,
      `--fixed-strings`, `--perl-regexp`, `--recursive`,
      `--dereference-recursive`, `--no-messages`, `--quiet`, `--silent`,
      `--with-filename`, `--no-filename`, `--only-matching`, `--text`,
      `--color[=…]`, `--colour[=…]`, `--include`, `--exclude`,
      `--exclude-dir`, `--include-dir`, `--binary-files`, `--regexp`,
      `--file`, `--max-count`, `--after-context`, `--before-context`,
      `--context`, written in full, those that take a value with it
      attached (`--include=x`, `-A3`) or as the next word, which must not
      start with a dash. These read the same in GNU grep and in ugrep,
      which Claude Code runs as `grep`; any other is not read-only, such
      as ugrep's `--filter` (runs a program), `--save-config` (writes a
      file), `--config`, `---FILE`, `--pager`, `--view`, and `-z` and
      `-Z`, which mean something else in each;
    - `test` or `[` without `-v` and without an argument that holds a
      `[` (other than the name `[` itself): bash evaluates an array
      subscript as arithmetic, so `[ -v 'a[HOME=7]' ]` sets `HOME`;
    - `find` whose every argument that starts with a dash is a number
      (`-mtime -1`), `-newerXY`, or one of `-L`, `-H`, `-P`, `-name`,
      `-iname`, `-path`, `-ipath`, `-wholename`, `-iwholename`, `-regex`,
      `-iregex`, `-regextype`, `-lname`, `-ilname`, `-type`, `-xtype`,
      `-maxdepth`, `-mindepth`, `-depth`, `-mount`, `-xdev`, `-newer`,
      `-anewer`, `-cnewer`, `-mtime`, `-mmin`, `-atime`, `-amin`,
      `-ctime`, `-cmin`, `-size`, `-empty`, `-perm`, `-user`, `-group`,
      `-uid`, `-gid`, `-nouser`, `-nogroup`, `-links`, `-inum`,
      `-samefile`, `-readable`, `-writable`, `-executable`, `-true`,
      `-false`, `-follow`, `-noleaf`, `-daystart`, `-prune`, `-quit`,
      `-o`, `-or`, `-a`, `-and`, `-not`, `-print`, `-print0`, `-printf`,
      `-ls` (not `!`, which is not inert text: write `-not`); any other,
      such as `-exec`, `-delete`, `-fprint` or bfs's `-rm`, is not
      read-only;
    - `rg` whose every option is one of `-n`, `-i`, `-S`, `-l`, `-c`,
      `-w`, `-F`, `-u` (also `-uu`), `-0`, `-e`, `-g`, `-t`, `-A`, `-B`,
      `-C`, `-m` (short options may be bundled, `-inA3`), or
      `--line-number`, `--ignore-case`, `--smart-case`,
      `--files-with-matches`, `--count`, `--word-regexp`,
      `--fixed-strings`, `--hidden`, `--no-ignore`, `--unrestricted`,
      `--files`, `--json`, `--null`, `--regexp`, `--glob`, `--type`,
      `--after-context`, `--before-context`, `--context`, `--max-count`,
      `--max-depth`, `--color`, written in full, those that take a value
      with it attached (`--glob=x`, `-A3`) or as the next word, which
      must not start with a dash (rg would take `-e -x` as the pattern
      `-x`; the guard refuses it rather than tell); any other, such as
      `--pre`, `--hostname-bin` or `-z`, which run programs, is not
      read-only;
    - `git status`, `log`, `diff`, `show`, `rev-parse` or `ls-files`
      with no own option but `-C <dir>` (a dir that does not start with
      a dash), `--no-pager`, `-P` or `--no-optional-locks`, and after the
      command only options from its list, each a word of its own, written
      in full, and with its value attached, never as the next word:
      - `log`, `diff` and `show`: `-p`, `--patch`, `--name-only`,
        `--name-status`, `--no-color`, and `--stat[=…]`, `-U[<n>]`,
        `--unified[=…]`, `--word-diff[=…]` and `--color[=…]`, alone or
        with a value attached (`--stat=100`, `-U3`);
      - `log` also: `--oneline`, `--graph`, `--all`, `--follow`,
        `--decorate[=…]`, `--pretty[=…]`, `-<n>` (`-3`), and, only with
        a value attached, `-n<n>` (`-n5`), `--max-count=…`,
        `--since=…`, `--until=…`, `--after=…`, `--before=…`,
        `--author=…`, `--grep=…` and `--format=…`. Written alone, git
        takes the next word as the value, but `git log` reads its own
        options (`--decorate`, `-q`) in a pass before the others, so
        which word that is cannot be told from the text: `git log
        --before --decorate --after --output=<file> -1` writes the
        file;
      - `diff` also: `--cached`, `--staged`;
      - `show` also: `--oneline`, `--pretty[=…]`, `--format=…`;
      - `status`: `-s`, `--short`, `-b`, `--branch`, `--long`,
        `--porcelain[=…]`, `-u[<mode>]` (`-uno`),
        `--untracked-files[=…]`, `--ignored[=…]`;
      - `rev-parse`: `--show-toplevel`, `--verify`, `-q`, `--quiet`,
        `--abbrev-ref[=…]`, `--short[=…]`;
      - `ls-files`: `-o`, `--others`, `-m`, `--modified`, `-d`,
        `--deleted`, `-c`, `--cached`, `--exclude-standard`, `-z`.

      Any other, such as `--ext-diff`, is not read-only; after `--`,
      every word is a path. A word after `git` that is `--output`, starts
      with `--output=`, or abbreviates it (`--o`, `--ou`, `--out`,
      `--outp`, `--outpu`, with a value or not) makes the command not
      read-only wherever it stands, after `--` too, so that a word the
      guard reads as a path or a value but git reads as an option cannot
      write a file;
    - `cd` or `pushd` with exactly one directory, written as an absolute
      path, `.`, `..`, or starting with `./` or `../`, that is not and
      does not lie in a protected path, `.pi`, `.claude` or `.git`
      (`cd ./sub`). With no directory, `~`, `-` or a bare name, the shell
      goes where `HOME`, `OLDPWD` or `CDPATH` say. `popd` is never
      read-only.

    The arguments of `find`, `grep`, `egrep`, `fgrep`, `rg`, `git`,
    `cd`, `pushd`, `test` and `[` must not hold an unquoted glob, which
    may expand into an option. Every redirection must duplicate or close
    a file descriptor (`2>&1`) or write to a path, without glob or brace
    and not starting with `!` (zsh's `>!`), that is not and does not lie
    in a protected path, `.pi`, `.claude` or `.git` (`/dev/null`,
    `/tmp/out.txt`). Anything else (`eval`, a shell, `xargs`, `sudo`, a
    variable assignment, a shell keyword such as `for` or `if`) is not
    read-only. So `ls -la .claude 2>/dev/null`,
    `find . -path ./.claude -prune -o -name '*.go' -print 2>/dev/null`,
    `grep -rn foo --exclude-dir=.claude . > /tmp/out.txt`,
    `du -sh ~/.claude 2>&1`, `git -C .claude log > /tmp/x` and
    `cat .pi/extensions/x.ts > /tmp/x.ts` pass, and
    `ls $HOME/.claude 2>/dev/null`, `cd .claude && ls 2>/dev/null`,
    `ls .claude > /tmp/x # list`, a read-only command on two lines,
    `(ls .claude) > /tmp/x`, `bash -c 'ls .claude 2>/dev/null'`,
    `grep x < .claude/settings.json > /tmp/x`,
    `find .claude ! -name x 2>/dev/null`,
    `ls .claude &>/dev/null` and
    `git log -n 5 -- .claude > /tmp/x` are denied. Split a denied
    read-only command, drop the comment, the second line or the
    redirection, or rewrite it with inert text (`-n5`, `-not`,
    `>/dev/null 2>&1`).
  - **git's config and hooks.** A git command that writes `.git/config`
    or `.git/hooks` without naming them is denied, whatever else it
    names. The guard reads every `git` among a simple command's words
    (`env git`, `xargs git`, `find -exec git`, `sudo -u git git`), past
    git's own options (`-C`, `--git-dir`, `--work-tree`, `--super-prefix`
    and the rest, each with the value git 2.31 or later reads for it),
    in the scripts
    it reads as above (`sh -c '…'`, four levels deep; a deeper script that
    mentions git counts as such a command), and the dashed forms git keeps
    in its exec path (`git-config`, `GIT-CONFIG.EXE`). The refusal names
    the path and how to go on: read config with `git config --get <name>`
    or `git config --list`, and for an identity in a scratch repository
    give it to the one command, `git -c user.name=… -c user.email=… commit`,
    or set `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME` and
    `GIT_COMMITTER_EMAIL`. These count as writes:
    - `git config`, in any case, except in a reading form: `--get`,
      `--get-all`, `--get-regexp`, `--get-color` or `--get-colorbool`
      with a name and at most one more word (a value pattern, a default
      color, whether standard output is a terminal); `--get-urlmatch`
      with a name and a URL; `--list` or `-l` with no name; git 2.46's
      `get` with one name and `list` with none; one name and nothing else
      (`git config user.name`); nothing at all, which prints git's usage;
      or `-h` among the options, which prints it too. Without a
      subcommand, git reads options only before the first name: every
      word after it is a value or a value pattern, an option's spelling
      included, so `git config core.hooksPath x --get` and
      `git config core.hooksPath --bool` set the name and count as
      writes, while `git config --get a.b --bool` reads `a.b` with the
      value pattern `--bool`. A reading form may hold only the options `--global`,
      `--system`, `--local`, `--worktree`, `-f`/`--file`, `--blob`,
      `--type`, `--bool`, `--int`, `--bool-or-int`, `--path`,
      `--expiry-date`, `-z`/`--null`, `--name-only`, `--show-origin`,
      `--show-scope`, `--includes`, `--default` and `--fixed-value`
      (`get` also `--all`, `--regexp`, `--value` and `--url`), each
      written in full as a word of its own. Those that take a value take
      it after `=` or as the next word, which must not start with a
      dash nor be a subcommand's name (git 2.46 may read
      `git config --file unset a.b` as `unset`), and a reading form has
      at most 32 words after `config`. Anything else counts as a write: a value
      (`git config core.hooksPath x`), `-e`, a writing action or
      subcommand, an abbreviated option (`--uns`), a `--no-` option,
      grouped short options (`-le`), `--comment`, an unknown option, a
      first name that is a subcommand (`git config --global set a.b c`),
      and a word only known when the command runs (`$C`, `"$(…)"`, a
      glob, or the arguments `xargs` adds). git's option parser accepts
      abbreviations, `--no-` forms and grouped short options, and git
      2.46 added subcommands, so the guard trusts only the forms it can
      read exactly as git does;
    - `git remote` except bare, with `-v` (once or more, `-vv`) or
      `--verbose`, `show` or `get-url`: `add`, `set-url`, `rename`, `remove`, `prune`,
      `update` and unknown subcommands all count;
    - a git command that is not built in (`git x`) with config or an exec
      path injected in the same command: git's `-c`, `--config-env` or
      `--exec-path`, or a word anywhere in the command naming
      `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT` with
      `GIT_CONFIG_KEY_<n>`, `GIT_CONFIG_GLOBAL`, `GIT_CONFIG`
      (any name starting `GIT_CONFIG`) or `GIT_EXEC_PATH`, in any case,
      or a word that sets `HOME` or `XDG_CONFIG_HOME`, where git finds the
      user's config (`HOME=/tmp/h`, `export HOME=…`, `HOME+=…`, or the bare
      name, which `read` and `printf -v` set; `$HOME` only reads it).
      An alias, or a program in the exec path, can make such a command
      `git config`
      (`GIT_CONFIG_PARAMETERS="'alias.x=config'" git x core.fsmonitor y`).
      An alias never replaces a command git builds in, so
      `git -c user.name=… commit` passes. The guard knows the built-in
      commands git has had since 2.31, and a newer one counts as not
      built in;
    - `git init` or `git clone` with `--template` (or an abbreviation),
      with config injected as above (`init.templateDir`), or with a word
      only known when it runs before a `--` (`git init "$TMPDIR/x"`; write
      the directory literally, or `git init -- "$TMPDIR/x"`), and any
      command naming `GIT_TEMPLATE_DIR`: git copies a template's hooks
      into `.git/hooks`. `git clone -c` or `--config` writes the new
      repository's config, and `--separate-git-dir` (or an abbreviation,
      with its value after `=` or as the next word) before a `--` counts
      as writing `.git/config`: it puts the git directory, its config and
      hooks, where no rule protects them;
    - `git sparse-checkout` except `list`, `check-rules` and `reapply`,
      and `git maintenance` except `run`: the others write config;
    - a git command only known when the command runs (`git $SUB`).

    A command that only mentions such a git command in a quoted
    argument the guard reads as a script
    (`git commit -m 'run git config core.x y'`), or in a here-document's
    line, is denied too, since a program may run the text, and the
    refusal says it was found in text: reword the text, or write it to a
    file first (with the editor's write tool, not a here-document) and
    pass the file (`git commit -F <file>`). A provably read-only command,
    as above (`grep`, `rg`, `find` without actions, `git log` and the
    rest of that list, with inert text and safe redirections), runs none
    of its words, so searching for such a command passes
    (`grep -rn 'git config core.x y' docs`); one that feeds the text to
    another program (`… | sh`), or computes a word (`"$(…)"`), is not
    read-only and is read as before.

    The guard reads a simple command's words for these rules once, so
    its work stays linear in the command's length, however often `git`
    repeats among them.
  - **What it misses.** A name spliced from parts the shell joins when
    the command runs (`.p${X}i`, `${X:-.pi}`, `.p$@i`, an option glued
    to it as in `mv -t.pi`); globs and brace expansions (`.p?`,
    `.claude/settings.js*`, `.claude/settings.{json,}`); a name only a
    variable or a command substitution produces at run time
    (`mv conf "$(cat name)"`); a script file, or a program in another
    language (`python3 -c …`), that writes on its own; a program a
    command starts that its configuration names (a repository's
    `core.fsmonitor`, `diff.external`); a symlink made earlier that
    leads into a protected path (`cd ./link`); a relative path that
    resolves into a protected location without naming it, since the
    guard reads the command's text, not the directory it runs in (from
    a worktree under `.claude/worktrees/`,
    `cd ../.. && echo {} > settings.json` or
    `echo {} > ../../settings.json` writes `.claude/settings.json`;
    Claude Code's OS sandbox covers this, pi has none); a function,
    alias or program on `PATH` that the user's shell setup puts in place
    of a listed one; git commands that write git's config as a side
    effect: branch, push and submodule upstream settings
    (`git branch -u`, `git push -u`, `git checkout --track`,
    `git submodule init`); git run under a name the command computes or
    another name (`$G config a.b c`, a renamed copy of git); a mistyped
    git command that git runs as the one it resembles when the user has
    set `help.autocorrect` (`git confi core.hooksPath x` runs
    `git config`; git leaves autocorrect off by default, and denying
    every command git does not build in would deny the user's own
    aliases); git commands
    from other programs that write config or hooks on their own
    (`git lfs install`); config or an exec path injected by an
    environment set before the command (the shell's own `GIT_CONFIG_*`),
    or by a variable name spliced from parts (Claude Code's sandbox
    protects `.git/config` and `.git/hooks`, pi has none); a path to the
    git directory that only a command
    produces when it runs (`cd "$(git rev-parse --git-dir)" && echo x >
    commondir`, `"$(printf '\056git')"`); a short name Windows made up
    from a hash after four `~n` names were taken (`GI4F3A~1`,
    `SE1A2B~1.JSO`), in a command or in a path as named in WSL (on
    Windows the engine resolves a tool's path to its long names); a symlink made earlier at a linked
    worktree's `.git/worktrees/<name>` or at a `.git` below a checkout's
    root, whose real path is not resolved as a protected location; and
    writers not listed above (`sort -o`, `curl -o`).
- **Tools are trusted by where they lie.** The engine refuses a tool in
  the session's folder, the repository or its worktrees, and trusts any
  other: an asdf-style shim outside the repository that runs the program a
  repository file (`.tool-versions`, a `path:` version) names, a folder
  outside the repository that the sandbox lets agents write (the session's
  temporary directory), and under pi, which has no sandbox, any folder you
  can write; likewise a Go module cache outside the repository that agents
  can write, where a planted toolchain would run. What Claude Code itself
  starts from `PATH`, such as the shell it runs a hook's command with, is
  outside the engine's reach. A session
  started in the root of a file system protects only the repository around
  its working directory and that repository's worktrees. See
  [The programs the engine runs](checks.md#the-programs-the-engine-runs).
- **A linked worktree agents can write may be made to stop counting.** A
  linked worktree counts only while its `.git` names its record (see
  [What the hooks run](#what-the-hooks-run)), so an agent that can write a
  linked worktree outside every folder that counts already (the main
  checkout, the folder the session started in, the repository around its
  working directory) can delete or repoint that `.git`, and from then on
  a tool in that worktree is trusted. In Claude Code's sandbox agents
  write only those folders and the session's temporary directory, so this
  needs a folder added with `--add-dir`, or pi, which has no sandbox.
  Worktrees under the main checkout, as Claude Code's
  `.claude/worktrees/<name>` are, count without that look.
- **The full tier runs the project's code.** Test suites, mypy's plugins
  and `npm` run with your rights and your `PATH`, as when you run the tests
  yourself. No hook runs them: the Stop hooks run the fast tier.
- **A Stop hook that cannot run does not block.** Claude Code cannot send an
  agent back to repair a hook that will not start. If the engine is missing,
  agents can stop with unchecked work, which is why the tech lead's final
  `millennium-code-qc gate --tier full --require-config` run is the last word.
- **Committed work in an engineer's worktree.** Stop hooks check what differs
  from `HEAD`. Before merging an engineer's branch, the tech lead runs
  `millennium-code-qc scope` and the full gate from the commit the worktree
  was dispatched from, so committed work is checked too.
- **Other harnesses** get the portable layers only: `AGENTS.md`, the skills,
  and the engine as a CLI (see
  [Installation: skills only](install.md#other-harnesses-skills-only)). pi is
  the exception: millennium's pi extension runs the same guard, gates and
  briefing (see [pi](pi.md)), without a sandbox behind them.

## Recommended settings

Keep the sandbox on and unsandboxed retries off, so a protected path cannot be
written by a command the hooks did not recognise:

```json
{
  "sandbox": {
    "enabled": true,
    "allowUnsandboxedCommands": false,
    "filesystem": { "denyWrite": ["./.millennium"] }
  }
}
```

`millennium-code-qc config apply` writes these into the project's
`.claude/settings.json`, together with enabling the plugin for the project.

## Finding the engine

Every hook runs `plugin/scripts/millennium-code-qc`, the launcher, with `/bin/sh`
(Git Bash's on Windows), so a launcher whose execute bit was lost in
packaging still runs. It runs, in order:

1. the binary named by `MILLENNIUM_CODE_QC`, if set (an empty value is
   treated as unset): one you built or vetted. It must be the absolute path of an executable regular file (in
   Git Bash also `C:/...` or `C:\...`, which the launcher turns into
   `/c/...` with `cygpath`). A bare name, a relative path, a folder or a
   file that cannot be executed exits 2 with a message saying so, and is
   never looked up on `PATH` or in the hook's working directory, both of
   which agents can write;
2. the release named in the plugin's `code-qc.lock` for your platform, kept
   in the plugin's `.code-qc/` directory (or the plugin's data directory),
   after checking its SHA-256 against the lock, on every run;
3. otherwise it downloads that release, refuses it unless the SHA-256
   matches, and keeps it for next time.

The first session after installing or updating the plugin downloads the
engine in its SessionStart hook. Agents' sandboxed shells can read and run
the kept binary but cannot change it. A binary that no longer matches the
lock is refused, never replaced silently; delete it to download it again.
Any failure blocks, with a message saying what to do. See
[Releasing](releasing.md) for how the lock is made.

The launcher runs outside the sandbox before any engine does, so it takes
its own tools (`dirname`, `uname`, `sha256sum` or `shasum`, `curl` or
`wget`, `mkdir`, `chmod`, `mv`, `rm`, and `cygpath` in Git Bash) only from
these system folders, never from `PATH`, which can start with a folder an
agent writes, where a planted `sha256sum` could vouch for a planted engine:
`/usr/bin`, `/bin`, `/usr/sbin`, `/sbin`, `/usr/local/bin`,
`/run/current-system/sw/bin` (NixOS), `/mingw64/bin` and `/clangarm64/bin`
(Git for Windows on x64 and arm64). A tool in none of them exits 2 and
names it: `cannot find sha256sum or shasum in /usr/bin:/bin:..., the only
folders the launcher takes its tools from; install it there`. The engine
gets your `PATH` unchanged, unset included.

Agents' shells and your `!` commands run the launcher by its path, so it
must be executable. Millennium 0.3.0 and earlier shipped it without its
execute bit: running it by path fails with "Permission denied", and the
hooks then block every tool call. Update the plugin, or run
`chmod +x` on `scripts/millennium-code-qc` in the plugin's installed
directory.

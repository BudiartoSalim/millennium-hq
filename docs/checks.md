# Checks

Every finding blocks. A finding is printed as `[gate/rule] file:line: message`.
This page lists each rule, what it enforces, and how to fix it.

**What runs today:** the `toolchain`, `structure`, `shell`, `hygiene`, `build`,
`tests` and `deps` gates, for Go, TypeScript, Python and shell.

**Tiers.** The **fast** tier is what hooks run on every agent turn; the
**full** tier is the default for `gate` and `audit`. They differ in three
places: the fast tier checks that changed logic comes with changed tests, and
the full tier also runs the test suites and measures coverage; the
supply-chain checks that need the network (release age, vulnerabilities,
registry signatures) run in the full tier only; and so does mypy, which runs
the project's own code (see [`build`](#build)).

How each language is read:

| Language | Parser | Needs |
|---|---|---|
| Go | The Go standard library, inside the engine | Nothing extra |
| TypeScript | The engine's own copy of the project's TypeScript compiler, through a small helper run with `node` (see [Genuine TypeScript only](#genuine-typescript-only)) | The project's dependencies installed (`npm ci`), with a genuine stable TypeScript release from 4.0 to 6.0.3: TypeScript 7 no longer ships the compiler API the helper uses, and blocks with a message saying so |
| Python | Python's `ast` module, through a small helper | Python 3.10 or newer, installed outside the repository, and at least as new as the Python syntax the project uses: the helper parses with that Python, never a newer one in a repository virtualenv, so newer syntax is `analysis-failed` |
| Shell | Line by line, for comments and risky constructs; `bash -n` and shellcheck in the `shell` gate | `bash`, and `shellcheck` unless `"shell": {"lint": "off"}` |

Shell scripts are `.sh` and `.bash` files, and extensionless files whose
shebang names `sh`, `bash`, `dash` or `ksh` (such as `bin/deploy`). Function
length, nesting and complexity need a full shell grammar, so they do not apply
to shell yet; the maintainability reviewer covers them.

The helpers ship inside the engine. They read nothing but the file they are
given and the engine's copy of the project's compiler. Python runs isolated
(`-I`) and without site-packages (`-S`), so modules in the repository or on
`PYTHONPATH`, a virtualenv's `.pth` files and the `sitecustomize.py` of an
editable install cannot run in their place.

## The programs the engine runs

Hooks run the engine outside the agents' sandbox, with your rights, and the
engine starts programs to read and check code. A program an agent, or a
dependency's install script, put in the repository would run with your
rights too, and could report a pass it did not earn. So the engine tells
two kinds of program apart.

**Trusted tools** read or check code, in every tier: `git`, `go` (for
`go env`, and to pick the Go toolchain that `go vet` and `go test` run from:
see [Go toolchains](#go-toolchains)), `gofmt`, `node`, the Python that runs the
analyzer helper, `bash` and `shellcheck`. The engine finds each on `PATH`,
but uses a copy only when neither its `PATH` folder nor any link on the way
to the file lies in a folder agents can write: the folder the session
started in (`CLAUDE_PROJECT_DIR`), the repository's working tree, its main
checkout and every other worktree, reached by name or through a link. So a
`git`, `node` or `python3` in the repository's `.venv/bin` or
`node_modules/.bin`, which an active virtualenv, `npm run` and `npx` put
first on `PATH`, is passed over, and the next one on `PATH` runs. Folders
are compared by what they are, not by how they are spelled, so another
letter case, a link or a Windows short name leads to the same folder.
Relative and empty `PATH` entries (`bin`, `.`, an empty one) are ignored:
each names a different folder in every directory a program runs in. Tool
folders that are git checkouts of their own outside the repository (nvm,
pyenv, Homebrew) are used as before.

Each trusted tool runs by its absolute path, with a `PATH` of the folders
that are left, so what it starts through `PATH` is found there too; on
Windows also with `NoDefaultCurrentDirectoryInExePath=1`, so that it does
not look in its working directory first. `go test` is the exception: it
gets your `PATH`, since the tests it runs are the project's, but runs the go
command of the toolchain the trusted `go` picked, never a `go` or `go1.X`
from your `PATH`.

The folders agents can write are worked out before the engine runs any
program, from files alone, the way git finds a repository: for the event's
working directory, the engine's own and `CLAUDE_PROJECT_DIR`, the nearest
folder at or above it with a `.git` entry, that repository's main checkout
and its linked worktrees (read from git's records under `.git/worktrees/`).
`CLAUDE_PROJECT_DIR` itself always counts. Once git has answered, the
worktrees of the repository's common git directory are added before any
other tool is looked up; git's answer adds no folder of its own, so a
`core.worktree` naming `/usr/bin` refuses no tool there. Claude Code sets
`CLAUDE_PROJECT_DIR` for hooks; pi does not, and runs every hook in the
session's folder, so there the working directories decide.

A worktree counts only when it is one, as git checks: the main checkout
when its `.git` is the repository's git directory, and a linked worktree
when its `.git` file names its record under `.git/worktrees/`. A record
naming any other folder, such as `/usr/bin`, makes nothing agent-writable.
A `.git` that cannot be read keeps its folder counted. A tool refused
because of a folder only a record names says so, and names the record and
the fix (`git worktree remove --force <path>`, or delete the record and run
`git worktree prune`). A record, `commondir` or `.git` file whose path goes
through a path that leads somewhere else for each process (`/proc/self`,
`/proc/<pid>`, `/dev/fd`), such as `/proc/self/root/usr/bin`, makes nothing
agent-writable. Every file and folder read there is opened without
following a link in its last name and without waiting on a named pipe: a
records directory (`.git/worktrees`) that is a link, a named pipe or a
file, even one swapped in while it is read, blocks every write at once,
with a message naming it, rather than holding the hook. A linked worktree
outside every folder that counts already can be made to stop counting by an
agent that can write it, by deleting or repointing its `.git`; in Claude
Code's sandbox that needs a folder added with `--add-dir`, and pi, which
has no sandbox (see [What the hooks cannot do](hooks.md#what-the-hooks-cannot-do)).

When the only copy of a trusted tool lies in such a folder, the gate blocks
with `tool-missing`, and the message says where the copy is and why it is
not used:

```
go is required because languages includes go, but it cannot be run: go is at /work/app/.venv/bin/go, which the engine does not run: its path leads through "/work/app", where agents can write, so it may not be the program it claims to be; install go outside the repository, in a folder on PATH
```

For Python it says to install Python 3.10 or newer outside the repository:
a Python found only in the repository's `.venv` blocks, even when it is a
link to a system Python, since the folder it is found through is the
repository's. A copy found only through a relative `PATH` entry is named
with the reason `its PATH entry is not an absolute path`. For `git`, which
the engine needs before any gate, every hook blocks instead, with
`git, which the engine needs to find the repository, cannot be run:` and
the same explanation.

**Project tools** run the project's own code on purpose: the test suites,
mypy, which imports the plugins the project's mypy config names, and `npm`
(`npm audit signatures`). They run in the full tier only, which you or the
tech lead start, and they are found on and given your `PATH` as you set it,
an active virtualenv's included: a full-tier run in the repository's
virtualenv runs the Python suite with that virtualenv's Python.

The folder a refusal names, and every path that comes from a file agents
can write, is shown quoted and cut to 200 characters.

### Programs that do not finish

Every program the engine runs, trusted or project tool, runs until a
deadline: 10 minutes each when you run the engine yourself (`gate`,
`audit`), 15 minutes for a test suite, or sooner when the run has less
time left. A program that reaches it is stopped, with every process it
started on Linux and macOS, and its check blocks with `tool-failed`; so
does one that a signal ended, or that the engine stopped because it was
interrupted. What such a program printed, and its exit status, are never
read as an answer: a `mypy` or `shellcheck` killed while it ran blocks,
though its status could look like "findings" or "none". The message names
the program, its arguments, the deadline, and any named pipe, device or
socket found among the folder it ran in, its arguments and the other files
it reads: a program that reads such a file waits on it without end. Only
the files that program reads are looked at: git's own files and the
`.gitignore` and `.gitattributes` files only for git (below), not for
`bash -n`, `shellcheck` or `gofmt`. A tool that loads whole packages or a whole
project (`go vet`, `go test`, `tsc`, `mypy`, `npm`) also reads files no
one gave it, so for it the engine looks through the folder it ran in and
the folders below it, but links and the folders that tool skips: for the
go command (and `npm`) names that start with `.` or `_`, `testdata` and
`node_modules`; for `tsc` names that start with `.`, `node_modules`,
`bower_components` and `jspm_packages`; for `mypy` names that start with
`.` (its `.mypy_cache` included), `__pycache__`, `site-packages` and
`node_modules`. A named pipe left as a `.go` file in a package `go vet`
loads is named too, and so is one left in `src/_internal/` for `tsc` or
in a `_private` package for `mypy`, which load those folders. The engine looks at
most at 4,096 files, and through folders for at most a second, and only
once a program did not finish. Each value is quoted and cut to 200
characters:

```
gofmt: gofmt could not run: "gofmt" did not finish within 10m0s, so the engine stopped it and what it checks was not checked; it ran as "gofmt" "-l" "/work/app/svc/a.go"; "/work/app/svc/a.go" is a named pipe: a program that reads such a file waits on it without end, so replace each with a regular file or remove it
```

Replace or remove each file it names. When it names none, the machine may
have been busy: run the check again, and if it stops again, find what the
program waits on (run it yourself with the arguments the message shows).
The files are looked at without being opened, so the look itself never
waits. On Windows only the program itself is stopped, not the processes it
started, and the engine waits at most 2 more seconds for its output (see
[Deadlines](hooks.md#deadlines)). On Linux and macOS, too, a process that
leaves the program's process group, as one that calls `setsid` does, is
not stopped with it and may go on running after the check has blocked;
the engine stops process groups and does not follow each process. This is
a known limit. The analyzer helpers serve a whole run;
each file they analyze has its own limit of 60 seconds, or less when the
run has less time left.

git has the same deadline. When a git call does not finish, nothing the
run needs from git can be told, so the run as a whole blocks, rather than
one check: `gate` and `audit` fail with the message, and a hook gives it
as the reason it blocks (see [Deadlines](hooks.md#deadlines)). The
message says which step needed git, then names git, its arguments, the
deadline and any named pipe, device or socket among git's own files, in
the git directory and in the common directory where a linked worktree
keeps them apart (`HEAD`, `config`, `commondir`, `index`, `packed-refs`,
`info/exclude`), the `.gitignore` and `.gitattributes` files in each
folder on the way to the folder it ran in and to each path it was asked
about, and those paths; for a call that reads the whole working tree
(listing untracked files, a diff of every tracked file), the engine also
looks through the tree as it does for a tool that loads whole packages,
but passing over `.git` alone, since git enters every folder it does not
ignore, `testdata`, `.github`, `_tools` and `node_modules` included: so a
named pipe left as a `.gitignore` in any folder is named. `node_modules`
folders, which git mostly ignores and which can hold more files than the
engine looks at, are looked through last, after every other folder, so a
large one does not keep a named pipe deeper in your own folders from
being named:

```
millennium-code-qc: BLOCKED: find repository root: git rev-parse --absolute-git-dir --path-format=absolute --git-common-dir --show-toplevel: "git" did not finish within 10m0s, so the engine stopped it and what it checks was not checked; it ran as "git" "-c" "core.fsmonitor=false" "-c" "safe.bareRepository=explicit" "-c" "alias.remote-%.command=" "-C" "/work/app" "rev-parse" "--absolute-git-dir" "--path-format=absolute" "--git-common-dir" "--show-toplevel"; "/work/app/.git/HEAD" is a named pipe: a program that reads such a file waits on it without end, so replace each with a regular file or remove it
```

What git printed before it was stopped is never read: a git stopped
while it said `not a git repository` does not make the folder one
outside any repository, which would pass. Nor is a `git version` that
was stopped taken for an older git: the message names that call and the
deadline it had.

What this does not cover:

- **Version-manager shims that obey repository files.** A shim outside the
  repository, such as asdf's, picks the program to run from a file in the
  repository (`.tool-versions`), and asdf's `path:` versions run a program
  from any folder that file names. The engine sees only the shim, which it
  trusts. Where agents could change that file, keep such shims off the
  `PATH` hooks run with, or install the tools without them.
- **What Claude Code itself starts from `PATH`**, such as the shell it runs
  a hook's command with, before the engine runs.
- **Project tools are not confined.** The full tier runs the project's
  tests and mypy's plugins with your rights, as running the tests yourself
  does. Agents run them in their sandbox; run the full gate where you would
  run the tests.
- **Other folders agents can write.** Only the folders above count. A
  folder outside them that your sandbox settings let agents write (the
  session's temporary directory, an extra writable directory), or under pi
  any folder you can write, is trusted: keep such folders off `PATH`.
- **A Go module cache outside the repository** that agents can write: see
  [Go toolchains](#go-toolchains).
- **The root of a file system** never counts as a folder agents can write,
  since it would leave no tool to trust. A session started in `/`, as in
  many containers, protects only the repository around the working
  directory and its worktrees; a repository whose working tree is the root
  itself, or a Windows `subst` drive used at its root, is not protected.
- **Outside any repository.** Where no folder at or above the working
  directory has a `.git` entry and no git can be trusted, a hook passes, as
  it does in any folder outside a repository (the session's project is
  still checked, see [Hooks](hooks.md#which-repositories-the-hooks-check)); with `GIT_DIR` or
  `GIT_WORK_TREE` set it blocks instead, since git would find the
  repository they name.

## `toolchain`

| Rule | Fires when | Fix |
|---|---|---|
| `tool-missing` | A tool the configured checks need cannot be found on `PATH`, or only in a folder agents can write (see [The programs the engine runs](#the-programs-the-engine-runs)). | Install it, outside the repository, in a folder on `PATH`. The message says which tool, why it is needed, and where an ignored copy is. |

Required tools per language: Go needs `go` and `gofmt`; TypeScript needs
`node`; Python needs `python3`, `python` or `py`; `"python": {"typeCheck":
"mypy"}` adds `mypy`, in the full tier only, which alone runs it; shell
needs `bash`, plus `shellcheck` unless `"shell": {"lint": "off"}`. A missing
tool always blocks: a check that cannot run never counts as a pass.

## `structure`

Reads the code of every changed (or, in an audit, every) file of a language
its component lists.

### Limits

Every function must meet these limits. The values shown are the defaults;
a convention pack can set its own, and a component can override them with a
reason (see [Function limits](configuration.md#function-limits)).
`config explain <file>` shows the limits in force for a file.

| Rule | Default limit | Notes |
|---|---|---|
| `function-length` | 50 lines, from the first line of the function to its last | Test files are exempt: table-driven tests are long by nature. |
| `nesting-depth` | 3 levels | Each `if`, loop, `switch`, `select` and function literal opens a level; `else if` does not. |
| `cognitive-complexity` | 15 | See below. |

Generated files outside tested layers are skipped: a `Code generated ...
DO NOT EDIT.` header in Go; `@generated` or `Code generated ... DO NOT
EDIT` in the first five lines of a TypeScript file; and those or a bare
`DO NOT EDIT` in the first five lines of a Python file. In a **tested layer** (`domain` and
`application` under clean-architecture) the marker exempts nothing, since
anyone who edits a file can add one: a marked file there is held to the
limits like hand-written code, and each finding on it says so. Declare
generated code in a tested layer with
[`exclude`](configuration.md#generated-code) in the config instead. Test files are
`_test.go`; `*.test.ts(x)`, `*.spec.ts(x)` and files under `__tests__/`;
`test_*.py`, `*_test.py` and files under `tests/`.

Which functions are measured: in Go, every function and method. In TypeScript,
function declarations, functions and arrow functions assigned to top-level
constants, class methods, accessors and arrow-function properties, methods of
top-level object literals, and callbacks passed to top-level calls (keyed like
`app.get("/users")` or `test("rejects bad input")`). In Python, module-level
functions and class methods, nested classes included. Nested functions count
toward the function that contains them.

**Cognitive complexity** measures how hard a function is to follow, using the
SonarSource definition:

- branching and looping structures cost 1, plus 1 for each level they are
  nested in: `if`, `switch`/`match`, `select`, every loop, a ternary
  (`a ? b : c`, `b if a else c`), and `catch`/`except`;
- `else if`/`elif` and `else` cost 1, and so does a loop's `else` in Python;
- each run of the same logical operator costs 1: `a && b && c` is 1,
  `a && b || c` is 2 (`??`, `and` and `or` count the same way);
- `goto`, labelled `break` and `continue`, and a direct recursive call cost 1.

**Fix:** split the function by responsibility; return early instead of
nesting; move a complex condition into a well-named helper. A fix that adds one
more branch to an already branchy function is the wrong fix.

**Existing code:** when `gate` compares with a base, a function that already
exceeded a limit may stay over it but must not get worse. `audit` applies the
full limits to everything.

### Layer rules

| Rule | Fires when | Fix |
|---|---|---|
| `layer-import` | A file imports something its layer may not depend on. | Depend on an interface (a port) in an inner layer instead, and implement it outward. The message names both layers and what is allowed. |

Only imports a change adds are checked; existing imports are held to the rules
by `audit`. The layers and their rules come from the convention: see
[Clean Architecture](conventions/clean-architecture.md).

### Problems that block because a check cannot run

| Rule | Fires when | Fix |
|---|---|---|
| `analysis-failed` | A file cannot be read or parsed: a syntax error, a symlink, a named pipe or other special file (refused at once, even one put in the file's place while it is read), a file larger than 4 MiB, a Go file without `go.mod` in its folder or any folder above it in the repository, a `go.mod` that is a symlink, a named pipe or another special file, a TypeScript project whose dependencies are not installed, whose TypeScript is not a genuine listed release (see [Genuine TypeScript only](#genuine-typescript-only)) or is 7 or newer, Python older than 3.10. | Fix the cause the message names. Exclude generated or vendored files in the config. |
| `component-ambiguous` | Two components match a file equally. | Make one component's pattern more specific. |
| `analysis-unavailable` | A component lists a language whose code checks this engine version does not have. | None: the code cannot pass until an analyzer for it ships. |
| `convention-unavailable` | A component's convention has no pack (only possible when the config was not loaded through the engine), or its pack governs the component's language but has no layer paths for it. | Add the language's paths to the pack, or remove the language from the pack's `languages`. |

TypeScript is read with the engine's copy of the project's compiler (see
[Genuine TypeScript only](#genuine-typescript-only)). When it cannot be
used, `analysis-failed` says `the typescript package cannot be loaded for
<file>` and why.

## Genuine TypeScript only

The TypeScript checks (the analyzer behind `structure`, `hygiene` and
`tests`, and `tsc` in `build`) use the project's TypeScript compiler, but
never run the package in `node_modules`, which an agent or a dependency's
install script could have changed. The engine embeds a list of every
stable TypeScript release from 4.0 to 6.0.3, as npm published them, with
the size and SHA-256 of each file of a release it reads or runs:
`lib/typescript.js` (the compiler API), `lib/tsc.js`, `lib/_tsc.js` where
the release has it, and the `lib/lib*.d.ts` declarations. For each project
it:

1. finds the project's `node_modules/typescript` (below);
2. reads the version its `package.json` claims, as data: no code of the
   package runs to find it, and nothing else in `package.json` matters;
3. refuses a version that is not on the list: a pre-release (`-beta`,
   `-rc`, `-dev`), a release older than 4.0, a patched compiler that
   states its own version, or a release newer than the engine;
4. reads each listed file without following a link or waiting on a named
   pipe, and refuses the package unless every one is byte for byte the
   release's; other files in the package are never read, so they may
   differ;
5. runs its own copy of exactly those files, checked again before each run
   (see [The engine's copy](#the-engines-copy)).

It looks for `node_modules/typescript` in the folder of the file's (or the
TypeScript project's) nearest `package.json` and in each folder above it up
to the repository root, and nowhere else. A `node_modules` folder above the
repository, `NODE_PATH` and Node's global folders (`~/.node_modules`,
`~/.node_libraries`, `<prefix>/lib/node`) are never searched. A
`node_modules` inside the repository that links elsewhere (pnpm's layout)
counts, since where it stands is judged before the link is followed; npm's
and yarn's `node_modules` layouts work as well.

What blocks, and what to do (the analyzer's findings are `analysis-failed`,
`tsc`'s are `build`'s `tool-failed`; `<package>` is the package folder
relative to the repository's root, and a claimed version is quoted, with
every byte that is not printable ASCII escaped, and cut after 40
characters):

| Message says | Why | Fix |
|---|---|---|
| `<package> claims TypeScript "<version>", which is not a release millennium runs: it runs only the stable releases from 4.0 to 6.0.3, as published, never a pre-release, a patched compiler or a release newer than the engine` | The version is not on the list. | Install a listed release and run `npm ci`. A release newer than 6.0.3 needs a newer engine. |
| `<package> claims TypeScript "<version>", but its lib/tsc.js is not that release's: its content differs` (or `its size differs`, `it is missing`, `it is a symlink, not a regular file`) | A file the engine runs or reads is not the release's: a patched compiler (`patch-package`, an edited file), a partial install, a link. | Reinstall the project's dependencies (`npm ci`), which restores the genuine release byte for byte. A patched TypeScript cannot be approved. |
| `typescript "<version>" in <package> has no classic compiler API (TypeScript 7 replaced it)` | TypeScript 7 or later. | Use TypeScript 6 or older for the checks. |
| `it is in none of "<folder>", ..., and millennium looks for it only inside the repository` | No `node_modules/typescript` was found. | Install the project's dependencies (`npm ci`) inside the repository. |
| `millennium runs TypeScript only from its own copy, which it keeps, with the scripts node runs and tsc's build-info files, in a private place, never in the repository or a temporary folder, and no private place can be used: <each place and why>` | Neither private place (see below) could be used: `CLAUDE_PLUGIN_DATA` and the user cache directory are unset, not absolute, inside the repository or reached through it, or cannot be written. No TypeScript check runs: `structure` reports it as `analysis-failed`, `build` as `tool-failed`. | Set `CLAUDE_PLUGIN_DATA`, or the user cache directory (`XDG_CACHE_HOME`, else `~/.cache`, on Linux; `~/Library/Caches` on macOS; `%LocalAppData%` on Windows), to a folder outside the repository that you can write. Claude Code sets `CLAUDE_PLUGIN_DATA` for its hooks. |
| `millennium runs no script but its own, and <file> is not the one the engine wrote` | The file node was given changed after the engine wrote it. | Run the check again. |

### The engine's copy

The engine keeps its copy of a release in the first of these private
places where it is, or can be made, whole:

1. `$CLAUDE_PLUGIN_DATA/typescript/<version>`, the plugin's data
   directory, which sandboxed agents cannot write;
2. `millennium/typescript/<version>` in the user cache directory
   (`$XDG_CACHE_HOME`, else `~/.cache`, on Linux; `~/Library/Caches` on
   macOS; `%LocalAppData%` on Windows).

A place that is not absolute, or lies in or is reached through a folder
agents can write, is skipped. There is no third place: never a temporary
folder, since a hook may inherit the sandbox's `TMPDIR`, which agents
write. When neither place can be used, every TypeScript check blocks with
one message that names each place, why it could not be used and what to
set (see the table above). A copy holds the listed files under `lib/` and
nothing else (19 MB for 6.0.3). It is built beside its place and renamed
into it, and hashed again before every run, where an entry that is not
listed fails it too; a copy that fails is made anew once from the
project's package, read and checked again, in the first place where that
works. Copies of versions you no longer use stay until you delete them;
the engine makes a deleted one again. The scripts node runs for the engine
(the analyzer helper and the runner of `tsc`) are kept beside the copies,
in `typescript/scripts/<sha256>.js`, and node runs a script only when its
bytes match the hash the engine gives it. Each of these is written only
when it is missing or has changed. `tsc`'s build-info file is made there
too, new for each run and removed after it (see [`build`](#build)).

`node` is a trusted tool (see
[The programs the engine runs](#the-programs-the-engine-runs)), and runs
the copy with a module guard: whatever the environment says, it loads no
module but Node's own and the copy's files, so the modules a compiler asks
for on its own (`source-map-support`, `@microsoft/typescript-etw`) are not
loaded from the repository. It runs without `NODE_OPTIONS`, `NODE_PATH`,
`NODE_ENV`, `TS_ETW_MODULE_PATH`, `NODE_COMPILE_CACHE` and
`NODE_COMPILE_CACHE_PORTABLE`, and with `NODE_DISABLE_COMPILE_CACHE=1`:
Node's compile cache stays off, since nothing checks what a cache holds,
and a planted entry would run as the code of a file node read from the
copy. A plain `--max-old-space-size=<n>` in
`NODE_OPTIONS` is passed on as an argument (the last one), so a large
project keeps the heap it needs.

## `shell`

Runs on every changed script of a component that lists `shell`.

| Rule | Fires when | Fix |
|---|---|---|
| `syntax-error` | `bash -n` cannot parse the script. Nothing else is checked until it parses. | Fix the syntax error. |
| `strict-mode` | An executable script (one with a shebang) does not switch on `errexit` and `nounset`, plus `pipefail` for bash and ksh, within its first 40 lines. | Add `set -euo pipefail` (bash) or `set -eu` (sh) after the shebang. A script without a shebang is a library meant to be sourced and is exempt. |
| `shellcheck` | shellcheck reports a problem on a line the change touched (every line, for a new script or an audit). The code, such as `SC2086`, links to shellcheck's explanation. | Fix it, or suppress that one code with a written reason: `# shellcheck disable=SC2016 # printed for the user to copy`. |

An existing script that already lacked strict mode is not blocked when it is
edited; `millennium-code-qc audit` lists it. The finding is about the whole
file and is reported on line 1, and no `millennium:allow` comment covers it
(see [Waivers](#waivers)). A test harness that must keep
running after a failing test, and so enables `errexit` only inside each test
function, can have the rule switched off for its files:
`{ "check": "shell/strict-mode", "paths": ["tests/**/*.sh"], "reason": "..." }`
in the config's [`disable`](configuration.md#disabling-a-check). shellcheck runs with `--norc`, so a
`.shellcheckrc` cannot switch checks off, and with `-x
--source-path=SCRIPTDIR`, so `# shellcheck source=` paths resolve relative to
the script. A library without a shebang or `# shellcheck shell=` directive is
linted as bash.

## `hygiene`

Runs on the lines a change touched (every line, for a new file or an audit).
A changed gitlink is a submodule's commit, not a file, and is left out
rather than reported as `scan-failed` (see
[Nested repositories and gitlinks](#nested-repositories-and-gitlinks)).

| Rule | Fires when | Fix |
|---|---|---|
| `secret` | Any text file, in a component or not, holds something shaped like a credential: AWS, GitHub, Slack, Google, Stripe, Anthropic and OpenAI keys, private keys, JSON Web Tokens, or a random-looking quoted value assigned to a name such as `password`, `token` or `api_key`. Placeholders (`changeme`, `${VAR}`, `<your-key>`, `example`) are ignored. | Load it from the environment or a secret store, and rotate it if it was real. A deliberate fixture can be waived (below). |
| `banned-construct` | Analysed code uses something that is a common security hole: `eval`, `new Function`, Python `exec`; a command run through a shell (`shell=True`, `os.system`, `exec.Command("sh", "-c", ...)`, `child_process.exec`, `curl ... \| sh`); TLS verification off (`InsecureSkipVerify`, `verify=False`, `rejectUnauthorized: false`); unsafe deserialisation (`pickle.loads`, `yaml.load` without a safe loader); raw HTML (`innerHTML`, `dangerouslySetInnerHTML`); a TypeScript `any`. | Use the safe form the message names. If the construct is truly needed, waive it with a reason. |
| `suppression-without-reason` | A directive switches a checker off without saying why: `eslint-disable`, `@ts-ignore`, `@ts-expect-error`, `//nolint`, `#nosec`, `# noqa`, `# type: ignore`, `# pragma: no cover`, `# shellcheck disable=`, coverage ignores (`istanbul`, `c8` and `v8 ignore`, and Node's `/* node:coverage disable */` and `/* node:coverage ignore next */`). Node's test runner reads its directives from the raw lines of a file, not from its comments, so in a TypeScript file a line that holds one counts wherever it sits: in a comment, a string or a template literal (`export const tag = "/* node:coverage disable */";` switches coverage off for the rest of the file). | Add the reason after ` -- ` or a second comment marker, or as a comment on the line above: `//nolint:gosec // the hash is a cache key, not a secret`. A reason has at least ten letters. A comment above that is itself a suppression or a coverage directive (`node:coverage enable` included) is no reason, nor is a comment on a line that mentions `node:coverage` anywhere. Node reads its directives only as written, so a `node:coverage` directive takes its reason on the line above only (see `ignored-directive`); if the text is not meant as a directive, write it so that Node does not read it (`"/* node:" + "coverage disable */"`). |
| `ignored-directive` | A line of a TypeScript file, in a comment, a string or anywhere else, reads like one of Node's coverage directives (`node:coverage disable`, `enable` or `ignore next`) but is not written as Node reads it, so Node ignores it: Node's test runner reads only `/* node:coverage disable */`, `/* node:coverage enable */`, `/* node:coverage ignore next */` and `/* node:coverage ignore next <n> */`, written exactly so, anywhere on a line. A reason added after the directive (`/* node:coverage disable -- why */`), other spacing, or the `//` form makes it no directive, and an ignored `enable` leaves coverage off for the rest of the file. Only TypeScript runs on Node: the same text in Go or Python steers nothing and is not reported. | Write the directive exactly, and put its reason in a comment on the line above: `// the Windows branch runs only on Windows` then `/* node:coverage ignore next */`. Text that is not meant as a directive, such as a string naming one, is split so that it no longer reads like one (`"node:" + "coverage disable"`). |
| `todo-without-link` | A `TODO`, `FIXME`, `XXX` or `HACK` marker has no issue reference. | Link one (`#123`, `PROJ-45` or a URL), or do the work now. |
| `scan-failed` | A file cannot be read or analysed, so it could hold anything. | Fix the cause; exclude large generated or vendored files in the config. |

Binary files (a NUL byte in the first 8000 bytes, as git decides) are skipped.

### Waivers

`millennium:allow <rule> -- <reason>` on the line itself or the line directly
above waives that rule there, in any file and any comment syntax:

```python
# millennium:allow secret -- the AWS documentation's example key, used as test input
EXAMPLE_KEY = "AKIAIOSFODNN7EXAMPLE"
```

Waivers apply to `secret` and `banned-construct`. A waiver needs a reason of
at least ten letters, or it waives nothing. A waiver naming any other rule
has no effect, wherever it is written. Any other rule, such as
`shell/strict-mode`, is switched off for the files it does not fit by a
[`disable` entry with `paths`](configuration.md#disabling-a-check) in the
config, which the user applies.

## `build`

Runs each language's own tools on the modules and projects a change touches.

| Rule | Fires when | Fix |
|---|---|---|
| `gofmt` | A changed Go file is not gofmt-formatted. | Run `gofmt -w` on it. |
| `vet` | `go vet ./...` reports a problem, or a compile error, anywhere in a touched module. | Fix it. Compile errors outside the changed files still block: the change may be what broke them. |
| `type-error` | `tsc --noEmit`, run from the engine's copy of the project's compiler, reports an error in a touched TypeScript project, or mypy (when `"python": {"typeCheck": "mypy"}`, in the full tier only) reports one in the changed Python files. | Fix the type error. |
| `tsconfig-weakened` | The effective tsconfig, with `extends` resolved by `tsc --showConfig`, does not set `"strict": true`, or switches an option of the strict family (`strictNullChecks`, `noImplicitAny`, ...) back off. | Restore strict mode. |
| `tsconfig-missing` | A TypeScript file has no `tsconfig.json` at or above it inside its component. | Add one. |
| `go-module-outside-component` | A changed Go file has no `go.mod` that is a regular file at or above it inside its component, but one above the component in the repository (component `svc/pkg`, `go.mod` in `svc`). The gates build and test only modules inside a component, so neither `go vet` nor `go test` would run on it. A `go.mod` that is not a regular file, such as a link, does not count, and the other gates report it too. One finding per file. A Go file with no `go.mod` anywhere is `structure`'s `analysis-failed` instead. | Make the component's path the module's folder or one above it (`svc`), or give the component its own `go.mod` as a regular file. |
| `tool-failed` | A tool could not run, did not finish within its deadline, was ended by a signal, or failed without output the engine can read (see [Programs that do not finish](#programs-that-do-not-finish)); for `go vet`, also when no Go toolchain may run in its module (`go vet: <why>`, see [Go toolchains](#go-toolchains)); for `tsc`, also when no private place can be used (see [The engine's copy](#the-engines-copy)). | The message carries the tool's own output, or says what to change. |
| `go-cache` | The go command cannot write the build cache it would use, so no Go tool ran (see [Go caches](#go-caches)). | Run the line the message gives, then run the gate again. |
| `goflags` | `GOFLAGS` holds a flag off the allowlist, so no Go tool ran (see [GOFLAGS](#goflags)). | Run the line the message gives: it keeps the allowed flags and drops the rest. |
| `goenv-file` | The GOENV file (`go env -w`) sets a setting that chooses a program the go command runs, or its flags, to something other than its default, so no Go tool ran (see [Go settings that choose programs](#go-settings-that-choose-programs)). | Run the `go env -u` line the message gives, or set the value in the environment if you chose it. |
| `go-toolchain` | The engine picks no Go toolchain with the trusted `go`: it is older than Go 1.23 or no release, its module cache lies where agents can write, or the GOENV file's `GOTOOLCHAIN` picks an older toolchain; so no Go tool ran (see [Go toolchains](#go-toolchains)). One finding, however many modules changed. | The message ends with the fix. |

TypeScript is checked with the engine's copy of the project's compiler, a
genuine listed release from the project's `node_modules`, or a parent's in
a workspace that hoists it (see
[Genuine TypeScript only](#genuine-typescript-only)). `tsc` runs as
`tsc --noEmit --pretty false -p . --incremental --tsBuildInfoFile <file>
--generateTrace null`, where `<file>` is a build-info file of the engine's
for this run alone, and `--generateTrace` is left out on TypeScript 4.0,
which does not know it. `tsc` keeps no state between runs: every check
starts from the files as they are, and none rests on what an earlier run
recorded, which could hide an error (with
`assumeChangesOnlyAffectDirectDependencies`, a build-info file kept from an
earlier run hides a type error in a file that imports the changed one only
indirectly). The file is made in a new folder of its own, readable by you
only, in the private place of the copy (see
[The engine's copy](#the-engines-copy)), never in a temporary folder:
`typescript/tsbuildinfo/run-<random>/tsbuildinfo`, and the folder is
removed when `tsc` is done. `tsc` runs with a build-info file at all
because a project that sets `composite` refuses to run without one, and
turning `composite` off would change what `tsc` reports. A run that is
stopped before it ends (a hook's budget, a killed engine) can leave its
folder behind; nothing reads it, and the next run of `tsc` removes every
`run-*` folder more than 15 minutes old. One it cannot remove is tried
again by later runs; if such folders pile up past 256 entries, the type
check blocks with `tool-failed`, naming the folder: remove its `run-*`
folders that are more than 15 minutes old. Options on the command line win
over `tsconfig.json`, so
`tsc` writes no file at a place `tsconfig.json` names (its
`tsBuildInfoFile` or `generateTrace`), and reads no build-info file
(`.tsbuildinfo`) from the repository: one forged to say that a project has
no errors hides none. An error in a declaration of
the compiler's library (`lib.dom.d.ts`) is reported under the project's
`node_modules/typescript/lib/`, never under the engine's copy.
`tsc --showConfig -p .`, which `tsconfig-weakened` reads, runs from the same
copy.

mypy runs in the full tier only: it imports the plugins the project's mypy
config names, which are the project's own code, so the hooks, which run the
fast tier outside the agents' sandbox, never start it. With
`"python": {"typeCheck": "mypy"}`, every report of the fast tier, a pass
included, says that mypy was not run and where it is, so a fast-tier pass
is never read as type-checked:

```
  not run: mypy (python.typeCheck is "mypy") runs the project's own code, so only the full gate runs it: millennium-code-qc gate --tier full
```

The JSON report lists it in `notRun` (see [the CLI](cli.md#json-reports)).
A Stop hook that passes shows no report, so the context the
`SessionStart` and `SubagentStart` hooks give each session and subagent
says, with that setting, that the hooks do not run mypy and that
`millennium-code-qc gate --tier full` does.
mypy is a project tool, found on your `PATH`, an active virtualenv's
included; a missing mypy blocks (`tool-missing`) in the full tier only.

`go vet` runs as
`go vet -mod=readonly -json=false -n=false -fix=false ./...`. A flag on the
command line wins over `GOFLAGS`, so whatever your `GOFLAGS` says, `go vet`
cannot change `go.mod`, and it prints its issues as lines the engine reads
rather than as JSON (`-json`), the commands it would run (`-n`) or nothing
while it applies their fixes (`-fix`); the rest of your `GOFLAGS` (build
tags, for one), which must be on the [allowlist](#goflags), applies. A go older than 1.26, whose `go vet` has no `-fix`,
refuses `-fix=false`, and cannot take `-fix` from `GOFLAGS` either: the
engine runs it again without that flag. The `deps` gate reads `go env`; a
`GOFLAGS` with `-changed`, which makes `go env` leave out every value at its
default, blocks it with `registry-failed`: remove `-changed`.

### Go caches

Before the first Go tool of a run (`gofmt` and `go vet` here, `go test` in
the `tests` gate), the engine checks `GOFLAGS` (see [GOFLAGS](#goflags))
and the GOENV file's settings that choose programs (see
[Go settings that choose programs](#go-settings-that-choose-programs)),
asks the go command where its build cache is,
with `go env GOCACHE`, so a `go env -w` setting counts, and tries to write
there: it creates and removes a file of a random name in that directory, or
in its nearest parent that exists. It does this once per run, and only when
a Go tool is about to run. When the write fails, no Go tool runs, and the
gate blocks with `go-cache`: the message names `GOCACHE`, its location and
why it cannot be written, and gives the line that fixes it for the session:

```
export GOCACHE="$TMPDIR/go-cache" GOMODCACHE="$TMPDIR/go-mod" GOPATH="$TMPDIR/go"
```

This is what happens in Claude Code's sandbox, whose home directory is
read-only; run the line in the shell the agents use (see
[Installation: Go caches in the sandbox](install.md#keep-the-sandbox-on)).
A cache under the session's `TMPDIR` is shared with every agent of that
session. When `go env` itself fails, the gate blocks with `tool-failed`
and go env's error, and when that error says a directory cannot be written,
it gives the same line. When a Go tool fails and its output names the module cache,
`GOPATH` or the build cache as unwritable (permission denied, a read-only
file system, an operation not permitted, access denied), as when a module
must be downloaded, the finding names that cache and gives
the same line. For `go test`, the lines that say why a package's setup
failed (`a/a.go:3:8: mkdir …/pkg/mod/cache: permission denied` before
`FAIL … [setup failed]`) stay in the finding, at most five per package.

The engine sets no other Go variable for the Go tools it runs than
`GOTOOLCHAIN` and `GOROOT`: `go vet` and `go test` run the go command of
the toolchain picked for their folder with `GOTOOLCHAIN=local` and its
`GOROOT`, and every `go env` runs with `GOTOOLCHAIN=local` (see
[Go toolchains](#go-toolchains)). `gofmt`, `go vet` and `go env` get the
environment you gave the engine with `PATH` cut to the folders agents
cannot write (see
[The programs the engine runs](#the-programs-the-engine-runs)), and
`go test` gets your `PATH`. The `go env` calls that read the GOENV file's
settings, and the one that picks a toolchain, set variables of their own,
to read them and to start or download nothing unchecked (below).

### GOFLAGS

`GOFLAGS` applies a flag to every go command that defines it, `go test`'s
test flags included, so it could choose which tests run (`-run`, `-skip`,
`-short`), swap the tools the go command runs (`-toolexec`, `-vettool`,
`-exec`, `-overlay`, `-modfile`), or stamp version-control information
(`-buildvcs`), which runs git in the repository without the protections the
engine gives its own git calls. So before the first Go tool of a run, the
engine reads `GOFLAGS` in both places it can be set: its environment, and
the GOENV file (`go env -w`), which `go env -json GOFLAGS` reports in the
same `go env` call that finds the build cache. While the environment sets
`GOFLAGS`, go env reports that value instead, and the file's would apply
as soon as you unset it, so the engine reads the file's with a second
`go env -json GOFLAGS`, run with `GOFLAGS` empty. Both places may hold only
these flags:

| Flag | Values |
|---|---|
| `-mod` | `readonly` or `vendor` |
| `-tags` | letters, digits, `_`, `.` and `,` |
| `-trimpath`, `-modcacherw`, `-a` | none, `=true` or `=false` |
| `-buildvcs` | `false` or `auto` (bare `-buildvcs` and `=true` stamp, so they are refused) |
| `-count`, `-p` | a number |
| `-timeout` | a duration such as `10m` or `1h30m` |

Each may be written with `-` or `--`. Anything else blocks with `goflags`
before any Go tool runs: every other test flag (`-run`, `-v`, `-race`, ...),
`-toolexec`, `-vettool`, `-exec`, `-overlay`, `-modfile`, `-ldflags`,
`-gcflags`, `-o`, go env's own `-u`, `-w` and `-changed`, an unknown flag,
a word that does not start with `-`, and any quote. `GOFLAGS` is split as
the go command splits it, at spaces, tabs and line ends only. The finding
names each refused flag (escaped) and where it was set, and when both
places hold one it names both, each with its own fix. A fix is the last
thing in its part of the message, a command a POSIX shell runs as pasted,
which keeps the allowed rest: for the environment `unset GOFLAGS` or
`export GOFLAGS='<kept>'`, for the GOENV file `go env -u GOFLAGS` or
`go env -w GOFLAGS='<kept>'`. The engine always passes `-json` to
`go env`, which makes the go command refuse `-u` and `-w`, so no `GOFLAGS`
can make it change the GOENV file. A `GOFLAGS` that makes `go env` fail is
still named when it is the environment's, with go env's error added;
otherwise go env's error is the `tool-failed` finding. The `deps` gate
still reports `-mod=mod` and `-insecure` as `integrity-weakened`.

### Go settings that choose programs

`go env -w` writes settings to the GOENV file (`go env GOENV`, such as
`~/.config/go/env` on Linux), which outlives the session that wrote it and
applies to every go command, the engine's and yours. Some settings choose a
program the go command runs, or the flags it gives one: `GOROOT` (whose
tools go runs), `CC`, `CXX`, `AR`, `FC`, `GCCGO`, `PKG_CONFIG`,
`GOCACHEPROG`, `GOAUTH`, `CGO_CFLAGS`, `CGO_CPPFLAGS`, `CGO_CXXFLAGS`,
`CGO_FFLAGS` and `CGO_LDFLAGS`, and the `CGO_CFLAGS_ALLOW`,
`CGO_CPPFLAGS_ALLOW`, `CGO_CXXFLAGS_ALLOW`, `CGO_FFLAGS_ALLOW` and
`CGO_LDFLAGS_ALLOW` patterns. Set in the file, `go vet` and `go test` would
run that program with your rights, and anything that could run `go env -w`
as you, an agent under pi for one, could have set it.

So before `go vet` or `go test` runs, the engine blocks with `goenv-file`
when the GOENV file sets any of them to something other than its default.
The message names each, with the file's value and the default, both
escaped, says that no Go tool ran, and ends with one line that removes them
all from the file:

```
go env -u CC GOCACHEPROG
```

When `GOROOT` is among them, the line starts with the default `GOROOT`,
since the go command does not run at all while the file names a `GOROOT`
that does not exist (a default that single quotes cannot hold is asked of
go instead, `GOROOT="$(GOENV=off go env GOROOT)"`):

```
GOROOT='/usr/local/go' go env -u GOROOT CC
```

If you chose these settings, set them in the environment instead: a value
the environment sets is yours, and the engine does not check it.

The engine finds this out with two `go env -json` calls, run with
`GOTOOLCHAIN=local` and each of the settings unset in the environment: one
with `GOENV=off`, which gives the defaults, and one with the file, so a
value that differs comes from the file. They start no program but go:
`go env` works out the cgo settings by running the C compiler, so these
calls name a C compiler that cannot exist (a path below the go command's
own file), and the engine asks for `PKG_CONFIG` and the `CGO_*FLAGS` only
once the other settings are at their defaults and the build cache can be
written. No compiler starts, and on macOS no dialog offers to install the
command line tools. Of the checks before the Go tools, the first that
fails is reported, in this order: `GOFLAGS` (`goflags`), the settings that
name programs
(`goenv-file`), go env's own failure (`tool-failed`), the build cache
(`go-cache`), `PKG_CONFIG` and the `CGO_*FLAGS` (`goenv-file`), then the
trusted `go` (`go-toolchain`, see [Go toolchains](#go-toolchains)). Like
the others they run once per run, only when a Go tool is about to run, and
cannot be disabled.

Not covered: a value set in the environment, which is yours;
`$GOROOT/go.env`, the defaults file of the Go installation, which only
whoever can change the installation can write; and a setting that chooses
a program which a Go release newer than the engine adds: the list is the
one Go 1.26 knows, and grows with the engine.

### Go toolchains

A `go.mod` or `go.work` can ask for a newer Go than the one installed
(`go 1.25`, `toolchain go1.25.3`), and so can `GOTOOLCHAIN`. The go command
then switches toolchains: it runs a `go1.X` it finds on `PATH`, or
downloads `golang.org/toolchain` into the module cache and runs it from
there. Either could be a file agents wrote (a `go1.X` in the repository's
`.venv/bin`, a module cache inside the repository), and a GOENV file can
switch the download's checksum check off. So the engine picks the toolchain
with the trusted `go`, then pins it.

Once per run, at the first `go vet` or `go test`, as the last of the
checks before the Go tools (after those of [Go caches](#go-caches) and of
[Go settings that choose programs](#go-settings-that-choose-programs)), it
checks with the trusted `go` (run with `GOTOOLCHAIN=local`), in this order:

- that the trusted `go` is a Go release, go1.23 or newer: the pick relies
  on how Go 1.23 and later select and verify toolchains, and a development
  build has no release name to compare. A release name may have a suffix
  after `-`, a space or a tab, as a vendor's or a distribution's build
  reports it (`go1.23.4-bigcorp`, `go1.24.1 X:boringcrypto`,
  `go1.23.6 (Red Hat 1.23.6-1.el9_6)`); as the go command does, the engine
  compares only the release before it, here and wherever it compares Go
  versions;
- that `GOMODCACHE`, where a toolchain would be downloaded, is an absolute
  path, and neither lies in nor is reached through a folder agents can
  write: the go command runs a toolchain it finds there by its checksum
  file alone;
- that the GOENV file's `GOTOOLCHAIN` picks no toolchain older than the
  trusted `go`: an older genuine release can lack the fixes of bugs that let
  a repository's code run while go builds it. The same value in the
  environment is your choice and passes.

Then, for each folder `go vet` or `go test` runs in, once per run, it asks
the trusted `go` there `go env -json GOROOT GOVERSION`, which switches as
the go command would, with:

- the `PATH` of a trusted tool, so no `go1.X` from a folder agents can
  write is found;
- `GOTOOLCHAIN` as you set it;
- the checksum check forced on: `GOSUMDB` is `sum.golang.org` unless its
  value already names it (by name, as `sum.golang.google.cn`, or by its
  key); an empty `GOPROXY` is `off`, and a single `file://` `GOPROXY` gets
  `,off` appended, with which the go command checks a toolchain from it;
- `GIT_HTTP_USER_AGENT`, `GOTOOLCHAIN_INTERNAL_SWITCH_VERSION` and
  `GOTOOLCHAIN_INTERNAL_SWITCH_COUNT` removed, which could switch the check
  off or make the go command take itself for a toolchain it switched to.

The answer must be exactly those two values, an absolute, clean `GOROOT`
and a release name, and `<GOROOT>/bin/go` (`bin\go.exe` on Windows) must
pass the test of any trusted tool. `go vet` then runs that go command by
absolute path, with `GOTOOLCHAIN=local`, `GOROOT=<GOROOT>` and the `PATH`
of a trusted tool; `go test` runs it the same way with your `PATH`. Every
other `go env` runs the trusted `go` with `GOTOOLCHAIN=local`, so it starts
and downloads no toolchain. The guard runs no go. A project that relies on
switching keeps working: the toolchain is downloaded once, checked against
sum.golang.org, or taken from a genuine `go1.X` installed outside the
repository. This costs one go process per Go folder and one per run, about
10 ms per Stop hook on one module.

What holds for the whole run, the first four rows below, is reported once
per gate, under `go-toolchain`, however many modules changed, and no Go
tool runs, `gofmt` included; a `go env` that cannot read the GOENV file's
`GOTOOLCHAIN` is `tool-failed`, once per gate as well. What is found for
one folder is `tool-failed`: `go vet: <message>` in `build`,
`tests of <dir>: <message>` in `tests`. Values are quoted, with every
character that is not printable ASCII escaped, and shortened.

| Message says | Why | Fix |
|---|---|---|
| `the go command on PATH is go1.22.5, older than go1.23, the oldest the engine picks Go toolchains with` | The trusted `go` is too old. | Install Go 1.23 or newer outside the repository, in a folder on `PATH`. |
| `the go command on PATH reports GOVERSION "devel ...", which is not a Go release name` | A development build. | Install a Go release, go1.23 or newer. |
| `the module cache, GOMODCACHE, is "<path>" (<where>), and it lies in, or is reached through, a folder agents can write` (or `it is not an absolute path`) | `<where>` is `set in the environment`, `set in the GOENV file (go env -w)`, or `GOPATH's pkg/mod` with `GOPATH` set in the environment, in the GOENV file or at its default, `$HOME/go`. | The message ends with the fix for that place: set `GOMODCACHE` or `GOPATH` to a folder outside the repository, or `go env -u` it. |
| `the GOENV file (go env -w) sets GOTOOLCHAIN to "go1.21.0", which picks go1.21.0, older than the go command on PATH (go1.26.10)` (or `which names a toolchain that is not a Go release`) | The file asks for an older toolchain, or one the engine cannot compare. | `GOTOOLCHAIN=local go env -u GOTOOLCHAIN`: a bare `go env -u GOTOOLCHAIN` would itself switch to the toolchain the file names, and with `GOTOOLCHAIN=local` it works offline. If you chose it, set `GOTOOLCHAIN` in the environment instead. |
| `Go toolchain go1.99.0, which go.mod, at "<file>", asks for, cannot be had verified for "<folder>"` (or `go.work`, or `GOTOOLCHAIN, set in the environment` or `in the GOENV file`) | No verified copy: offline, a proxy that cannot serve it, or no access to sum.golang.org. The go command's own words follow. When your `PATH` has a `go1.99.0` only where agents can write, the message says where it is and why it does not run. | Go online once, so the go command downloads and checks it; or install it outside the repository, in a folder on `PATH`: `go install golang.org/dl/go1.99.0@latest && go1.99.0 download`; or point `GOSUMDB` at a mirror of sum.golang.org: `GOSUMDB="sum.golang.org https://<mirror>"`. With `GOTOOLCHAIN` set to `path` (or `<name>+path`), the go command never downloads, and the message gives the install line only. |
| `the Go toolchain the go command picked for "<folder>", "go1.X", has its GOROOT at "<path>", and the engine does not run its go command` | The picked toolchain lies in, or is reached through, a folder agents can write. | Install that toolchain outside the repository (`go install golang.org/dl/go1.X@latest && go1.X download`), or change what picks it. |
| `the Go toolchain the go command picked for "<folder>" reports GOROOT "<path>", which is not an absolute path` (`holds a control character`, `is not a clean path`), or `reports GOVERSION "<v>", which is not a Go release name` (a suffix after the release passes, as above) | The pick's answer cannot be trusted. | Check `GOROOT`, go.mod's `go` and `toolchain` lines, go.work's and `GOTOOLCHAIN`. |
| `go env, asked which Go toolchain to run in "<folder>": ...` | The pick failed for another reason, or printed something else than the two values. | Fix what go env says. |

Not covered:

- **A module cache outside the repository that agents can write.** The
  engine refuses a `GOMODCACHE` in the folders agents can write (see
  [The programs the engine runs](#the-programs-the-engine-runs)), not one
  elsewhere that a sandbox lets agents write, nor, under pi, your own: a
  toolchain planted there beside a genuine checksum file would run. Keep
  the module cache the hooks use where agents cannot write; Claude Code's
  sandbox keeps the default, under your home, read-only to them.
- **Air-gapped mirrors.** A `file://` `GOPROXY` with `GOSUMDB=off` no longer
  supplies toolchains, since nothing checks them: install the `go1.X` you
  need outside the repository, in a folder on `PATH`, or point `GOSUMDB` at
  a mirror of sum.golang.org.

## `tests`

Changed logic in a **tested layer** (`domain` and `application` under
clean-architecture) is held to its tests. A file is logic when it has at least
one function and is not test code; files that only declare types or
interfaces are exempt. A generated-code marker (see
[Limits](#limits) for each language's) does not exempt a file here, whether it
was there before or added in the change: `tests-missing` and
`uncovered-change` apply to it, and their findings say that the marker does
not exempt files in a tested layer. Generated code in a tested layer is
declared with [`exclude`](configuration.md#generated-code), which no check reads
past, apart from the `//line` directives of a Go file that name a file
beside it (`foreign-coverage`).

Only **runtime code** counts: what is left once comments, whitespace and, in
TypeScript, the syntax the compiler erases are taken away. The erased syntax
is `interface` and `type` declarations, `declare` declarations, type-only
imports and exports (`import type`, `export type`, and an inline `type`
specifier such as `import { type Pair, add }`), type annotations and
overload signatures without a body; the project's own TypeScript compiler
decides, from the code it emits. Code that only looks like a type still
counts: enums (`const enum` and `declare const enum` included), namespaces
with values, class fields that are not `declare` or `abstract`, parameter
properties, decorators and the annotations of what they decorate, value
imports, `import x = require(...)` and `export =`. So do the comments the
toolchain reads: Go's `//go:` directives, `//line`, `// +build`, `//export`,
`//extern` and the cgo preamble; TypeScript's triple-slash directives, JSX
pragmas (`@jsx`, `@jsxFrag`, `@jsxImportSource`, `@jsxRuntime`) and
`//# sourceMappingURL=` and `//# sourceURL=`; Python's encoding
declaration; and a hashbang (`#!/usr/bin/env node`) on the first line of a
TypeScript or Python file, so changing it needs a test change. Its line
still holds no code a test can run, so `uncovered-change` never reports it,
though Node's coverage gives it zero hits. A Python docstring is a string, so it is runtime
code too, and a Python f-string or t-string counts as written, spacing
inside its `{...}` included (`f"{x = }"` prints differently from
`f"{x=}"`).

When the engine cannot tell which code is runtime, it treats all of it as
runtime: for a Python file that declares an encoding other than UTF-8, for
TypeScript or Python content that is not valid UTF-8 or that ends a line
with anything but a line feed (a lone carriage return, U+2028, U+2029), and
whenever the analysis of a version fails.

| Rule | Tier | Fires when | Fix |
|---|---|---|---|
| `tests-missing` | both | Changed logic comes without a change to its tests (in an audit: has no tests). A modified file whose runtime code is unchanged against the base, token for token, needs no test change: a change to comments, whitespace or (TypeScript) erased type syntax alone does not fire. Changing a string, a docstring, an identifier, an operator or Python indentation does. A new file always needs its tests, and so does a modified file whose base version cannot be read or analysed. A test counts when it is, in Go, any `_test.go` file in the same package; in TypeScript, `<name>.test.ts`/`.spec.ts` or `__tests__/<name>.ts` in the component; in Python, `test_<name>.py` or `<name>_test.py` in the component. | Add or update the test. Writing it first is welcome, not required. |
| `tests-failed` | full | A test suite of a touched module or component fails, or does not compile. | Fix the code or the test. |
| `uncovered-change` | full | A changed executable line of logic never runs in any test of its module (any test, not only those of its own package), or no test runs the file at all. Only lines that hold runtime code count: a comment line or an erased declaration that the coverage report gives zero hits (as Node's report does through source maps) is not reported, while a line with both code and a comment is; a change that touches no runtime line is not reported even in a file no test runs. In an audit every line counts. | Add a test that exercises it, or remove the line if no caller can reach it. |
| `line-directive` | both | A changed Go file in a tested layer, test files included, holds a `//line` or `/*line` directive, touched or not. The directive moves the positions the coverage profile reports, so the changed lines below it would never be reported as untested. | Remove it. A generated file that needs it (goyacc output, for one) is declared with [`exclude`](configuration.md#generated-code), or kept outside the tested layers. |
| `foreign-coverage` | full | Another Go file in the same directory as changed logic, whatever it is (an excluded or generated file, a test file, a file no build includes), holds a `//line` or `/*line` directive that names the changed file, such as `//line real.go:5` beside `real.go`. Go's cover counts the code after such a directive as the named file's: it keeps only the base name of the file the directive names and puts it in the directive's own directory. Code that ran there would pass for untested lines of the changed file, so coverage of a file in a tested layer may come only from that file. This holds whatever ran the suite, `go test` or a component's own [recipe](configuration.md#test-recipes) around it. Only the directories of changed logic are read, and only once its suite passed. What `go build` never reads lends nothing: a name starting with `_` or `.`, and a directory, through a symlink too. | Remove the directive, or make it name no file of that directory. |
| `tests-unconfigured` | full | A TypeScript component has no test recipe, so its tests cannot be run. | Add `"test"` to the component (see [Configuration](configuration.md#test-recipes)). |
| `go-cache` | full | The go command cannot write the build cache it would use, so no Go suite ran (see [Go caches](#go-caches)); one finding for all of them. A component's own recipe is the user's command and is not checked. | Run the line the message gives, then run the gate again. |
| `goflags` | full | `GOFLAGS` holds a flag off the allowlist, so no Go suite ran (see [GOFLAGS](#goflags)); one finding for all of them. | Run the line the message gives. |
| `goenv-file` | full | The GOENV file sets a setting that chooses a program the go command runs, so no Go suite ran (see [Go settings that choose programs](#go-settings-that-choose-programs)); one finding for all of them. | Run the `go env -u` line the message gives. |
| `go-toolchain` | full | The engine picks no Go toolchain with the trusted `go` (see [Go toolchains](#go-toolchains)), so no Go suite ran; one finding for all of them. | The message ends with the fix. |
| `tool-failed` | full | A suite could not run at all, a Go suite also when no Go toolchain may run (`tests of <dir>: <why>`, see [Go toolchains](#go-toolchains)); or its coverage profile or test report is not a regular file of at most 256 MiB (see [Test reports](#test-reports)); or the coverage report gives a line that changed logic does not have (see below); or a `.go` file beside changed Go logic cannot be read for its line directives (not a regular file, such as a FIFO, a device, a link to one of them or a dangling symlink, each refused at once without waiting on it, or larger than 64 MiB), so what it lends is unknown. That blocks the changed logic of that directory only. | The message says why. For an unreadable `.go` file: remove it, split it, or give it a name `go build` ignores (one starting with `_`). |

How each language's suite runs:

| Language | Runner | Coverage |
|---|---|---|
| Go | `go test -mod=readonly -json=false -n=false -c=false -list= -count=1 -coverpkg=./... ./...` per touched module whose `go.mod` lies inside its component (code whose module lies above its component runs no suite: `build` blocks it with `go-module-outside-component`), once the build cache is known to be writable (see [Go caches](#go-caches)), with the go command of the toolchain picked for the module (see [Go toolchains](#go-toolchains)). These flags win over `GOFLAGS`, so whatever it says, the tests run and print their results as lines the engine reads (not JSON, and not just the commands, a built binary or a list of tests); the rest of your `GOFLAGS` (build tags, for one), which must be on the [allowlist](#goflags), applies. | the coverage profile |
| Python | `unittest` discovery from the component root (`tests/` when present), through a helper, with the Python first on your `PATH`, an active virtualenv's included | `sys.monitoring` on Python 3.12+, coverage.py below |
| TypeScript, or any component with a `test` recipe | the recipe's command | the lcov report it writes |

When a suite fails, its files' coverage is not reported on top: the failure
already blocks.

### Test reports

Each Go and Python suite writes its coverage profile or test report in a
directory of its own, with a name no one can predict, created for that run
under the first of these the engine can create it in: the plugin's data
directory (`$CLAUDE_PLUGIN_DATA/runs`), which sandboxed agents cannot write,
the user cache directory (`millennium/runs`), which Claude Code's sandbox
makes read-only too, and the temporary directory. The directory is removed
when the suite is done, whether it passed, failed or could not run. The
engine reads the profile or report only when it is a regular file: never
through a link, opened without waiting on a FIFO, checked after opening to
be the file it inspected, and at most 256 MiB; anything else blocks the
suite with `tool-failed`, and the message says what was found (`must be a
regular file, found a named pipe`, `changed while it was being read`, `is
larger than 268435456 bytes`). The engine reads its config and other rule
files the same way. A component's own [recipe](configuration.md#test-recipes)
writes its lcov report where it says.

What remains: a process running as you that can write the base the run
directory is under (under the temporary directory, any agent of the
session; under pi, which has no sandbox, any agent), or Go's own work
directory, where `go test` builds the profile before it writes it, can
forge the coverage the gate reads. The private bases keep sandboxed agents
out; they cannot keep out code running as you outside the sandbox.

The coverage report of changed logic in a tested layer is checked before it
is used, whichever tool wrote it (the Go profile, the Python helper, an
lcov report): a line past the end of the file, as git counts its lines,
blocks that file with `tool-failed`, since the report then describes other
positions than the file's and the lines it should have given go
unreported. The message names the causes that fit the file's language: in
Go, a `//line` directive moves positions so, and so does a stale build of
another version of the file; in TypeScript, a report from another version
of the file or a source map that does not match it; in Python, a report
from another version of the file. Only the files the gate judges are checked: generated code
outside the tested layers or under `exclude` may hold any directive,
goyacc's `//line yaccpar:1` included, unless it names changed logic beside
it (`foreign-coverage`). A Go
profile that names a file outside the module blocks the module's suite
with `tool-failed`, since `go test` was asked to cover the module's own
packages only.

## `deps`

The supply chain of a change. It reads the manifests and lockfiles the change
touches, in any directory, whatever languages the config governs.

| Rule | Tier | Fires when | Fix |
|---|---|---|---|
| `unapproved-dependency` | both | A changed lockfile locks a package version that was not locked before and no approval record covers it. Transitive packages count. | Vet it (the `vet-dependency` skill drafts the record into a proposal) and have the user apply it, see [Approving a dependency](configuration.md#approving-a-dependency). |
| `install-script` | both | A newly locked npm package has an install script (`hasInstallScript` in `package-lock.json`). | Pick another package. With `ignore-scripts` on it will not work; with it off it can run anything at install. |
| `unpinned` | both | A touched `package.json` dependency is not an exact version (`^`, `~`, ranges, tags), or a touched requirements line is not pinned with `==`. Local `file:`, `workspace:` and `link:` specs and `peerDependencies` are allowed. | Pin it. Set `save-exact=true` in `.npmrc`. |
| `unhashed` | both | A touched line of `requirements*.txt` has no `--hash`. (`requirements*.in` is the input to a resolver and needs no hashes.) | Compile it with hashes (`pip-compile --generate-hashes`, `uv pip compile --generate-hashes`) and install with `--require-hashes`. |
| `unpinned-action` | both | A touched `uses:` in `.github/workflows/*.yml` is not pinned to a full 40-character commit SHA. Local `./` actions and `docker://` are skipped. | Pin the SHA, with the tag in a comment: `uses: actions/checkout@<sha> # v4.2.2`. |
| `unpinned-image` | both | A touched `FROM` in a Dockerfile, or `image:` in a compose file, has no `@sha256:` digest. Earlier build stages, `scratch` and `$VARIABLE` images are skipped. | Pin the digest: `FROM node:22@sha256:…`. |
| `npmrc-unsafe` | both | A changed npm project has no `.npmrc` beside its `package.json`, or it does not set `ignore-scripts=true` and `save-exact=true`. | Add them to the project's `.npmrc`. |
| `too-new` | full | A newly locked version was published less than 7 days ago, by the npm registry, the Go module proxy or PyPI. | Wait, or, for a release that fixes a vulnerability, record the advisory as `securityPatch` in its approval. |
| `known-vulnerability` | full | OSV lists an advisory for any package the changed lockfiles lock, new or not. | Upgrade to a fixed version. |
| `integrity-weakened` | full | A changed Go module's `go env` turns off checksum verification: `GOSUMDB=off`, `GONOSUMCHECK`, `GONOSUMDB=*`, `GOINSECURE`, or `GOFLAGS` with `-insecure` or `-mod=mod`. | Unset it. |
| `signatures-failed` | full | `npm audit signatures` fails for a changed npm project with packages installed. With nothing installed there is nothing to verify; `npm ci` checks the lockfile's integrity hashes when it installs. | Reinstall from the lockfile with `npm ci`; find the package that fails. |

These block because the check could not run, and cannot be disabled:

| Rule | Fires when |
|---|---|
| `manifest-unreadable` | A changed manifest cannot be parsed, or `package-lock.json` is lockfile version 1 (regenerate it with npm 7 or newer). |
| `invalid-approval` | An approval record cannot be read, is invalid, or its file name does not match what it approves. |
| `registry-failed` | A registry, OSV, or `go env` could not answer. A supply-chain check never passes because the network was down. |

What counts as a lockfile: `package-lock.json` (v2 and v3), `go.sum` (the
modules with a code hash; `/go.mod`-only lines are module-graph metadata and
never build), and `requirements*.txt`. `pnpm-lock.yaml`, `yarn.lock`,
`uv.lock`, `poetry.lock` and `Pipfile.lock` are not read yet; a project that
uses them gets the pinning checks but not the approvals.

## Reading the repository with git

Every command reads the repository through git: the files of a change, the
lines it changed, files as they were at the base. The hooks run outside the
agents' sandbox, on a repository the agents edit, and a repository's config
can name programs git runs for whoever calls it. So the engine's git calls
are hardened, and a repository they cannot read safely blocks with the
reason rather than being checked half-way.

- **One look at where the repository is.** The engine finds the git
  directory, the common directory its worktrees share and the working tree
  once, and every later git call names them. Rewriting a worktree's `.git`
  file or its `commondir` file while the engine runs does not point git at
  another repository or its config.
- **Filters are switched off.** A diff against the working tree reads a
  file through the clean or process filter `.gitattributes` gives it, and
  git runs the program the config names for it. For its two diffs against
  the working tree, the engine gives every filter driver in git's config an
  empty `clean`, `smudge` and `process` command and `required = false`, so
  no filter program runs; its other git calls read only committed objects,
  the index and the worktree list, which run no filter. Repositories
  that use filters (git-lfs, nbstripout, git-crypt) still work, but a file
  stored through a filter is compared as it is on disk whenever git has to
  read it (it was edited, or only touched): it may then show as changed,
  with every line new. That is noise, never a missed change. A `git status`
  of your own, with your filters, settles a file that was only touched;
  exclude the paths of filtered files in the config if they are not code.
- **Nested repositories are not entered.** Changes inside a submodule's or
  nested repository's working tree are not part of the change (git would
  have to run `git status` in it, with that repository's own config). See
  [Nested repositories and gitlinks](#nested-repositories-and-gitlinks)
  for what the gates do with them.
- **Every output is bounded.** What git prints is read up to a limit per
  command: 1 MiB for one-line answers (versions, object names, sizes),
  1 GiB for listings and diffs (`ls-files`, `diff --raw`, `ls-tree`), and
  the source-file limit for a file read from history. No real repository
  comes near them; past one, the command blocks naming the git command and
  the limit, and none of the output is read. Git's own error output is kept
  up to 64 KiB.
- **Nothing is fetched.** A partial clone fetches missing objects from its
  remote on demand, which runs the programs the remote's config names
  (`remote.<name>.uploadpack`, `core.sshCommand`, credential helpers), and
  the repository's config decides what makes a remote a promisor. Every git
  call of the engine runs with `GIT_ALLOW_PROTOCOL=%`, which allows no
  transport the repository can reach whatever the config's
  `protocol.*.allow` say, and with `GIT_NO_LAZY_FETCH=1`: reading an object
  the clone lacks is an error, on every git version. The allowlist cannot
  be empty: git reads an empty value as the list of one empty name, which
  allows a remote helper named `` (an empty `remote.<name>.vcs`, or a
  `::x` URL), and git runs that helper as `git remote-`, which a
  repository alias `alias.remote-` answers. Any word would name a helper
  the same way (`remote.<name>.vcs=none` and `alias.remote-none`). No
  helper git ships is named `%`, and before git 2.54 no alias can be named
  `remote-%`: git refuses the key `alias.remote-%`. Git 2.54 added aliases
  written as sections, `[alias "remote-%"]` with `command = ...`, which
  can, so every call also passes `-c alias.remote-%.command=`: config on
  the command line wins over the repository's, and git refuses to run an
  empty alias. Below git 2.45, which ignores `GIT_NO_LAZY_FETCH`, the
  allowlist and that override are the only barrier. Run `git fetch`
  yourself, or check out the files, first.
- **No bare repository is discovered.** A directory laid out as a bare
  repository is not taken for one, so an agent cannot make one inside the
  project whose config names another working tree. A linked worktree, whose
  git directory is inside `.git`, is fine. This needs git 2.38 or later;
  every older git ignores the setting, below 2.31 too (see
  [What every setup needs](install.md#what-every-setup-needs)).
- **A repository that is not opted in is left alone.** Whether a
  repository is opted in is told from its config file and from git calls
  that read only committed objects, which work on any git and with any git
  config. So none of the blocks below reach a repository without a
  millennium config: an old git, or filter settings the engine cannot
  switch off, block only where the engine checks something.
- **Marks and replacements block, and the engine's own reads are pinned.**
  `git replace`, which the guard allows, rewrites what a base, tree or blob
  resolves to, and `git update-index --assume-unchanged` and
  `--skip-worktree` mark a tracked file so git ignores its changes in
  every diff and `git add` skips it. Every git call refuses replacements
  (`GIT_NO_REPLACE_OBJECTS=1` and `-c core.useReplaceRefs=false`; git 2.31
  reads the config setting after the variable, so both are set), and every
  call after the engine finds the repository names the worktree's own
  index, so an inherited `GIT_INDEX_FILE` — a git hook sets one — points
  git at no other index. The index's marks are listed once per change set
(`git ls-files -v -z`) and block `gate`, the Stop hooks and `scope`; the
changed-lines diff runs with `--text`, so a `-diff` attribute leaves it the
same lines. A repository that is not opted in is never refused for either:
its marks are never read.

**One known gap.** The engine lists the filter drivers once per run, and
git reads its config again on every later call. When the repository's
config sets `extensions.worktreeConfig` (`git sparse-checkout` sets it),
git also reads a linked worktree's own config,
`.git/worktrees/<name>/config.worktree`, and Claude Code's sandbox lets the
agent working in that worktree write it. A process the agent left running
in the background can add a filter driver of a new name there after the
engine listed the drivers and before it diffs; if `.gitattributes` assigns
that driver to a file git reads from the working tree (edited, or only
touched), git runs its program, outside the sandbox. The guard denies
writing that file by name, but a shell command that builds the path when it
runs gets past it (see [Hooks](hooks.md#what-the-hooks-cannot-do)). In
Claude Code the gap needs all of these: the setting, a linked worktree, and
a background process timed between two of the engine's git calls. pi has no
sandbox, so there the same race works on any config file git reads,
`.git/config` included, without the setting. A planned change closes it,
and the whole class of filter programs, by construction: the engine will
read working-tree files itself, and git will read only committed objects.

What blocks, and what to do:

| Message says | Why | Fix |
|---|---|---|
| `git, which the engine needs to find the repository, cannot be run` | No `git` on `PATH`, or only one in a folder agents can write, such as the repository's `.venv/bin` (see [The programs the engine runs](#the-programs-the-engine-runs)). Every hook blocks, in any repository with a `.git` entry at or above the working directory. | Install git outside the repository, in a folder on `PATH`. |
| `this repository is opted in, but cannot be checked here: git X is too old` | Git older than 2.31 cannot take the config that switches filters off. Only an opted-in repository is refused. | Update git (see [Install](install.md#what-every-setup-needs)). |
| `cannot read git's version`, `ask git for its version` | `git version` printed something the engine does not recognise, or failed. Only an opted-in repository is refused; a `git version` that did not finish, or that a signal ended, blocks every repository, as any git call that does not finish does (see [Programs that do not finish](#programs-that-do-not-finish)). | Check which `git` is first on `PATH`. |
| `git's config sets "filter.x", which names no filter driver` | A filter setting without a driver name (`[filter] clean = ...`) cannot be told apart from a config the engine misread. Git ignores it. | Remove it from the config. |
| `git's config defines N filter drivers, more than the 100 the engine neutralises` | Each driver adds four settings to the environment of each diff. | Remove the drivers the repository does not use. |
| `git's config sets "filter.x"..., whose filter driver's name is N bytes long, more than the 1024` | A driver's name goes into four environment variables, and systems limit their size. | Remove the driver, or give it a shorter name. |
| `the N filter drivers git's config defines need N bytes of overrides` | Together the drivers' settings would take more than 64 KiB of the environment, near what some systems allow with the rest of it. | Remove the drivers the repository does not use, or shorten their names. |
| `list the filter drivers in git's config` | `git config` failed, for example on a config file it cannot parse. | Fix what git reports after it. |
| `GIT_CONFIG_COUNT is "x", which is not a count` | The environment holds a `GIT_CONFIG_COUNT` the engine cannot number its own settings after. | Fix or unset it. |
| `cannot use bare repository` | The directory is a bare repository, or inside one. | Run the engine in a working tree. |
| `this repository is opted in, but cannot be checked here: git does not take this repository from where the engine found it ... git takes the working tree from "X", not "Y"` | `core.worktree`, in the repository's config or, with `extensions.worktreeConfig`, in `config.worktree`, points git at another folder, so git would check another tree than the one being changed, such as a clean copy. The engine always checks the folder whose `.git` it found itself, and never runs git in the folder `core.worktree` names. Only an opted-in repository is refused, judged from the config committed at `HEAD` or the local config, never the working tree. | `git config --unset core.worktree`, and `git config --worktree --unset core.worktree`. While `core.worktree` names a folder that is missing, git refuses every command, `git config` included: then delete the `worktree` line of the file the message names by hand. |
| `GIT_DIR=... set in the environment the engine was started with` (or `GIT_WORK_TREE`) | Git takes the repository from the environment, not from the folder's `.git`, whatever it names. Only an opted-in repository is refused. When git fails with them set (`GIT_DIR` naming a bare repository: "must be run in a work tree"), an opted-in repository gets this message too, followed by what git said. | Start Claude Code or pi from a shell where neither is set: `env -u GIT_DIR -u GIT_WORK_TREE claude`, not from a git hook or a tool that sets them. |
| `git says "X" is in no repository, but the engine found the .git of "Y", whose working tree holds .millennium/config.json` | `GIT_DIR`, `GIT_CEILING_DIRECTORIES` or a mount boundary hides an opted-in repository from git, so the hooks would pass it unchecked. Without the config file there, git's answer stands: outside any repository. | Unset them (`env -u GIT_DIR -u GIT_CEILING_DIRECTORIES claude`), or set `GIT_DISCOVERY_ACROSS_FILESYSTEM=1` across a mount. |
| `CLAUDE_PROJECT_DIR is "X", which is not an absolute path` (or `has a .. part`, `is not a directory but ...`, `cannot be looked at`) | Every hook checks the session's project, the repository `CLAUDE_PROJECT_DIR` lies in (see [Which repositories the hooks check](hooks.md#which-repositories-the-hooks-check)), and a value that names no folder leaves the project unknown. Every hook blocks; a Stop blocked so counts toward the 3 like any other. | Start the session again from the project's folder without setting the variable yourself, or leave it empty: Claude Code sets it. |
| ``the project's `.git` is missing or moved: "X" holds .millennium/config.json but no `.git` `` | A folder from the session's folder (`CLAUDE_PROJECT_DIR`, or the hook's working directory when the variable is not set, as under pi) up to the root holds the config but no `.git`, as when the project's `.git` was renamed: the project is opted in but cannot be checked, and the hooks would otherwise check another repository or none. The walk goes past every `.git` on the way, so a repository made below the moved one changes nothing. Every hook blocks. | Only you can fix it: put the `.git` back. Agents must not touch it. |
| `this Stop could not be counted, so it is blocked and cannot be let go after 3 attempts: ...` | The Stop could not be counted (see [Hooks](hooks.md#what-each-hook-does)): the counter's store failed (the state folder cannot be written, or a counter file is not a regular file), or the hook's budget ran out before the Stop was counted or while its count was being written. Only a Stop that checked an opted-in repository, or one that could not be checked, is blocked; such a Stop is not counted, so it does not escalate. | When the store failed, the message names the state folder (`MILLENNIUM_STATE_DIR`, else the plugin's data directory): make it writable by you, and remove a counter file there that is not a regular file; only you can do this. When the budget ran out before the Stop was counted, the message says so: stopping again retries, and nothing needs fixing. When its count was still being written at the budget, the counter's write in the state folder had run for minutes, so the file system there may be hung (a stuck network or Windows drive, a full or failing disk): the message names the folder (`MILLENNIUM_STATE_DIR`, else the one in the plugin's data directory, `CLAUDE_PLUGIN_DATA`) and says only you can fix it; stopping again would hang the same way. Make that folder's file system respond again, or set `MILLENNIUM_STATE_DIR` to a folder on another one. |
| `the engine failed while it checked this Stop (an engine bug; please report it): ...` | The engine panicked somewhere on a Stop's way, from finding the session to answering. The Stop is blocked and counted like any that could not be checked, so it escalates after 3. | Report it, with the message. |
| `git does not take this repository from where the engine found it: git's git directory "X" and common directory "Y" are not ...` | `GIT_COMMON_DIR` in the environment, or a `.git` file or `commondir` changed while the engine read it. Only an opted-in repository is refused. | Unset `GIT_COMMON_DIR`; otherwise run the hook again. |
| `git reported "a\\b", whose name holds a backslash` | A changed, untracked or listed file's name holds a backslash. A backslash separates paths on Windows, where the same name leads elsewhere, so the engine accepts none in a name. | Rename the file. |
| `git reported a path outside the repository` | Git listed a path the engine cannot place inside the repository (absolute, or with an empty, `.` or `..` part), so it blocks rather than guess where the file is. | Check for a symbolic link on the way to the file, or a path git was given from outside the repository. |
| `tracked files marked to hide their changes from the diff` | A tracked file is marked `assume-unchanged`, `skip-worktree`, or both: git ignores its changes in every diff, so the gates would check none of them while the index keeps the file and every commit keeps it. The mark may be yours. `gate` and the Stop hooks let the config's excludes through; `scope` refuses every marked file. With sparse checkout on, a marked file that is gone from disk is not reported, unless it carries both marks: the assume-unchanged mark hides whatever stands at the path (see the limits below). | If the mark is not yours, ask before clearing it, and do not commit that file; put the file's name where `<file>` is and run the command for the mark it carries, and both when a file carries two, since clearing one may leave the other blocking. If it is yours, exclude the path in the config for the gates; `scope` refuses every marked file, so clear it for `scope`. |

**Known limits.** A base given by name (`gate --base main`) is resolved by
git at run time, and a tag or branch moved to another commit redirects it;
a full commit id cannot be. With sparse checkout on, a marked file that was
deleted is not reported: the index still holds it, so a commit keeps it
(user decision D2) — except a file marked both `skip-worktree` and
`assume-unchanged`, which is always reported, since the assume-unchanged
mark hides whatever stands at the path. `core.ignoreStat` makes git itself
set the assume-unchanged mark on files it has updated identically, and set
it again later, so a repository with that setting blocks until the setting
is cleared or the marked paths are excluded.

### Nested repositories and gitlinks

Two kinds of directory hold no file of the repository for a gate to read,
and `gate` and `audit` leave them out and name each on every report, text
(`left out: "<path>", <why>`, the path quoted so a name holding a newline
or an escape sequence prints escaped) and JSON (`leftOut`, see
[the CLI](cli.md#json-reports)):

- **An untracked nested repository**: a directory, not ignored, that holds
  a repository of its own (a `.git` directory, or a `.git` file pointing
  at one), such as a clone of another project dropped into the working
  tree. Git lists it as the directory with a trailing `/` and none of its
  files. The engine looks at the directory and its `.git` without
  following a link and opens neither; it runs no git in the nested
  repository, so nothing of it is read or run. Anything else git lists
  with a trailing `/` blocks: a symbolic link, a `.git` that is a link, a
  named pipe or anything but a directory or a regular file, or a directory
  without `.git`; the message says to remove it or add its line to the
  `.gitignore` at the repository's root (see below).
- **A gitlink**: a submodule's entry, the commit of another repository
  that the index records. `gate` sees one the change moves or adds, when
  git gives its new side the gitlink mode (160000) and it is a directory on
  disk; `audit` sees every gitlink in the index. The commits it points at
  are not checked (a dependency check of their code is a known gap). A
  gitlink replaced by a file, or anything else in its place, is checked
  like any changed file.

Either is left out only when it lies outside every component. Inside a
component's directory, at its root, or holding one, every Go module and
TypeScript project the gates build there would read its files while no
gate checks them, so the run blocks with `another repository where a
component's files are`, naming each, its kind and its component, with the
way out: move a nested repository out of the component, or add the line
the message prints between backticks to the `.gitignore` at the
repository's root; move a submodule out of the component (`git mv`), or
remove it (`git rm`). A `git add` of a nested repository makes it a gitlink
at the same place, which blocks the same way. `audit --path` sees the nested
repositories and gitlinks inside the path, and the one that holds it, if
any: an audit of a path inside a nested repository names it, or blocks
when a component overlaps it, rather than passing having read nothing.

The `.gitignore` line ignores that directory and nothing else: it is
`/<dir>/`, anchored at the root so a directory of the same name deeper down
stays listed, with each `\`, `[`, `]`, `*` and `?` in the name escaped by a
backslash, so that `scripts/[x]` gives `/scripts/\[x\]/` rather than a
pattern matching `scripts/x`. A name that is not printable text (a newline,
an escape sequence) or holds a backtick gets no line, since printing it
could forge report lines and a newline cannot stand in a `.gitignore`
pattern: move that repository.

## Gate failures

| Rule | Fires when |
|---|---|
| `gate-failed` | A gate itself errored or crashed. The change is blocked rather than passed; the message says why. Report it as a bug. |

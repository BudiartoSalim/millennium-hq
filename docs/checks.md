# Checks

Every finding blocks. A finding is printed as `[gate/rule] file:line: message`.
This page lists each rule, what it enforces, and how to fix it.

**What runs today:** the `toolchain`, `structure`, `shell`, `hygiene`, `build`,
`tests` and `deps` gates, for Go, TypeScript, Python and shell.

**Tiers.** The **fast** tier is what hooks run on every agent turn; the
**full** tier is the default for `gate` and `audit`. They differ in two
places: the fast tier checks that changed logic comes with changed tests, and
the full tier also runs the test suites and measures coverage; and the
supply-chain checks that need the network (release age, vulnerabilities,
registry signatures) run in the full tier only.

How each language is read:

| Language | Parser | Needs |
|---|---|---|
| Go | The Go standard library, inside the engine | Nothing extra |
| TypeScript | The project's own `typescript` package, through a small helper run with `node` | The project's dependencies installed (`npm ci`) and TypeScript 6 or older: TypeScript 7 no longer ships the compiler API the helper uses, and blocks with a message saying so |
| Python | Python's `ast` module, through a small helper | Python 3.10 or newer |
| Shell | Line by line, for comments and risky constructs; `bash -n` and shellcheck in the `shell` gate | `bash`, and `shellcheck` unless `"shell": {"lint": "off"}` |

Shell scripts are `.sh` and `.bash` files, and extensionless files whose
shebang names `sh`, `bash`, `dash` or `ksh` (such as `bin/deploy`). Function
length, nesting and complexity need a full shell grammar, so they do not apply
to shell yet; the maintainability reviewer covers them.

The helpers ship inside the engine. They read nothing but the file they are
given and the project's own `typescript`; Python runs isolated (`-I`), so
modules in the repository or on `PYTHONPATH` cannot run in their place.

## `toolchain`

| Rule | Fires when | Fix |
|---|---|---|
| `tool-missing` | A tool the configured checks need cannot be found on `PATH`. | Install it. The message says which tool and why it is needed. |

Required tools per language: Go needs `go` and `gofmt`; TypeScript needs
`node`; Python needs `python3`, `python` or `py`; `"python": {"typeCheck":
"mypy"}` adds `mypy`; shell needs `bash`, plus `shellcheck` unless
`"shell": {"lint": "off"}`. A missing tool always blocks: a check that cannot run
never counts as a pass.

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
| `analysis-failed` | A file cannot be read or parsed: a syntax error, a symlink, a file larger than 4 MiB, a Go file without `go.mod` in its folder or any folder above it in the repository, a TypeScript project whose dependencies are not installed or whose TypeScript is 7 or newer, Python older than 3.10. | Fix the cause the message names. Exclude generated or vendored files in the config. |
| `component-ambiguous` | Two components match a file equally. | Make one component's pattern more specific. |
| `analysis-unavailable` | A component lists a language whose code checks this engine version does not have. | None: the code cannot pass until an analyzer for it ships. |
| `convention-unavailable` | A component's convention has no pack (only possible when the config was not loaded through the engine), or its pack governs the component's language but has no layer paths for it. | Add the language's paths to the pack, or remove the language from the pack's `languages`. |

TypeScript is read with the project's own `typescript` package, which the
engine loads only from a `node_modules` folder inside the repository: it
looks for `node_modules/typescript` in the folder of the file's nearest
`package.json` and in each folder above it up to the repository root, and
nowhere else. A `node_modules` folder above the repository, `NODE_PATH` and
Node's global folders (`~/.node_modules`, `~/.node_libraries`,
`<prefix>/lib/node`) are never searched: the engine runs from hooks, and a
`typescript` anyone could put there would run with your rights. A
`node_modules` inside the repository that links elsewhere (pnpm's layout)
counts, since where it stands is judged before the link is followed. When
none is found, `analysis-failed` says `the typescript package cannot be
loaded for <file>`, lists each folder it searched, and asks you to install
the project's dependencies (`npm ci`) inside the repository.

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
| `type-error` | The project's own `tsc --noEmit` reports an error in a touched TypeScript project, or mypy (when `"python": {"typeCheck": "mypy"}`) reports one in the changed Python files. | Fix the type error. |
| `tsconfig-weakened` | The effective tsconfig, with `extends` resolved by `tsc --showConfig`, does not set `"strict": true`, or switches an option of the strict family (`strictNullChecks`, `noImplicitAny`, ...) back off. | Restore strict mode. |
| `tsconfig-missing` | A TypeScript file has no `tsconfig.json` at or above it inside its component. | Add one. |
| `go-module-outside-component` | A changed Go file has no `go.mod` that is a regular file at or above it inside its component, but one above the component in the repository (component `svc/pkg`, `go.mod` in `svc`). The gates build and test only modules inside a component, so neither `go vet` nor `go test` would run on it. A `go.mod` that is not a regular file, such as a link, does not count, and the other gates report it too. One finding per file. A Go file with no `go.mod` anywhere is `structure`'s `analysis-failed` instead. | Make the component's path the module's folder or one above it (`svc`), or give the component its own `go.mod` as a regular file. |
| `tool-failed` | A tool could not run or failed without output the engine can read. | The message carries the tool's own output. |
| `go-cache` | The go command cannot write the build cache it would use, so no Go tool ran (see [Go caches](#go-caches)). | Run the line the message gives, then run the gate again. |
| `goflags` | `GOFLAGS` holds a flag off the allowlist, so no Go tool ran (see [GOFLAGS](#goflags)). | Run the line the message gives: it keeps the allowed flags and drops the rest. |

TypeScript is checked with the project's own compiler from its `node_modules`,
or a parent's in a workspace that hoists it (the code checks load its
`typescript` package only from inside the repository: see
[`structure`](#problems-that-block-because-a-check-cannot-run)). `go vet` runs as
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
the `tests` gate), the engine checks `GOFLAGS` (see [GOFLAGS](#goflags)),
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
and go env's error, and when that error says a directory cannot be written
(a toolchain go.mod asks for is downloaded into the module cache), it gives
the same line. When a Go tool fails and its output names the module cache,
`GOPATH` or the build cache as unwritable (permission denied, a read-only
file system, an operation not permitted, access denied), as when a module
or a toolchain must be downloaded, the finding names that cache and gives
the same line. For `go test`, the lines that say why a package's setup
failed (`a/a.go:3:8: mkdir …/pkg/mod/cache: permission denied` before
`FAIL … [setup failed]`) stay in the finding, at most five per package.

The engine never sets, overrides or appends a Go variable: every Go tool
runs with exactly the environment you gave the engine.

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
| `tool-failed` | full | A suite could not run at all; or its coverage profile or test report is not a regular file of at most 256 MiB (see [Test reports](#test-reports)); or the coverage report gives a line that changed logic does not have (see below); or a `.go` file beside changed Go logic cannot be read for its line directives (not a regular file, such as a FIFO or a dangling symlink, or larger than 64 MiB), so what it lends is unknown. That blocks the changed logic of that directory only. | The message says why. For an unreadable `.go` file: remove it, split it, or give it a name `go build` ignores (one starting with `_`). |

How each language's suite runs:

| Language | Runner | Coverage |
|---|---|---|
| Go | `go test -mod=readonly -json=false -n=false -c=false -list= -count=1 -coverpkg=./... ./...` per touched module whose `go.mod` lies inside its component (code whose module lies above its component runs no suite: `build` blocks it with `go-module-outside-component`), once the build cache is known to be writable (see [Go caches](#go-caches)). These flags win over `GOFLAGS`, so whatever it says, the tests run and print their results as lines the engine reads (not JSON, and not just the commands, a built binary or a list of tests); the rest of your `GOFLAGS` (build tags, for one), which must be on the [allowlist](#goflags), applies. | the coverage profile |
| Python | `unittest` discovery from the component root (`tests/` when present), through a helper | `sys.monitoring` on Python 3.12+, coverage.py below |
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
| `this repository is opted in, but cannot be checked here: git X is too old` | Git older than 2.31 cannot take the config that switches filters off. Only an opted-in repository is refused. | Update git (see [Install](install.md#what-every-setup-needs)). |
| `cannot read git's version`, `ask git for its version` | `git version` printed something the engine does not recognise, or failed. Only an opted-in repository is refused. | Check which `git` is first on `PATH`. |
| `git's config sets "filter.x", which names no filter driver` | A filter setting without a driver name (`[filter] clean = ...`) cannot be told apart from a config the engine misread. Git ignores it. | Remove it from the config. |
| `git's config defines N filter drivers, more than the 100 the engine neutralises` | Each driver adds four settings to the environment of each diff. | Remove the drivers the repository does not use. |
| `git's config sets "filter.x"..., whose filter driver's name is N bytes long, more than the 1024` | A driver's name goes into four environment variables, and systems limit their size. | Remove the driver, or give it a shorter name. |
| `the N filter drivers git's config defines need N bytes of overrides` | Together the drivers' settings would take more than 64 KiB of the environment, near what some systems allow with the rest of it. | Remove the drivers the repository does not use, or shorten their names. |
| `list the filter drivers in git's config` | `git config` failed, for example on a config file it cannot parse. | Fix what git reports after it. |
| `GIT_CONFIG_COUNT is "x", which is not a count` | The environment holds a `GIT_CONFIG_COUNT` the engine cannot number its own settings after. | Fix or unset it. |
| `cannot use bare repository` | The directory is a bare repository, or inside one. | Run the engine in a working tree. |
| `git reported "a\\b", whose name holds a backslash` | A changed, untracked or listed file's name holds a backslash. A backslash separates paths on Windows, where the same name leads elsewhere, so the engine accepts none in a name. | Rename the file. |
| `git reported a path outside the repository` | Git listed a path the engine cannot place inside the repository (absolute, or with an empty, `.` or `..` part), so it blocks rather than guess where the file is. | Check for a symbolic link on the way to the file, or a path git was given from outside the repository. |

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

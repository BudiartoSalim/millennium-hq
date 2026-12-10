package domain

import (
	"slices"
	"strings"
)

// The shell guard reads git commands that write git's config or hooks
// without naming them (R2-SEC-4, P1-3): `git config core.hooksPath x`
// writes .git/config as surely as `echo x > .git/config` does. A git
// command passes only in a form provably read the same by git: an
// allowlist of reading forms for `git config` and `git remote`, and a list
// of the other commands that write config or hooks, each read where any
// `git` stands among a simple command's words, as gitReplaces reads them.

// gitWrite is what a shell command writes of git's own files without
// naming them: the protected path, "" for nothing, and how, for the
// refusal.
type gitWrite struct {
	protected, how string
}

const (
	gitConfigPath = ".git/config"
	gitHooksPath  = ".git/hooks"
)

// gitBuiltins are git commands built into git from 2.31, the oldest git the
// engine supports, to today: an alias never replaces one, so config
// injected into the command (`git -c alias.status=config status`) cannot
// make it `git config`. A command not listed, a newer built-in included,
// may be an alias or a program found through an injected exec path. Names
// compare as git compares them, with case.
var gitBuiltins = []string{
	"add", "am", "annotate", "apply", "archive", "blame", "branch", "bundle", "cat-file", "check-attr",
	"check-ignore", "checkout", "cherry", "cherry-pick", "clean", "clone", "commit", "commit-tree", "config",
	"count-objects", "describe", "diff", "diff-files", "diff-index", "diff-tree", "fetch", "for-each-ref",
	"format-patch", "fsck", "gc", "grep", "hash-object", "help", "init", "log", "ls-files", "ls-remote",
	"ls-tree", "maintenance", "merge", "merge-base", "mv", "notes", "pull", "push", "range-diff", "read-tree",
	"rebase", "reflog", "remote", "repack", "replace", "reset", "restore", "rev-list", "rev-parse", "revert",
	"rm", "shortlog", "show", "show-ref", "sparse-checkout", "stash", "status", "switch", "symbolic-ref",
	"tag", "update-index", "update-ref", "var", "version", "worktree", "write-tree",
}

// argumentAppenders run their command with more arguments than the shell
// command shows (`xargs git config` takes a value from its input).
var argumentAppenders = []string{"xargs", "parallel"}

// gitInvocation is one git command among a simple command's words: its
// command, as written, and the words after it.
type gitInvocation struct {
	command string
	args    []string
	// injected: git's own options inject config (-c, --config-env) or an
	// exec path (--exec-path), so a command that is not built in may be
	// an alias or a program of the caller's choosing.
	injected bool
	// rearranged: the shell or another program may give it other words
	// than the command shows: the simple command holds a glob, or a
	// command before it appends arguments (`xargs git config`).
	rearranged bool
	// dashed: it is a dashed form (`git-config`), which runs that command
	// itself and reads no alias.
	dashed bool
}

// computed reports whether a word after its command may only be known
// when the command runs (see isComputedWord), or other words given.
func (g gitInvocation) computed() bool {
	return g.rearranged || slices.ContainsFunc(g.args, isComputedWord)
}

// mayBeAlias reports whether git may run the command as an alias, or as a
// program found in its exec path: it is not one of gitBuiltins.
func (g gitInvocation) mayBeAlias() bool {
	return !g.dashed && g.command != "" && !slices.Contains(gitBuiltins, g.command)
}

// matchGit is what the git commands among a simple command's words write
// of git's config or hooks (see gitInvocations), and the facts the whole
// command's environment decides on (see gitEnvWrite).
func matchGit(c shellCommand) shellMatch {
	var m shellMatch
	for _, git := range gitInvocations(c) {
		if m.git.protected == "" {
			m.git = git.writes()
		}
		lowered := strings.ToLower(git.command)
		m.gitUnlisted = m.gitUnlisted || git.mayBeAlias()
		m.gitInit = m.gitInit || lowered == "init" || lowered == "clone"
	}
	return m
}

// gitInvocations are the git commands among a simple command's words:
// after each word that names git (`/usr/bin/git`, `GIT.EXE`), past git's
// own options, and each dashed form (`git-config`), which git keeps in its
// exec path. Every `git` among the words is read so, as in gitReplaces.
func gitInvocations(c shellCommand) []gitInvocation {
	var found []gitInvocation
	appended := false
	for i, word := range c.words {
		name := commandName(word)
		appended = appended || slices.Contains(argumentAppenders, name)
		git, ok := gitInvocationAt(name, c.words[i+1:])
		if !ok {
			continue
		}
		git.rearranged = appended || c.globbed
		found = append(found, git)
	}
	return found
}

// gitInvocationAt is the git command a word named name starts, with args
// the words after it, if it names git or a dashed git command.
func gitInvocationAt(name string, args []string) (gitInvocation, bool) {
	if dashed, ok := strings.CutPrefix(name, "git-"); ok {
		return gitInvocation{command: dashed, args: args, dashed: true}, true
	}
	if name != "git" {
		return gitInvocation{}, false
	}
	i, injected := gitSubcommand(args)
	git := gitInvocation{injected: injected}
	if i < len(args) {
		git.command, git.args = args[i], args[i+1:]
	}
	return git, true
}

// isComputedWord reports whether the shell computes a word when it runs:
// it holds an expansion or a command substitution.
func isComputedWord(word string) bool {
	return strings.ContainsAny(word, "$`")
}

// writes is what a git command writes of git's config or hooks. Its
// command compares without regard to case where that only denies more
// (`git CONFIG`, `GIT-CONFIG.EXE`).
func (g gitInvocation) writes() gitWrite {
	if g.command == "" {
		if g.rearranged {
			return gitWrite{gitConfigPath, "a git command only known when the command runs"}
		}
		return gitWrite{}
	}
	if isComputedWord(g.command) {
		return gitWrite{gitConfigPath, "a git command only known when the command runs"}
	}
	if write, ok := g.knownWrites(); ok {
		return write
	}
	if g.injected && g.mayBeAlias() {
		return gitWrite{gitConfigPath, "config or an exec path injected into a git command that is not built in, which an alias or a program can make `git config`"}
	}
	return gitWrite{}
}

// knownWrites is what a git command that may write config or hooks
// writes, and whether it is one of them.
func (g gitInvocation) knownWrites() (gitWrite, bool) {
	switch strings.ToLower(g.command) {
	case "config":
		return writeUnless(g.computed() || !readsConfig(g.args), gitConfigPath, "`git config` in a form that is not provably a read"), true
	case "remote":
		return writeUnless(g.computed() || !readsRemotes(g.args), gitConfigPath, "`git remote` other than bare, `-v`, `show` or `get-url`"), true
	case "init", "clone":
		return g.repositoryWrites(), true
	case "sparse-checkout":
		return writeUnless(g.computed() || !firstArgIn(g.args, "list", "check-rules", "reapply"), gitConfigPath, "`git sparse-checkout` other than `list`, `check-rules` or `reapply`"), true
	case "maintenance":
		return writeUnless(g.computed() || !firstArgIn(g.args, "run"), gitConfigPath, "`git maintenance` other than `run`"), true
	}
	return gitWrite{}, false
}

// repositoryWrites is what `git init` or `git clone` writes of the
// repository it makes: hooks from a template (`--template`, or
// init.templateDir in injected config), or config (clone's `-c`). Only
// the words before a `--` can be options, so a directory computed when the
// command runs (`git init -- "$TMPDIR/x"`) passes there.
func (g gitInvocation) repositoryWrites() gitWrite {
	options := g.args
	if i := slices.Index(options, "--"); i >= 0 {
		options = options[:i]
	}
	switch {
	case g.injected || slices.ContainsFunc(options, isTemplateOption):
		return gitWrite{gitHooksPath, "`git init` or `git clone` with a template or injected config, from which git copies hooks"}
	case g.rearranged || slices.ContainsFunc(options, isComputedWord):
		return gitWrite{gitHooksPath, "`git init` or `git clone` with a word only known when it runs, which may be `--template`, from which git copies hooks (write the directory literally, or after `--`)"}
	case strings.EqualFold(g.command, "clone") && slices.ContainsFunc(options, isCloneConfigOption):
		return gitWrite{gitConfigPath, "`git clone` with config for the repository it makes"}
	}
	return gitWrite{}
}

// writeUnless is the write of protected, how, when writes holds.
func writeUnless(writes bool, protected, how string) gitWrite {
	if !writes {
		return gitWrite{}
	}
	return gitWrite{protected, how}
}

// firstArgIn reports whether args start with one of names, the reading
// subcommands of a git command.
func firstArgIn(args []string, names ...string) bool {
	return len(args) > 0 && slices.Contains(names, args[0])
}

// isTemplateOption reports whether arg is `--template`, with a value or
// not, or an abbreviation of it, which git's option parser accepts.
func isTemplateOption(arg string) bool {
	return isLongOptionPrefix(arg, "--template")
}

// isCloneConfigOption reports whether arg is clone's `--config`, an
// abbreviation of it, or a short option word that holds its `-c`
// (`-c`, `-cx=y`, `-qc`).
func isCloneConfigOption(arg string) bool {
	if strings.HasPrefix(arg, "--") {
		return isLongOptionPrefix(arg, "--config")
	}
	return strings.HasPrefix(arg, "-") && strings.Contains(arg, "c")
}

// isLongOptionPrefix reports whether arg, cut at `=`, is option or an
// abbreviation of it of at least one letter.
func isLongOptionPrefix(arg, option string) bool {
	name, _, _ := strings.Cut(arg, "=")
	return len(name) > len("--") && strings.HasPrefix(option, name)
}

// readsRemotes reports whether `git remote`, with args, provably only
// reads: bare or with `-v`/`--verbose`, then nothing, `show` or `get-url`.
func readsRemotes(args []string) bool {
	i := 0
	for i < len(args) && (args[i] == "-v" || args[i] == "--verbose") {
		i++
	}
	return i == len(args) || args[i] == "show" || args[i] == "get-url"
}

// gitWriteRefusal is the shell guard's refusal of a command that writes
// git's config or hooks, %[1]s, without naming them, found as %[2]s. It
// says why, and how to go on without writing them: agents mostly meet it
// setting an identity in a scratch repository.
const gitWriteRefusal = "this command writes %[1]s, a protected path, without naming it: %[2]s. " +
	"git's config and hooks name programs git runs for you, outside any sandbox, so no agent changes them. " +
	"Read config with `git config --get <name>` or `git config --list`, and remotes with `git remote -v`. " +
	"For an identity in a scratch repository, give it to the one command: `git -c user.name=... -c user.email=... commit`, " +
	"or set GIT_AUTHOR_NAME, GIT_AUTHOR_EMAIL, GIT_COMMITTER_NAME and GIT_COMMITTER_EMAIL; for any other setting, ask the user"

// gitWriteOf is what the git commands of a shell command, matched as m,
// write of git's config or hooks: what one of them writes (see matchGit),
// or else what config the command's environment injects makes them write
// (see gitEnvWrite).
func gitWriteOf(m shellMatch) gitWrite {
	if m.git.protected != "" {
		return m.git
	}
	return gitEnvWrite(m)
}

// gitEnvWrite is what the git commands of a shell command write through
// the environment, which any word of it may set (`X=y git`, `env X=y`,
// `export X=y; git`), its name compared without regard to case as
// Windows compares names: GIT_TEMPLATE_DIR names where git init and git
// clone copy hooks from; GIT_CONFIG_PARAMETERS, GIT_CONFIG_COUNT with
// GIT_CONFIG_KEY_<n>, GIT_CONFIG_GLOBAL, GIT_CONFIG and GIT_EXEC_PATH
// inject config or an exec path, so an alias can make a command that is
// not built in `git config`, and init.templateDir can give git init a
// template.
func gitEnvWrite(m shellMatch) gitWrite {
	template, config := false, false
	for _, word := range m.words {
		upper := strings.ToUpper(word)
		template = template || strings.Contains(upper, "GIT_TEMPLATE_DIR")
		config = config || strings.Contains(upper, "GIT_CONFIG") || strings.Contains(upper, "GIT_EXEC_PATH")
	}
	switch {
	case template:
		return gitWrite{gitHooksPath, "GIT_TEMPLATE_DIR, from which git init and git clone copy hooks"}
	case config && m.gitInit:
		return gitWrite{gitHooksPath, "config injected through the environment into git init or git clone, whose template git copies hooks from"}
	case config && m.gitUnlisted:
		return gitWrite{gitConfigPath, "config or an exec path injected through the environment into a git command that is not built in, which an alias or a program can make `git config`"}
	}
	return gitWrite{}
}

// unreadGit reports whether one of inner, the scripts in a script at
// the depth limit, mentions git, in any case: their git commands are not
// read. A word that holds shell syntax and is the whole script (`"$HOME/git"`
// reads as itself at every depth) is read already.
func unreadGit(script string, inner []string) bool {
	return slices.ContainsFunc(inner, func(s string) bool {
		return s != script && strings.Contains(strings.ToLower(s), "git")
	})
}

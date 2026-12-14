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
// `git` stands among a simple command's words, from one reading of them
// (see gitWords).

// gitWrite is what a shell command writes of git's own files without
// naming them: the protected path, "" for nothing, and how, for the
// refusal.
type gitWrite struct {
	protected, how string
	// inText: the git command was found in text the guard reads as a
	// script, a quoted argument or a here-document line, which may be
	// only text, such as a commit message (QT-1).
	inText bool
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
// command, as written, and where the words after it start.
type gitInvocation struct {
	command string
	// words are the simple command's words, read once (see gitWords), and
	// at is the index of the first word after its command.
	words *gitWords
	at    int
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

// args are the words after its command.
func (g gitInvocation) args() []string {
	return g.words.words[g.at:]
}

// computed reports whether a word after its command may only be known
// when the command runs (see isComputedWord), or other words given.
func (g gitInvocation) computed() bool {
	return g.rearranged || g.words.nextComputed[g.at] < len(g.words.words)
}

// mayBeAlias reports whether git may run the command as an alias, or as a
// program found in its exec path: it is not one of gitBuiltins.
func (g gitInvocation) mayBeAlias() bool {
	return !g.dashed && g.command != "" && !slices.Contains(gitBuiltins, g.command)
}

// matchGit is what the git commands among a simple command's words, read
// once as git (see gitWords), write of git's config or hooks (see
// gitInvocations), and the facts the whole command's environment decides
// on (see gitEnvWrite). A here-document's line is text a program reads
// (see shellCommand.heredoc), so what it writes is found in text.
func matchGit(c shellCommand, git *gitWords) shellMatch {
	var m shellMatch
	for _, invocation := range gitInvocations(c, git) {
		if m.git.protected == "" {
			m.git = invocation.writes()
		}
		lowered := strings.ToLower(invocation.command)
		m.gitUnlisted = m.gitUnlisted || invocation.mayBeAlias()
		m.gitInit = m.gitInit || lowered == "init" || lowered == "clone"
	}
	m.git.inText = c.heredoc && m.git.protected != ""
	return m
}

// gitInvocations are the git commands among a simple command's words, git
// their reading (nil when none names git): after each word that names git
// (`/usr/bin/git`, `GIT.EXE`), past git's own options, and each dashed
// form (`git-config`), which git keeps in its exec path. Every `git`
// among the words is read so, as in isReplacing.
func gitInvocations(c shellCommand, git *gitWords) []gitInvocation {
	if git == nil {
		return nil
	}
	var found []gitInvocation
	appended := false
	for i, word := range c.words {
		name := commandName(word)
		appended = appended || slices.Contains(argumentAppenders, name)
		invocation, ok := git.invocationAt(i, name)
		if !ok {
			continue
		}
		invocation.rearranged = appended || c.globbed
		found = append(found, invocation)
	}
	return found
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
			return gitWrite{protected: gitConfigPath, how: "a git command only known when the command runs"}
		}
		return gitWrite{}
	}
	if isComputedWord(g.command) {
		return gitWrite{protected: gitConfigPath, how: "a git command only known when the command runs"}
	}
	if write, ok := g.knownWrites(); ok {
		return write
	}
	if g.injected && g.mayBeAlias() {
		return gitWrite{protected: gitConfigPath, how: "config or an exec path injected into a git command that is not built in, which an alias or a program can make `git config`"}
	}
	return gitWrite{}
}

// knownWrites is what a git command that may write config or hooks
// writes, and whether it is one of them.
func (g gitInvocation) knownWrites() (gitWrite, bool) {
	args := g.args()
	switch strings.ToLower(g.command) {
	case "config":
		return writeUnless(g.computed() || !readsConfig(args), gitConfigPath, "`git config` in a form that is not provably a read"), true
	case "remote":
		return writeUnless(g.computed() || !readsRemotes(args), gitConfigPath, "`git remote` other than bare, `-v`, `show` or `get-url`"), true
	case "init", "clone":
		return g.repositoryWrites(), true
	case "sparse-checkout":
		return writeUnless(g.computed() || !firstArgIn(args, "list", "check-rules", "reapply"), gitConfigPath, "`git sparse-checkout` other than `list`, `check-rules` or `reapply`"), true
	case "maintenance":
		return writeUnless(g.computed() || !firstArgIn(args, "run"), gitConfigPath, "`git maintenance` other than `run`"), true
	}
	return gitWrite{}, false
}

// repositoryWrites is what `git init` or `git clone` writes of the
// repository it makes: hooks from a template (`--template`, or
// init.templateDir in injected config), the whole git directory where no
// rule protects it (`--separate-git-dir`), or config (clone's `-c`). Only
// the words before a `--` can be options, so a directory computed when the
// command runs (`git init -- "$TMPDIR/x"`) passes there.
func (g gitInvocation) repositoryWrites() gitWrite {
	w := g.words
	end := w.nextEndOfOptions[g.at]
	option := func(next []int) bool { return next[g.at] < end }
	switch {
	case g.injected || option(w.nextTemplate):
		return gitWrite{protected: gitHooksPath, how: "`git init` or `git clone` with a template or injected config, from which git copies hooks"}
	case option(w.nextSeparateGitDir):
		return gitWrite{protected: gitConfigPath, how: "`git init` or `git clone` with `--separate-git-dir`, which puts the git directory, its config and hooks, where no rule protects them"}
	case g.rearranged || option(w.nextComputed):
		return gitWrite{protected: gitHooksPath, how: "`git init` or `git clone` with a word only known when it runs, which may be `--template`, from which git copies hooks (write the directory literally, or after `--`)"}
	case strings.EqualFold(g.command, "clone") && option(w.nextCloneConfig):
		return gitWrite{protected: gitConfigPath, how: "`git clone` with config for the repository it makes"}
	}
	return gitWrite{}
}

// writeUnless is the write of protected, how, when writes holds.
func writeUnless(writes bool, protected, how string) gitWrite {
	if !writes {
		return gitWrite{}
	}
	return gitWrite{protected: protected, how: how}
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

// isSeparateGitDirOption reports whether arg is `--separate-git-dir`,
// with a value or not, or an abbreviation of it (SEC-4). An ambiguous
// one (`--s`) git refuses; counting it only denies more.
func isSeparateGitDirOption(arg string) bool {
	return isLongOptionPrefix(arg, "--separate-git-dir")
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
// reads: bare or with `-v`/`--verbose`, which may repeat (`-vv` is `-v`
// twice and still only lists), then nothing, `show` or `get-url`.
func readsRemotes(args []string) bool {
	i := 0
	for i < len(args) && isRemoteVerbose(args[i]) {
		i++
	}
	return i == len(args) || args[i] == "show" || args[i] == "get-url"
}

// isRemoteVerbose reports whether arg is `--verbose`, or `-v` once or more
// in one word.
func isRemoteVerbose(arg string) bool {
	return arg == "--verbose" || (len(arg) > 1 && arg[0] == '-' && strings.Trim(arg[1:], "v") == "")
}

// gitWriteWhy and gitWriteReads make up the shell guard's refusals of a
// command that writes git's config or hooks, %[1]s, without naming them,
// found as %[2]s. They say why, and how to go on without writing them:
// agents mostly meet them setting an identity in a scratch repository.
const (
	gitWriteWhy = "this command writes %[1]s, a protected path, without naming it: %[2]s. " +
		"git's config and hooks name programs git runs for you, outside any sandbox, so no agent changes them. "
	gitWriteReads = "Read config with `git config --get <name>` or `git config --list`, and remotes with `git remote -v`. " +
		"For an identity in a scratch repository, give it to the one command: `git -c user.name=... -c user.email=... commit`, " +
		"or set GIT_AUTHOR_NAME, GIT_AUTHOR_EMAIL, GIT_COMMITTER_NAME and GIT_COMMITTER_EMAIL"
)

// gitWriteRefusal is the refusal of a git command the command runs: for
// any setting other than an identity, only the user can help.
const gitWriteRefusal = gitWriteWhy + gitWriteReads + "; for any other setting, ask the user"

// gitTextWriteRefusal is the refusal of a git command found in text the
// guard reads as a script (QT-1): it may be only text, such as a commit
// message that mentions `git config`, and then rewording it, or passing it
// in a file, is the way on.
const gitTextWriteRefusal = gitWriteWhy +
	"It is in text the guard reads as a script, a quoted argument or a here-document line, since a program may run it as one. " +
	"If it is only text, such as a commit message, reword it, or write the text to a file first and pass the file (`git commit -F <file>`). " +
	gitWriteReads

// refusal is the shell guard's refusal of the write, worded for where its
// git command was found.
func (w gitWrite) refusal() GuardDecision {
	if w.inText {
		return deny(gitTextWriteRefusal, w.protected, w.how)
	}
	return deny(gitWriteRefusal, w.protected, w.how)
}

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
// GIT_CONFIG_KEY_<n>, GIT_CONFIG_GLOBAL, GIT_CONFIG, GIT_EXEC_PATH, and
// HOME and XDG_CONFIG_HOME set (see setsConfigHome) inject config or an
// exec path, so an alias can make a command that is not built in `git
// config`, and init.templateDir can give git init a template.
func gitEnvWrite(m shellMatch) gitWrite {
	template, config := false, false
	for _, word := range m.words {
		upper := strings.ToUpper(word)
		template = template || strings.Contains(upper, "GIT_TEMPLATE_DIR")
		config = config || strings.Contains(upper, "GIT_CONFIG") || strings.Contains(upper, "GIT_EXEC_PATH") || setsConfigHome(upper)
	}
	switch {
	case template:
		return gitWrite{protected: gitHooksPath, how: "GIT_TEMPLATE_DIR, from which git init and git clone copy hooks"}
	case config && m.gitInit:
		return gitWrite{protected: gitHooksPath, how: "config injected through the environment into git init or git clone, whose template git copies hooks from"}
	case config && m.gitUnlisted:
		return gitWrite{protected: gitConfigPath, how: "config or an exec path injected through the environment into a git command that is not built in, which an alias or a program can make `git config`"}
	}
	return gitWrite{}
}

// configHomes are the variables that choose where git reads the user's
// config, `$HOME/.gitconfig` and `$XDG_CONFIG_HOME/git/config`: set in a
// command, they inject config as GIT_CONFIG_GLOBAL does (SEC-5).
var configHomes = []string{"HOME", "XDG_CONFIG_HOME"}

// setsConfigHome reports whether a word, in upper case, may set one of
// configHomes: an assignment to it (`HOME=x`, `export HOME=x`, `HOME+=x`),
// or its bare name, which `read`, `printf -v` and `declare` set. `$HOME`
// only reads it.
func setsConfigHome(upper string) bool {
	name, _, _ := strings.Cut(upper, "=")
	return slices.Contains(configHomes, strings.TrimSuffix(name, "+"))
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

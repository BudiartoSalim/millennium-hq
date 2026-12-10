package domain

import (
	"slices"
	"strings"
)

// gitWords is one reading of a simple command's words for the git rules,
// shared by the replacing rule (see isReplacing) and the config rule (see
// gitInvocations). Each `git` among the words is read past its own
// options, and each git command looks at the words after it; reading
// those words again for every git made the guard quadratic in a simple
// command's words (`echo git init git init …`, PERF-1, PERF-2). So one
// pass from the last word back records, for every index, where git's
// command stands when git's own options start there, and where the next
// word of each kind the rules ask about stands; a git command then reads
// them in constant time.
type gitWords struct {
	words []string
	// command[i] is the index of git's command when git's own options
	// start at i, len(words) for none; injected[i] reports whether one of
	// those options injects config or an exec path (see
	// gitConfigOptions). Both have len(words)+1 entries.
	command  []int
	injected []bool
	// The next word, at or after an index, that is computed when the
	// command runs (see isComputedWord), `--`, a template option (see
	// isTemplateOption), a --separate-git-dir option (see
	// isSeparateGitDirOption) or a clone config option (see
	// isCloneConfigOption), len(words) for none.
	nextComputed, nextEndOfOptions, nextTemplate, nextSeparateGitDir, nextCloneConfig []int
}

// readGitWords reads a simple command's words for the git rules (see
// gitWords), nil when none of them names git, as nearly all do not.
func readGitWords(words []string) *gitWords {
	if !slices.ContainsFunc(words, namesGit) {
		return nil
	}
	g := &gitWords{
		words:              words,
		nextComputed:       nextWhere(words, isComputedWord),
		nextEndOfOptions:   nextWhere(words, func(word string) bool { return word == "--" }),
		nextTemplate:       nextWhere(words, isTemplateOption),
		nextSeparateGitDir: nextWhere(words, isSeparateGitDirOption),
		nextCloneConfig:    nextWhere(words, isCloneConfigOption),
	}
	g.readCommands()
	return g
}

// namesGit reports whether a word names git, or a dashed git command
// (`git-config`), which git keeps in its exec path.
func namesGit(word string) bool {
	name := commandName(word)
	return name == "git" || strings.HasPrefix(name, "git-")
}

// readCommands fills command and injected from the last word back: an
// option of git that takes a value (see gitValueOptions) skips it, any
// other word that starts with a dash is an option, and the first word
// that does not is git's command.
func (g *gitWords) readCommands() {
	n := len(g.words)
	g.command, g.injected = make([]int, n+1), make([]bool, n+1)
	g.command[n] = n
	for i := n - 1; i >= 0; i-- {
		word := g.words[i]
		next := i + 1
		switch {
		case slices.Contains(gitValueOptions, word):
			next = min(i+2, n)
		case !strings.HasPrefix(word, "-"):
			g.command[i] = i
			continue
		}
		g.command[i] = g.command[next]
		g.injected[i] = isGitConfigOption(word) || g.injected[next]
	}
}

// isGitConfigOption reports whether a word among git's own options starts
// one of gitConfigOptions.
func isGitConfigOption(word string) bool {
	return slices.ContainsFunc(gitConfigOptions, func(option string) bool { return strings.HasPrefix(word, option) })
}

// nextWhere is, for each index of words and len(words), the index of the
// first word at or after it that matches, len(words) for none.
func nextWhere(words []string, matches func(string) bool) []int {
	next := make([]int, len(words)+1)
	next[len(words)] = len(words)
	for i := len(words) - 1; i >= 0; i-- {
		next[i] = next[i+1]
		if matches(words[i]) {
			next[i] = i
		}
	}
	return next
}

// commandAfter is the index of git's command for the git word at i, past
// git's own options, len(words) for none, and whether one of those
// options injects config or an exec path.
func (g *gitWords) commandAfter(i int) (int, bool) {
	return g.command[i+1], g.injected[i+1]
}

// replaces reports whether the git word at i puts, moves, removes or
// restores files: its command is one of gitReplacing, or its own options
// set its config (see gitConfigOptions).
func (g *gitWords) replaces(i int) bool {
	command, injected := g.commandAfter(i)
	return injected || (command < len(g.words) && slices.Contains(gitReplacing, g.words[command]))
}

// invocationAt is the git command the word at i, named name, starts, if
// it names git or a dashed git command; its arguments are the words after
// its command.
func (g *gitWords) invocationAt(i int, name string) (gitInvocation, bool) {
	if dashed, ok := strings.CutPrefix(name, "git-"); ok {
		return gitInvocation{command: dashed, words: g, at: i + 1, dashed: true}, true
	}
	if name != "git" {
		return gitInvocation{}, false
	}
	command, injected := g.commandAfter(i)
	git := gitInvocation{words: g, at: command, injected: injected}
	if command < len(g.words) {
		git.command, git.at = g.words[command], command+1
	}
	return git, true
}

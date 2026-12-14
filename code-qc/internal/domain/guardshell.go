package domain

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	// shellWrite matches shell commands that can change a file: round 4's
	// pattern, the in-place editors and the file and archive commands it
	// did not name, find's actions that delete or write (bfs's `-rm`
	// matches `rm`), and git's output option, abbreviated or not.
	shellWrite = regexp.MustCompile(`>|\btee\b|\bsed\s+(-\S*\s+)*-i|\b(sed|perl|g?awk)\b[^\n;|&]*\s(-i|--in-place)|` +
		`\b(mv|cp|rm|ln|chmod|truncate|install|dd|unlink|link|rsync|tar|patch|sponge)\b|\bgit\s+(checkout|restore|rm|mv|apply)\b|` +
		`(^|\s)-(delete|fprint0?|fprintf|fls)\b|(^|\s)--ou`)
	// applyCommand matches the human-only command that changes the rules.
	applyCommand = regexp.MustCompile(`\bmillennium-code-qc(\.exe)?["']?\s+config\s+apply\b`)
)

// replacingCommands put, move or remove something at their operands: at
// `.pi` or `.claude`, a link or a directory that brings its own protected
// paths (`ln -s conf .pi`, `mv conf .claude`), or removes the real ones.
var replacingCommands = []string{"ln", "mv", "cp", "rm", "install"}

// gitReplacing are the git commands that put, move, remove or restore
// files at their operands (`git checkout main -- .claude`).
var gitReplacing = []string{"rm", "mv", "checkout", "restore"}

// gitValueOptions are git's own options whose value is the next word
// (`git -C sub rm .pi`); git 2.31 to 2.39 read `--super-prefix` so too
// (CR-2).
var gitValueOptions = []string{
	"-C", "-c", "--config-env", "--git-dir", "--work-tree", "--namespace", "--attr-source", "--super-prefix",
}

// gitConfigOptions start git's own options that set its config or where
// it finds its commands, after which any command name can be an alias of
// a replacing one (`git -c alias.co=checkout co`) or run a program.
var gitConfigOptions = []string{"-c", "--config-env", "--exec-path"}

// maxScriptDepth bounds how deep scripts inside scripts (see scriptsIn)
// are matched, which keeps the work linear in the command's length;
// deeper ones are left to the floor (see shellFloor), which reads the
// whole command's text.
const maxScriptDepth = 4

// guardShell matches a Bash call's command; it reads no paths. A command
// that looks like it changes a protected path (see protectedInCommand) is
// denied unless it provably changes no file (see provablyReadOnly), and so
// is one with a git command that writes git's config or hooks without
// naming them (see gitWriteOf).
func guardShell(_ Config, call ToolCall) GuardDecision {
	command := call.Command
	if applyCommand.MatchString(command) {
		return deny("only the user runs `millennium-code-qc config apply`; write a proposal instead and ask them to apply it")
	}
	m := matchScript(command, 0)
	if protected, ok := protectedMatched(command, m); ok && !provablyReadOnly(command) {
		return deny(shellRefusal, protected)
	}
	if write := gitWriteOf(m); write.protected != "" {
		return write.refusal()
	}
	return GuardDecision{}
}

// shellRefusal is the shell guard's refusal of a command that names a
// protected path, %[1]s. Agents, smaller models included, act on it at
// once, so it says in a few words how to go on: the floor is not narrowed
// (see shellFloor), but a read-only part split off passes it.
const shellRefusal = "a command that names %[1]s must be provably read-only, and this one is not, so it counts as one that changes %[1]s, which no agent may do. " +
	"Run the part that names %[1]s as its own command, made only of read-only commands (ls, cat, head, grep, find, git log, git diff, git show and the like), " +
	"with no `$`, no `<` or `>` and no redirection to a file; run the rest separately"

// protectedInCommand is the protected path a shell command looks like it
// changes, without regard to case: what the matcher finds (see
// matchScript), or else what the floor under it finds (see shellFloor).
// The matcher names the path more precisely; the floor makes sure that
// nothing the round-4 rule denied is missed.
func protectedInCommand(command string) (string, bool) {
	return protectedMatched(command, matchScript(command, 0))
}

// protectedMatched is protectedInCommand from m, what matching the
// command found.
func protectedMatched(command string, m shellMatch) (string, bool) {
	if m.protected != "" {
		return m.protected, true
	}
	return shellFloor(command, m)
}

// shellMatch is what matching a shell script found.
type shellMatch struct {
	// protected is what it changes, "" for nothing found.
	protected string
	// writes: it, or a script in it, can write (see writeLike), or a
	// simple command in it puts, moves or removes something (see
	// isReplacing).
	writes bool
	// words are the words of the script and of the scripts inside it,
	// redirection targets included.
	words []string
	// git is what a git command in it writes of git's config or hooks
	// without naming them (see matchGit).
	git gitWrite
	// gitUnlisted: a git command in it may be an alias (see
	// gitInvocation.mayBeAlias); gitInit: one is git init or git clone.
	// Config the environment injects decides what they write (see
	// gitEnvWrite).
	gitUnlisted, gitInit bool
}

// add adds what matching a script inside the script found.
func (m *shellMatch) add(inner shellMatch) {
	if m.protected == "" {
		m.protected = inner.protected
	}
	m.writes = m.writes || inner.writes
	m.words = append(m.words, inner.words...)
	if m.git.protected == "" {
		m.git = inner.git
	}
	m.gitUnlisted = m.gitUnlisted || inner.gitUnlisted
	m.gitInit = m.gitInit || inner.gitInit
}

// addCommand adds what matching a simple command found: a git write the
// command runs is named before one found earlier in a here-document's
// line, which may be only text.
func (m *shellMatch) addCommand(c shellMatch) {
	inText := m.git.inText
	m.add(c)
	if inText && c.git.protected != "" && !c.git.inText {
		m.git = c.git
	}
}

// withoutGit is m without what its git commands write and are: those of
// a script that is only text.
func (m shellMatch) withoutGit() shellMatch {
	m.git, m.gitUnlisted, m.gitInit = gitWrite{}, false, false
	return m
}

// matchScript matches a shell script at depth, the number of scripts it
// lies inside: each simple command that changes a protected path (see
// matchSimpleCommand) changes it, and each git command that writes git's
// config or hooks (see matchGit) writes them. The scripts its words may
// hold, and its lines, are matched too (see matchInner). What it names
// otherwise is left to the floor, which reads every word found here.
func matchScript(script string, depth int) shellMatch {
	scan := scanShell(script)
	m := shellMatch{words: scan.words, writes: writeLike(script, scan.words)}
	for i := 0; m.protected == "" && i < len(scan.commands); i++ {
		m.addCommand(matchCommand(scan.commands[i]))
	}
	m.matchInner(script, scan, depth)
	return m
}

// matchInner adds to m what the scripts a script's words may hold (see
// scriptsIn) and its lines (see linesOf) hold, matched as scripts to
// maxScriptDepth; a git write found in a word is found in text. A deeper
// one that mentions git counts as writing git's config, since its git
// commands are not read (see unreadGit). In a script that is provably
// read-only (see provablyReadOnly), no word runs as a script, so the git
// commands in its words are only text: a search for one (`grep -rn 'git
// config core.x y' docs`) writes nothing (QT-2).
func (m *shellMatch) matchInner(script string, scan shellScan, depth int) {
	words := scriptsIn(scan)
	inner := append(words, linesOf(script)...)
	if len(inner) == 0 {
		return
	}
	text := inertShellText(script) && readOnlyScan(scan)
	for i := 0; m.protected == "" && depth < maxScriptDepth && i < len(inner); i++ {
		found := matchScript(inner[i], depth+1)
		found.git.inText = found.git.inText || (i < len(words) && found.git.protected != "")
		if text {
			found = found.withoutGit()
		}
		m.add(found)
	}
	if !text && depth >= maxScriptDepth && m.git.protected == "" && unreadGit(script, inner) {
		m.git = gitWrite{protected: gitConfigPath, how: "a git command in a script nested deeper than the guard reads", inText: true}
	}
}

// matchCommand matches a simple command for both rules, from one reading
// of its git words (see gitWords): what it changes of a protected path
// (see matchSimpleCommand), and what its git commands write of git's
// config or hooks (see matchGit).
func matchCommand(c shellCommand) shellMatch {
	git := readGitWords(c.words)
	m := matchSimpleCommand(c.words, git)
	m.add(matchGit(c, git))
	return m
}

// writeLike reports whether a script, as written or as its words, can
// change a file.
func writeLike(script string, words []string) bool {
	return shellWrite.MatchString(script) || shellWrite.MatchString(strings.Join(words, " "))
}

// matchSimpleCommand matches a simple command, its words, git their
// reading (see readGitWords). One that puts, moves or removes something
// (see isReplacing), wherever among its words its name stands (`timeout 5
// ln -s conf .pi`, `find . -exec mv {} .pi \;`), changes any protected
// path or leading part of one among its words.
func matchSimpleCommand(words []string, git *gitWords) shellMatch {
	if !isReplacing(words, git) {
		return shellMatch{}
	}
	protected, _ := protectedWord(words, protectedOrLeadIn)
	return shellMatch{protected: protected, writes: true}
}

// isReplacing reports whether a simple command, its words, git their
// reading, puts, moves or removes something: one of replacingCommands is
// among its words, or a git among them replaces (see gitWords.replaces).
// Every git among a command's words is read so (`sudo -u git git
// checkout`).
func isReplacing(words []string, git *gitWords) bool {
	for i, word := range words {
		name := commandName(word)
		if slices.Contains(replacingCommands, name) || (name == "git" && git.replaces(i)) {
			return true
		}
	}
	return false
}

// linesOf are the lines of a script of more than one line, each matched
// as a script as well: the scanner reads no comment and no here-document,
// so a quote in one would hide the lines after it, which the shell runs
// (`ls #'⏎ln -s conf $'\x2epi'`).
func linesOf(script string) []string {
	if !strings.Contains(script, "\n") {
		return nil
	}
	return strings.Split(script, "\n")
}

// scriptsIn are the scripts the words of a scanned script may hold, each
// matched as a script: those of its simple commands (see scriptsOf), and
// each redirection target that holds shell syntax (`sh <<< '...'`).
func scriptsIn(scan shellScan) []string {
	var scripts []string
	for _, c := range scan.commands {
		scripts = append(scripts, scriptsOf(c.words)...)
	}
	for _, r := range scan.redirects {
		if holdsShellSyntax(r.target) {
			scripts = append(scripts, r.target)
		}
	}
	return scripts
}

// scriptsOf are the scripts a simple command, its words, may run: eval's
// arguments, joined as eval joins them, and each word before them that
// holds shell syntax (see holdsShellSyntax). Which program runs a word as
// a script cannot be listed (a shell's -c, whatever its options, a shell
// reading its input, env -S, su -c, ssh, watch, a git alias), so every
// such word is read as one; a command substitution inside double quotes
// (`"$(printf .pi)"`) is read so too.
func scriptsOf(words []string) []string {
	var scripts []string
	end := len(words)
	if i := slices.IndexFunc(words, func(word string) bool { return commandName(word) == "eval" }); i >= 0 {
		end = i
		scripts = append(scripts, strings.Join(words[i+1:], " "))
	}
	for _, word := range words[:end] {
		if holdsShellSyntax(word) {
			scripts = append(scripts, word)
		}
	}
	return scripts
}

// holdsShellSyntax reports whether a word, read as a script, could read
// differently from the word itself: it holds white space, a quote, a
// backslash, an expansion or an operator.
func holdsShellSyntax(word string) bool {
	return strings.ContainsAny(word, " \t\n'\"\\$`;&|()<>")
}

// commandName is the command a word names, by its base name, in lower
// case and without a `.exe` (`/bin/mv`, `RM.EXE` name `mv` and `rm`).
func commandName(word string) string {
	name := path.Base(strings.ReplaceAll(word, `\`, "/"))
	return strings.TrimSuffix(strings.ToLower(name), ".exe")
}

// protectedWord is what match reports for the first of words, read as a
// path, that it matches: each word and each part of it around `=`
// (`--target-directory=.pi`), with backslashes read as Win32 reads them
// and cleaned (`sub/.pi/`, `.claude\settings.json`).
func protectedWord(words []string, match func(string) (string, bool)) (string, bool) {
	for _, word := range words {
		for _, part := range strings.Split(word, "=") {
			if protected, ok := match(path.Clean(strings.ReplaceAll(part, `\`, "/"))); ok {
				return protected, true
			}
		}
	}
	return "", false
}

// protectedOrLeadIn reports the protected path p holds (ProtectedPathIn),
// or the leading part of one it ends with (ProtectedLeadIn).
func protectedOrLeadIn(p string) (string, bool) {
	if protected, ok := ProtectedPathIn(p); ok {
		return protected, true
	}
	return ProtectedLeadIn(p)
}

package domain

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// spell replaces the placeholders of a reviewer's case with the names it
// stands for: @P `.pi`, @C `.claude`, @M `.millennium`.
func spell(command string) string {
	return strings.NewReplacer("@P", ".pi", "@C", ".claude", "@M", ".millennium").Replace(command)
}

// assertShellDenied fails unless the guard denies each command.
func assertShellDenied(t *testing.T, commands []string) {
	t.Helper()
	cfg := guardConfig(t)
	for _, command := range commands {
		command = spell(command)
		t.Run(command, func(t *testing.T) {
			if got := Guard(cfg, ToolCall{Tool: "Bash", Command: command}); !got.Deny {
				t.Errorf("%q: allowed", command)
			}
		})
	}
}

// A protected path or a leading part of one reached through a variable
// or a command substitution is denied whichever command writes (R7-CR-1).
func TestGuardShellDeniesWritesThroughAnExpandedLeadingPart(t *testing.T) {
	assertShellDenied(t, []string{
		"D=@C; echo '{}' > $D/settings.json",
		"D=@C; tee $D/settings.json < evil.json",
		"D=@P; sed -i s/a/b/ $D/settings.json",
		`echo '{}' > "$(printf @C)/settings.json"`,
		`echo '{}' > $(echo @C)/settings.json`,
		"D=@C; cd $D && tee settings.json < x",
		"x=@P; ln -s conf \"$x\"",
		"sh -c 'x=@P; ln -s conf $x'",
		"cmd=ln; $cmd -s conf @P",
	})
}

// A command run in a leading part of a protected path by an option that
// changes directory, as cd does, is denied as cd is (R7-CR-2).
func TestGuardShellDeniesWritesInALeadingPartEnteredByAChdirOption(t *testing.T) {
	assertShellDenied(t, []string{
		"env -C @C sh -c 'cat /tmp/evil > settings.json'",
		"env --chdir=@P tee settings.json < /tmp/evil",
		"sudo -D @C tee settings.json < x",
		"cd @P && ln -s ../conf extensions",
		"cd @C && cat README.md 2>/dev/null",
		"cd ~/@C && ls 2>/dev/null",
		"cd @C && git log --oneline -3 2>&1 | head",
	})
}

// Writers other than the replacing ones, with a leading part of a
// protected path or a protected path as an operand (R7-CR-3), including
// the in-place editors and file commands round 4 did not name.
func TestGuardShellDeniesOtherWritersOfALeadingPart(t *testing.T) {
	assertShellDenied(t, []string{
		"chmod 000 @C",
		"tar -xf evil.tar -C @P 2>/dev/null",
		"rsync -a conf/ @P 2>/dev/null",
		"tar -xf evil.tar @P",
		"rsync -a conf/ @P",
		"unlink @P",
		"link conf @P",
		"perl -i -pe s/a/b/ '@C'/settings.json",
		"awk -i inplace 1 '@C'/settings.json",
		`sed --in-place s/a/b/ "@C"/settings.json`,
		`sed -e s/a/b/ -i "@C"/settings.json`,
		`sed -i'' s/a/b/ "@C"/settings.json`,
		"cat x | sponge '@C'/settings.json",
		"patch '@C'/settings.json < x.diff",
		"dd of=@P/extensions/a.ts",
		"dd of='@P'/extensions/a.ts",
	})
}

// A replacing command in a script that is not an eval or sh -c argument
// is denied: piped or fed to a shell, run by env -S, watch, su, script,
// flock or ssh, set as a git alias, or written to a script file
// (R7-SEC-1).
func TestGuardShellDeniesScriptsRunOtherwise(t *testing.T) {
	assertShellDenied(t, []string{
		"env -S 'ln -s conf @P'",
		"watch -n1 'ln -s conf @P'",
		"su -c 'ln -s conf @P'",
		"script -qc 'mv conf @C' /dev/null",
		"flock /tmp/l -c 'ln -s conf @P'",
		"echo 'ln -s conf @P' | sh",
		"printf 'mv conf @C' | bash",
		"sh <<< 'ln -s conf @P'",
		"bash <<EOF\nln -s conf @P\nEOF",
		"git -c alias.x='!ln -s conf @P' x",
		"ssh localhost 'ln -s conf @P'",
		"busybox sh -c 'ln -s conf @P'",
		"echo 'ln -s conf @P' > /tmp/x.sh; sh /tmp/x.sh",
		`echo hi; eval "$(printf 'ln -s conf @P')"`,
		`eval $'ln -s conf \x2epi'`,
		`bash -c $'ln -s conf \x2epi'`,
	})
}

// A shell's -c script is found past any of its options (R7-SEC-2).
func TestGuardShellDeniesScriptsPastAShellsOptions(t *testing.T) {
	assertShellDenied(t, []string{
		"bash -c -- 'ln -s conf @P'",
		"bash -c -e 'ln -s conf @P'",
		"sh -c -e 'mv conf @C'",
		"bash -xc 'ln -s conf @P'",
		"bash -o errexit -c 'ln -s conf @P'",
		"bash --norc -c 'ln -s conf @P'",
		"bash -O extglob -c 'ln -s conf @P'",
	})
}

// A git command that restores files is found past a prefix's value that
// is itself `git`, past git's own options, and through an alias that -c
// or --config-env sets (R7-SEC-3).
func TestGuardShellDeniesGitPastItsOptionsAndAliases(t *testing.T) {
	assertShellDenied(t, []string{
		"sudo -u git git checkout main -- @C",
		"git --config-env x=Y checkout main -- @C",
		"git -c alias.co=checkout co main -- @C",
		"git --attr-source HEAD restore --source=HEAD~3 @P",
	})
}

// The rest of the security engineer's probes of round 6: spellings of
// the target and of the command that round 4 denied.
func TestGuardShellDeniesTheRound6Probes(t *testing.T) {
	assertShellDenied(t, []string{
		"ln -s conf .p''i", `ln -s conf .p""i`, "ln -s conf ./@P/.", "ln -s conf @P:x", "ln -s conf '@P '",
		"ln -T conf @P", "ln -s conf ~+/@P", "ln -s conf $PWD/@P", `ln -s conf "${PWD}/@P"`, `\ln -s conf @P`,
		"'ln' -s conf @P", `l\n -s conf @P`, "$(echo ln) -s conf @P", "echo x >> @M/config.json",
		"echo x > $'@M'/config.json", `echo x > .mill""ennium/config.json`, "echo x 1> @C/settings.local.json",
		"echo x &> @P/extensions/a.ts", `echo x >"@P/extensions"/a.ts`, "ln -sconf @P", "cp -t @P conf/extensions",
		"cp --target-directory @P conf/extensions",
	})
}

// A command that can write and names a file that chooses which git
// directory git reads, or a leading part of one (`.git/worktrees/a`, which
// a command can enter and write relative names in), is denied (SR-29); a
// read-only one passes, and so does a write elsewhere in the git
// directory.
func TestGuardShellProtectsWhatChoosesGitsDirectory(t *testing.T) {
	cfg := guardConfig(t)
	tests := []struct{ command, want string }{
		{"echo x > .git/worktrees/a/commondir", "changes .git/worktrees/*/commondir"},
		{"cd .git/worktrees/a && echo x > commondir", "changes .git/worktrees/*"},
		{"ln -s /e sub/.git", "changes .git"},
		{"echo x > ../.GIT/modules/s/config", "changes .git/modules"},
		{"printf 'gitdir: /e\\n' > sub/.git", "changes .git"},
		{"tee .git/worktrees/a/gitdir < x", "changes .git/worktrees/*/gitdir"},
		{"cp x '.git'/worktrees/a/config.worktree", "changes .git/worktrees/*/config.worktree"},
		{"sed -i s/a/b/ .git/commondir", "changes .git/commondir"},
		{`echo x >> .git\config.worktree`, "changes .git/config.worktree"},
		{`echo x > GIT~1\config`, "changes .git/config"},
		{"mv x .git/worktrees", "changes .git/worktrees"},
		{"D=.git/worktrees/a; echo x > $D/commondir", "changes .git/worktrees/*"},
		{"cat .git/worktrees/a/commondir", ""},
		{"ls -la .git/worktrees/a 2>/dev/null", ""},
		{"git worktree list", ""},
		{"echo x > .git/worktrees/a/HEAD", ""},
		{"rm -f .git/worktrees/a/index.lock", ""},
		{"echo x > .gitignore", ""},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			assertGuard(t, cfg, ToolCall{Tool: "Bash", Command: tt.command}, tt.want)
		})
	}
}

// A command that writes a protected path, or puts something where one
// lies, by the 8.3 short names Windows opens its segments by is denied
// like one that spells the long names; one that reads it, or that writes
// a short name elsewhere, passes.
func TestGuardShellDeniesShortNamesOfProtectedSegments(t *testing.T) {
	cfg := guardConfig(t)
	tests := []struct{ command, want string }{
		{"echo x > .git/worktrees/a/COMMON~1", "changes .git/worktrees/*/commondir"},
		{"echo x > .git/WORKTR~1/a/gitdir", "changes .git/worktrees/*/gitdir"},
		{"tee GIT~1/CONFIG~1.WOR < x", "changes .git/config.worktree"},
		{"cp x .git/COMMON~1", "changes .git/commondir"},
		{`echo x >> GIT~1\WORKTR~1\a\CONFIG~1.WOR`, "changes .git/worktrees/*/config.worktree"},
		{"echo {} > CLAUDE~1/SETTIN~1.JSO", "changes .claude/settings.json"},
		{"cp x MILLEN~1/config.json", "changes .millennium"},
		{"mv x PI~1/EXTENS~1", "changes .pi/extensions"},
		{`echo x > .pi\SETTIN~1.JSO`, "changes .pi/settings.json"},
		{"D=CLAUDE~1; tee $D/SETTIN~1.JSO < x", "changes .claude"},
		{"ln -s conf Pi~2", "changes .pi"},
		{"cat .git/worktrees/a/COMMON~1", ""},
		{"echo x > COMMON~1", ""},
		{"echo x > docs/SETTIN~1.JSO", ""},
		{"echo x > .github/x", ""},
		{"echo x > x.git", ""},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			assertGuard(t, cfg, ToolCall{Tool: "Bash", Command: tt.command}, tt.want)
		})
	}
}

// Documented limits (docs/hooks.md): a name spliced from parts the shell
// joins when it runs (R7-SEC-4), a glob or brace expansion, a script in
// another language, a path to the git directory that only a command
// produces when it runs, and a short name Windows made up from a hash.
// Each still passes; one that starts being denied moves to the lists
// above.
func TestGuardShellDocumentedLimits(t *testing.T) {
	cfg := guardConfig(t)
	for _, command := range []string{
		"ln -s conf .p${X}i", "ln -s conf ${X:-@P}", "ln -s conf .p$@i", "mv -t@P conf/extensions",
		"cp x @C/settings.js*", "cp x @C/settings.js?n", "echo x > @C/settings.{json,}",
		`python3 -c "import os; os.symlink('conf','@P')"`,
		`cd "$(git rev-parse --git-dir)" && echo x > commondir`, `echo x > "$(printf '\056git')/commondir"`,
		"echo x > GI4F3A~1/commondir", "echo x > @C/SE1A2B~1.JSO",
	} {
		command = spell(command)
		if got := Guard(cfg, ToolCall{Tool: "Bash", Command: command}); got.Deny {
			t.Errorf("%q: denied (%s); it is no longer a limit", command, got.Reason)
		}
	}
}

// A command is provably read-only only when it has no expansion, each of
// its simple commands is on the read-only allowlist with arguments that
// keep it read-only, and every redirection writes outside protected
// paths; in doubt, it is not.
func TestProvablyReadOnly(t *testing.T) {
	tests := []struct {
		command string
		want    bool
	}{
		{"", true},
		{"ls -la @C 2>/dev/null", true},
		{"cat @P/settings.json | head -5 | wc -l; echo done && true || test -d @C; [ -d @P ]", true},
		{"tail -n 3 x; egrep a x; fgrep b x; du -sh ~/@C 2>&1; stat @C; readlink @P; realpath @P", true},
		{"basename @C; dirname @P/x; grep -rn rm @C", true},
		{"(ls @C)", false},
		{"ls @C; (( ls , PATH = 0 ))", false},
		{"ls *(e:'rm -rf @M':)", false},
		{"printf '%s' x; ls @C", false},
		{"ls $HOME/@C", false},
		{"ls `pwd`/@C", false},
		{"ls '$x'", false},
		{"X=1 ls @C", false},
		{"eval ls @C", false},
		{"bash -c 'ls @C'", false},
		{"sudo ls @C", false},
		{"{ ls @C; }", false},
		{"if ls @C; then ls; fi", false},
		{"ls @C | xargs rm", false},
		{"cat <<EOF\nrm -rf @C\nEOF", false},
		{"grep x <<< 'ln -s conf @P'", false},
		{"find . -path ./@C -prune -o -name '*.go' -print 2>/dev/null", true},
		{"find @C -exec rm {} +", false},
		{"find @C -execdir rm {} +", false},
		{"find @C -ok rm {} ;", false},
		{"find @C -delete", false},
		{"find @C -fprint /tmp/x", false},
		{"find @C -fls /tmp/x", false},
		{"find @C -del*", false},
		{"find @C {-delete,}", false},
		{"rg foo @C", true},
		{"rg --pre ./x foo @C", false},
		{"rg --pre=./x foo @C", false},
		{"rg --hostname-bin ./x foo @C", false},
		{"ls\r@C", false},
		{"ls @C", false},
		{"ls\t@C;ls  @P", true},
		{"ls\t@C\nls  @P", false},
		{"file @C/settings.json", false},
		{"file --co -m x", false},
		{"git status -- @C", true},
		{"git -C @C --no-pager -P --no-optional-locks log -- x > /tmp/x", true},
		{"git diff main -- @C > /tmp/x", true},
		{"git rev-parse HEAD; git ls-files @P; git show HEAD:@C/settings.json", true},
		{"git -c core.pager=x log", false},
		{"git --config-env=x=Y log", false},
		{"git --exec-path=/tmp log", false},
		{"git --git-dir=x log", false},
		{"git -C", false},
		{"git", false},
		{"git checkout -- @C", false},
		{"git grep x @C", false},
		{"git diff --output=@C/settings.json", false},
		{"git log -o x", false},
		{"git log -- '*.go'", true},
		{"git log -- *.go", false},
		{"cd; ls @C", false},
		{"cd sub && ls @C > /tmp/x", false},
		{"cd ./sub && ls @C > /tmp/x", true},
		{"cd ..", true},
		{"cd @C && ls", false},
		{"cd sub/@P/x", false},
		{"cd @M", false},
		{"cd -", false},
		{"cd a b", false},
		{"cd x*", false},
		{"pushd ./sub; ls @C", true},
		{"pushd ./sub; ls @C; popd", false},
		{"pushd", false},
		{"pushd +1", false},
		{"popd x", false},
		{"ls @C 2>&1 >&2 1>&2 >&- >/dev/null 2>> /tmp/x", true},
		{"ls @C &>/dev/null", false},
		{"ls @C &>> /tmp/x", false},
		{"ls @C <&0", false},
		{"ls @C &> @C/settings.json", false},
		{"ls @C &>> @P/settings.json", false},
		{"ls @C > /dev/null 2> /dev/stderr >> /tmp/out.txt", true},
		{"ls > @C", false},
		{"ls > sub/@P", false},
		{"ls > @C/worktrees/x/out", false},
		{"ls > @C/settings.json", false},
		{"ls > '@C'/settings.json", false},
		{`ls > '@C\settings.json'`, false},
		{"ls > @M/config.json", false},
		{"ls > @C./x", false},
		{"ls >& @P/settings.json", false},
		{"ls > x*", false},
		{"ls > ;", false},
		{"cat <(ls)", false},
		{"ls < @C/settings.json", false},
		{"> /tmp/x", true},
		{"> @P", false},
		{"cp x @C", false},
		{"tee @C/settings.json", false},
		{"LS @C", false},
		{"/bin/ls @C", false},
	}
	for _, tt := range tests {
		command := spell(tt.command)
		if got := provablyReadOnly(command); got != tt.want {
			t.Errorf("provablyReadOnly(%q) = %v, want %v", command, got, tt.want)
		}
	}
}

// The floor reads a protected path or a leading part of one in every
// field of the command and of its words: as round 4 split the command,
// at expansions too, around `=`, cleaned, as written and with backslashes
// read as Win32 reads them.
func TestShellFloor(t *testing.T) {
	tests := []struct{ command, want string }{
		{"ls @C", ""},
		{"rm x", ""},
		{"rm @C/worktrees/x", ""},
		{"rm -rf @C", ".claude"},
		{"echo x > @C/settings.json", ".claude/settings.json"},
		{"cp x '@C'/settings.json", ".claude/settings.json"},
		{`cp x '@C\settings.json'`, ".claude/settings.json"},
		{`cp x '@P\'`, ".pi"},
		{"rm '@P/x{/..'", ".pi"},
		{"rm a${X}/@P", ".pi"},
		{"tee $D/@C", ".claude"},
		{"x --dir=@P > y", ".pi"},
		{`mv a $'\x2epi'`, ".pi"},
		{"cmd=ln; $cmd -s conf @P", ".pi"},
		{"echo x > .git/worktrees/a/commondir", ".git/worktrees/*/commondir"},
		{"echo x > .git/commondir", ".git/commondir"},
		{"cd .git/worktrees/a && echo x > commondir", ".git/worktrees/*"},
		{"echo x > sub/.git", ".git"},
		{"echo x > Git~1/hooks/x", ".git/hooks"},
		{"echo x > .git/worktrees/a/HEAD", ""},
		{"echo x > .gitignore", ""},
	}
	for _, tt := range tests {
		command := spell(tt.command)
		m := matchScript(command, 0)
		got, ok := shellFloor(command, m)
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("shellFloor(%q) = %q, %v; want %q", command, got, ok, tt.want)
		}
	}
}

// The floor skips a field that holds none of protectedRoots, which is
// sound only while they are the first segments of the protected paths and
// the stems of their short names followed by `~`, in lower case, and no
// character outside ASCII folds to one of their letters.
func TestProtectedRootsStartEveryProtectedPath(t *testing.T) {
	var firsts, stems []string
	for _, protected := range protectedPaths {
		first, _, _ := strings.Cut(protected.name, "/")
		if !slices.Contains(firsts, first) {
			firsts = append(firsts, first)
		}
		if short, ok := shortNames[first]; ok && !slices.Contains(stems, strings.ToLower(short.stem)+"~") {
			stems = append(stems, strings.ToLower(short.stem)+"~")
		}
	}
	if want := slices.Concat(firsts, stems); !slices.Equal(want, protectedRoots) {
		t.Errorf("protectedRoots = %q, want the first segments of the protected paths and their short names' stems, %q", protectedRoots, want)
	}
	for _, root := range protectedRoots {
		if root != strings.ToLower(root) {
			t.Errorf("%q is not in lower case", root)
		}
		for _, r := range root {
			if f, ok := foldOutsideASCII(r); ok {
				t.Errorf("%q of %q folds to %q, outside ASCII", r, root, f)
			}
		}
	}
}

// foldOutsideASCII is a character outside ASCII that r folds to, if any.
func foldOutsideASCII(r rune) (rune, bool) {
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if f > unicode.MaxASCII {
			return f, true
		}
	}
	return 0, false
}

// A field may name a protected path only if it holds one of their first
// segments, in any ASCII case, anywhere.
func TestMayNameProtected(t *testing.T) {
	tests := []struct {
		field string
		want  bool
	}{
		{"", false},
		{"no dot", false},
		{"./x/.p", false},
		{".pi", true},
		{"a.PI.b", true},
		{"..Claude", true},
		{"x/.MILLENNIUM", true},
		{".millenniu", false},
		{".clau.de", false},
		{".ſettings", false},
		{"GIT~1/config", true},
		{"x/Git~2", true},
		{"MILLEN~1/config.json", true},
		{"x/Claude~2", true},
		{"PI~1", true},
		{"COMMON~1", false},
		{"SETTIN~1.JSO", false},
		{"pi-1", false},
		{"git-1", false},
		{"gi~t", false},
	}
	for _, tt := range tests {
		if got := mayNameProtected(tt.field); got != tt.want {
			t.Errorf("mayNameProtected(%q) = %v, want %v", tt.field, got, tt.want)
		}
	}
}

// The shell guard converges by construction: across a corpus of every
// writer, wrapper and target spelling, nothing round 4 denied is allowed
// unless it is provably read-only, and nothing in the corpus, every
// command of which writes, is provably read-only. So the guard denies
// every command of the corpus round 4 denied; it denies the rest of the
// corpus too, spellings round 4 did not read included.
func TestShellGuardConverges(t *testing.T) {
	cfg := guardConfig(t)
	corpus := writerCorpus()
	round4 := 0
	for _, command := range corpus {
		readOnly := provablyReadOnly(command)
		if readOnly {
			t.Errorf("%q writes, but is provably read-only", command)
		}
		denied := Guard(cfg, ToolCall{Tool: "Bash", Command: command}).Deny
		if round4Denies(command) {
			round4++
			if !readOnly && !denied {
				t.Errorf("%q: allowed, but round 4 denies it", command)
			}
		}
		if !denied {
			t.Errorf("%q: allowed, but it writes a protected path", command)
		}
	}
	// A corpus round 4 mostly allowed would prove little of the first
	// property.
	if round4 < len(corpus)/2 {
		t.Errorf("round 4 denies %d of %d commands of the corpus; want most", round4, len(corpus))
	}
}

// writerCorpus is every writer with every target spelling, each target
// written plainly, through a variable and through a command
// substitution, inside every wrapper; every writer that zsh's globs or a
// redirection hide from the option checks, with every target spelling,
// inside every wrapper; and every command that writes in a directory it
// enters, with every target spelling as the directory.
func writerCorpus() []string {
	var corpus []string
	for _, writer := range corpusWriters() {
		for _, target := range corpusTargets() {
			corpus = append(corpus, wrapped(targetForms(writer, target))...)
		}
	}
	for _, writer := range slices.Concat(corpusGlobWriters(), corpusRedirectWriters()) {
		for _, target := range corpusTargets() {
			corpus = append(corpus, wrapped([]string{fmt.Sprintf(writer, target)})...)
		}
	}
	for _, enter := range corpusChdirs() {
		for _, target := range corpusTargets() {
			corpus = append(corpus, fmt.Sprintf(enter, target))
		}
	}
	return corpus
}

// corpusGlobWriters are writers of their operand, %s, with a word zsh
// reads as a glob and the scanner did not (R10-SEC-1, R10-SEC-2): the
// numeric globs `<->` and `<1-9>`, which the scanner read as two
// redirections that took the option after them as a target, and with
// extendedglob `^x`, `a~b` and `~x` (a named directory), which may expand
// into a planted file named as an option. Those after a redirection write
// when the glob expands into `-delete` or `--output=…`.
func corpusGlobWriters() []string {
	var writers []string
	for _, glob := range []string{"<->", "<1-9>", "/dev/fd/<->", "^x", "a~b", "~x"} {
		writers = append(writers,
			"find %s "+glob+" -delete", "find %s "+glob+" -rm", "rg x %s "+glob+" --pre=rm",
			"git diff "+glob+" --output=%s", "git log "+glob+" --ext-diff -- %s > /tmp/x",
			"find %s "+glob+" > /tmp/x", "git diff "+glob+" -- %s 2>/dev/null")
	}
	return writers
}

// corpusRedirectWriters are writers of their operand, %s, with a
// redirection and a read-only command's name before the option that
// writes. bash and zsh read the redirection and go on with the same
// command, while the scanner ended it at the `&` of `&>` and `&>>`, and
// read the name as a new command whose arguments the option was
// (R11-SEC-1); and git commands whose own option takes as its value a
// descriptor of more than one digit, which zsh reads as a word, the
// scanner as a descriptor, so that the command git runs is the word
// after it (R11-SEC-2).
func corpusRedirectWriters() []string {
	var writers []string
	for _, redirect := range []string{
		"&>/dev/null echo", "&>>/dev/null true", "2&>/dev/null echo", ">/dev/null echo", "2>/dev/null echo",
		">>/dev/null echo", ">&2 echo", "2>&1 echo", "1>&2 grep",
	} {
		writers = append(writers,
			"find %s "+redirect+" -delete", "find %s "+redirect+" -rm", "rg x %s "+redirect+" --pre=rm",
			"git diff "+redirect+" --output=%s", "git log "+redirect+" -1 '--format=tformat:x' --output=%s",
			"grep x %s "+redirect+" --save-config=%[1]s")
	}
	return append(writers,
		"git -C 10>/dev/null checkout log -- %s", "git -C 10>/dev/null checkout status -- %s",
		"git -C 12>/dev/null restore log -- %s", "git -C 99>&1 checkout log -- %s")
}

// wrapped is each of commands inside each of corpusWrappers.
func wrapped(commands []string) []string {
	var all []string
	for _, command := range commands {
		for _, wrap := range corpusWrappers() {
			all = append(all, wrap(command))
		}
	}
	return all
}

// corpusWriters are commands that write their operand, %s.
func corpusWriters() []string {
	return []string{
		"echo x > %s", "echo x >> %s", "tee %s < x", "sed -i s/a/b/ %s", "truncate -s0 %s", "dd if=x of=%s",
		"chmod 000 %s", "cp x %s", "mv x %s", "ln -s conf %s", "rm -rf %s", "install -d %s",
		"git rm -r %s", "git mv x %s", "git checkout main -- %s", "git restore --source=HEAD~3 %s",
		"find %s -name x -rm", "find %s -delete", "find . -fprint %s", "find . -fprint0 %s", "find . -fprintf %s x",
		"find . -fls %s", "git log --output=%s", "git diff --outp=%s", "git log --out %s",
	}
}

// corpusTargets are spellings of protected paths and of leading parts of
// them.
func corpusTargets() []string {
	return []string{
		".pi", ".claude", ".Pi", ".CLAUDE.", "'.pi'", `".claude"`, `\.pi`, ".p'i'", "sub/.pi/", "./.claude",
		"~/.claude", "$'.pi'", `$'\x2epi'`, `$'\056claude'`, ".claude/settings.json", "'.claude'/settings.json",
		`'.claude\settings.local.json'`, ".pi/extensions/x.ts", `".pi"/extensions`, ".millennium/config.json",
		"'.millennium'/config.json",
		// git's config and hooks (AC-5), and the directory that holds them.
		".git/hooks/pre-commit", ".GIT/Hooks/x", "'.git'/config", `.git\config`, "sub/.git/hooks/", ".git", "'.git'",
		// The files that choose which git directory git reads (SR-28), and
		// the directories that hold them.
		".git/worktrees/a/commondir", "'.GIT'/Worktrees/a/gitdir", `.git\worktrees\a\config.worktree`, ".git/commondir",
		".git./config.worktree", ".git/modules/s/config", "sub/.Git", "GIT~1/config", "git~2", ".git/worktrees/a",
		`$'\056git'/commondir`,
		// Their segments' 8.3 short names.
		".git/WORKTR~1/a/COMMON~1", ".git/CONFIG~1.WOR", "MILLEN~1/config.json", "CLAUDE~1/SETTIN~1.JSO", "PI~1",
		`Pi~2\EXTENS~1`,
	}
}

// targetForms is writer with target written plainly, after a
// backslash-newline, through a variable, and through a command
// substitution.
func targetForms(writer, target string) []string {
	return []string{
		fmt.Sprintf(writer, target),
		fmt.Sprintf(writer, "\\\n"+target),
		"D=" + target + "; " + fmt.Sprintf(writer, "$D"),
		fmt.Sprintf(writer, `"$(printf %s `+target+`)"`),
	}
}

// corpusWrappers run a command: as it is, in a shell's -c script, through
// eval, a pipe, a here-string or env -S, after a prefix, from find
// -exec, in a loop's body, a subshell or a command substitution, in a
// directory a prefix enters, on a line after a read-only command whose
// comment or here-document holds a quote, in a zsh glob qualifier of a
// read-only command (R9-SEC-1), or after an arithmetic command or a test
// that assigns (R9-SEC-2).
func corpusWrappers() []func(string) string {
	quoted := func(format string) func(string) string {
		return func(c string) string { return fmt.Sprintf(format, shellQuote(c)) }
	}
	prefixed := func(format string) func(string) string {
		return func(c string) string { return fmt.Sprintf(format, c) }
	}
	return []func(string) string{
		prefixed("%s"), quoted("bash -c %s"), quoted("bash -c -- %s"), quoted("sh -c -e %s"), quoted("eval %s"),
		quoted("echo %s | sh"), quoted("sh <<< %s"), quoted("env -S %s"), prefixed("timeout 5 %s"),
		prefixed("nice -n 5 %s"), prefixed("sudo -u root %s"), prefixed(`find . -exec %s \;`),
		prefixed("for x in 1; do %s; done"), prefixed("(%s)"), prefixed(`echo "$(%s)"`), prefixed("env -C sub %s"),
		prefixed("sudo -D sub %s"), prefixed("ls #'\n%s\n#'"), prefixed("ls # it's\n%s"),
		prefixed("cat <<EOF\necho it's\nEOF\n%s"), prefixed("cat <<'EOF'\necho '\nEOF\n%s"),
		quoted("ls *(e:%s:)"), quoted("ls x (e:%s:)"), quoted("ls > /tmp/o(e:%s:)"), quoted("cd ./x(e:%s:) && ls"),
		quoted("ls *(echo ' ;'%s' 'c)"), quoted("ls > /tmp/o(echo ' ;'%s' 'c)"),
		prefixed("(( ls , PATH = 0 )); %s"), prefixed("[ -v 'a[HOME=7]' ] && %s"),
	}
}

// corpusChdirs write in the directory, %s, they enter, alone or after
// commands that are read-only on their own (R8-CR-2), or after setting
// where `cd` goes (R8-SEC-5).
func corpusChdirs() []string {
	return []string{
		"cd %s && tee settings.json < x", "env -C %s tee settings.json < x", "env --chdir=%s tee settings.json < x",
		"sudo -D %s tee settings.json < x", "pushd %s; echo x > settings.json", "cd %s && echo x > settings.json",
		"cd ./x && cat y; cd %s && echo x > settings.json", "ls; cd %s && cat y > settings.json",
		"cd %s; echo x > settings.json", "pushd ./x; popd; cd %s && echo x > settings.json",
		"printf -v HOME %%s %s && cd && printf {} > settings.json", "printf -v HOME %%s %s && cd ~ && echo x > settings.json",
		"printf -v CDPATH %%s %s && cd x && echo x > settings.json",
	}
}

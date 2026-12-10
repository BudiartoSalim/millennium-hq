package domain

import (
	"strings"
	"testing"
	"time"
)

// assertGitWrites checks the shell guard's decision on each command: want
// is the protected path the refusal must name, "" for a command that must
// pass.
func assertGitWrites(t *testing.T, tests map[string]string) {
	t.Helper()
	cfg := guardConfig(t)
	for command, want := range tests {
		t.Run(command, func(t *testing.T) {
			got := Guard(cfg, ToolCall{Tool: "Bash", Command: command})
			switch {
			case want == "" && got.Deny:
				t.Fatalf("denied: %s", got.Reason)
			case want != "" && (!got.Deny || !strings.Contains(got.Reason, "writes "+want)):
				t.Fatalf("decision %+v, want a refusal naming %s", got, want)
			}
		})
	}
}

// `git config` passes only in a provably reading form; every other form,
// and `git-config`, count as writing .git/config (AC-9, SR-13).
func TestGuardShellGitConfig(t *testing.T) {
	const cfgPath = ".git/config"
	assertGitWrites(t, map[string]string{
		// Values, writing actions and subcommands.
		"git config core.hooksPath x":            cfgPath,
		"git config --local core.fsmonitor x":    cfgPath,
		"git config --worktree core.hooksPath x": cfgPath,
		"git config --bool core.fsmonitor x":     cfgPath,
		"git config --type bool a.b c":           cfgPath,
		"git config --type=bool a.b c":           cfgPath,
		"git config -f .gitmodules a.b c":        cfgPath,
		"git config a.b c d":                     cfgPath,
		"git config --add a.b c":                 cfgPath,
		"git config --replace-all a.b c":         cfgPath,
		"git config --unset a.b":                 cfgPath,
		"git config --unset-all a.b":             cfgPath,
		"git config --rename-section a b":        cfgPath,
		"git config --remove-section a":          cfgPath,
		"git config -e":                          cfgPath,
		"git config --edit":                      cfgPath,
		"git config set core.hooksPath x":        cfgPath,
		"git config unset a.b":                   cfgPath,
		"git config edit":                        cfgPath,
		"git config rename-section a b":          cfgPath,
		"git config --global set a.b c":          cfgPath,
		"git config --get set":                   cfgPath,
		"git config -- a.b c":                    cfgPath,
		"git config --comment x a.b c":           cfgPath,
		"git config --get a.b --add c":           cfgPath,
		"git config --get --list":                cfgPath,
		"git config --get a.b c d":               cfgPath,
		"git config --list a.b":                  cfgPath,
		"git config get":                         cfgPath,
		"git config get a.b c":                   cfgPath,
		"git config list a.b":                    cfgPath,
		"git config get --get a.b":               cfgPath,
		"git config -f":                          cfgPath,
		"git config -f --get a.b c":              cfgPath,
		"git config --default":                   cfgPath,
		// Abbreviations, --no- forms, grouped and unknown options.
		"git config --uns a.b":      cfgPath,
		"git config --ge a.b":       cfgPath,
		"git config --lis":          cfgPath,
		"git config --no-type a.b":  cfgPath,
		"git config --no-includes":  cfgPath,
		"git config -le":            cfgPath,
		"git config -zl":            cfgPath,
		"git config -fx --get a.b":  cfgPath,
		"git config --get=a.b":      cfgPath,
		"git config --unknown a.b":  cfgPath,
		"git config --global=x a.b": cfgPath,
		// Words computed when the command runs.
		"git config $C core.x y":            cfgPath,
		"git config --get $NAME":            cfgPath,
		`git config "$(cat name)"`:          cfgPath,
		"git config --get a.b *":            cfgPath,
		"echo core.x y | xargs git config":  cfgPath,
		"echo a.b | xargs git config --get": cfgPath,
		"find . -exec git config {} x \\;":  cfgPath,
		"git $SUB core.fsmonitor x":         cfgPath,
		"echo config core.x y | xargs git":  cfgPath,
		// Spellings of git and of the command.
		"git-config core.hooksPath x":        cfgPath,
		"GIT-CONFIG.EXE core.hooksPath x":    cfgPath,
		"/usr/lib/git-core/git-config a.b c": cfgPath,
		"/usr/bin/git config a.b c":          cfgPath,
		"GIT.exe config a.b c":               cfgPath,
		"git CONFIG a.b c":                   cfgPath,
		"git-config --get a.b c d":           cfgPath,
		// Reading forms pass.
		"git config --get user.name":                   "",
		"git config --get-all remote.origin.fetch":     "",
		"git config --get-regexp 'remote\\..*'":        "",
		"git config --get-regexp remote origin":        "",
		"git config --get core.x pattern":              "",
		"git config --list":                            "",
		"git config -l":                                "",
		"git config --global --list":                   "",
		"git config --list --show-origin --show-scope": "",
		"git config -z --list --name-only":             "",
		"git config user.name":                         "",
		"git config --global user.email":               "",
		"git config --bool core.bare":                  "",
		"git config --type bool core.bare":             "",
		"git config --type=bool --get core.bare":       "",
		"git config --default x --get a.b":             "",
		"git config --default=x a.b":                   "",
		"git config -f .gitmodules --get a.b":          "",
		"git config --file=.gitmodules --list":         "",
		"git config --blob HEAD:.gitmodules --list":    "",
		"git config --fixed-value --get a.b c":         "",
		"git config --includes -l":                     "",
		"git config get user.name":                     "",
		"git config get --all --regexp remote":         "",
		"git config get --value=x --url=https://h a.b": "",
		"git config get --default x a.b":               "",
		"git config list":                              "",
		"git config list --global --show-origin":       "",
		"git-config --get a.b":                         "",
		"git -C sub config --get a.b":                  "",
		"git config --get a.b 2>/dev/null":             "",
		// Not config at all.
		"git commit -m 'git config handling'":             "",
		"grep -rn 'git config' docs":                      "",
		"git log --grep='git config a b'":                 "",
		"git status":                                      "",
		"git -c user.name=a -c user.email=b commit -m x":  "",
		"GIT_AUTHOR_NAME=a GIT_AUTHOR_EMAIL=b git commit": "",
		"git":                        "",
		"git --version":              "",
		"git config":                 "",
		"git config --global":        "",
		`ls "$HOME/git" 2>/dev/null`: "",
	})
}

// The rule applies to every git among a simple command's words, in
// nested scripts, and past git's own options (SR-14).
func TestGuardShellGitConfigWherever(t *testing.T) {
	const cfgPath = ".git/config"
	assertGitWrites(t, map[string]string{
		"env git config core.hooksPath x":                cfgPath,
		"env -i PATH=/bin git config a.b c":              cfgPath,
		"xargs git config core.hooksPath < args":         cfgPath,
		"find . -name x -exec git config a.b c \\;":      cfgPath,
		"sh -c 'git config core.hooksPath x'":            cfgPath,
		`bash -c "cd sub && git config a.b c"`:           cfgPath,
		"echo 'git config a.b c' | sh":                   cfgPath,
		"eval git config a.b c":                          cfgPath,
		"git -C sub config a.b c":                        cfgPath,
		"git --git-dir .git config a.b c":                cfgPath,
		"git --git-dir=.git config a.b c":                cfgPath,
		"git --work-tree /x config a.b c":                cfgPath,
		"git --no-pager -P config a.b c":                 cfgPath,
		"sudo -u git git config a.b c":                   cfgPath,
		"timeout 5 git config a.b c":                     cfgPath,
		"ls; git config a.b c":                           cfgPath,
		"true && git config a.b c || true":               cfgPath,
		"ls | git config a.b c":                          cfgPath,
		"ls\ngit config a.b c":                           cfgPath,
		"x=$(git config a.b c)":                          cfgPath,
		"echo `git config a.b c`":                        cfgPath,
		"git commit -m 'run git config core.x y to fix'": cfgPath,
		"sh -c 'sh -c \"git config a.b c\"'":             cfgPath,
		"find . -exec git config --get a.b \\;":          "",
		"env git config --get a.b":                       "",
		"sh -c 'git config --list'":                      "",
	})
}

// A git command that is not built in counts as writing .git/config when
// config or an exec path is injected in the same command, since an alias
// or a program in the exec path can make it `git config` (SR-15).
func TestGuardShellGitAliasInjection(t *testing.T) {
	const cfgPath = ".git/config"
	assertGitWrites(t, map[string]string{
		`GIT_CONFIG_PARAMETERS="'alias.x=config'" git x core.fsmonitor y`:                 cfgPath,
		"git -c alias.x=config x core.fsmonitor y":                                        cfgPath,
		"git -c include.path=/tmp/c x core.fsmonitor y":                                   cfgPath,
		"git --config-env=alias.x=V x a b":                                                cfgPath,
		"git --config-env alias.x=V x a b":                                                cfgPath,
		"git --exec-path=/tmp/bin x a b":                                                  cfgPath,
		"git -c alias.Status=config Status core.fsmonitor y":                              cfgPath,
		"GIT_EXEC_PATH=/tmp/bin git x a b":                                                cfgPath,
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=alias.x GIT_CONFIG_VALUE_0=config git x a b": cfgPath,
		"GIT_CONFIG_GLOBAL=/tmp/c git x a b":                                              cfgPath,
		"GIT_CONFIG=/tmp/c git x a b":                                                     cfgPath,
		"git_config_parameters=x git x a b":                                               cfgPath,
		"env GIT_CONFIG_PARAMETERS=x git x a b":                                           cfgPath,
		"export GIT_CONFIG_GLOBAL=/tmp/c; git x a b":                                      cfgPath,
		"export GIT_CONFIG_GLOBAL=/tmp/c; sh -c 'git x a b'":                              cfgPath,
		// Built-in commands cannot be aliased, nor dashed forms.
		"git -c alias.status=config status":                        "",
		"git -c core.pager=cat log -1":                             "",
		"GIT_CONFIG_PARAMETERS=x git status":                       "",
		"GIT_CONFIG_GLOBAL=/dev/null git -c alias.x=y commit -m x": "",
		"GIT_CONFIG_GLOBAL=/dev/null git-x a b":                    "",
		"git x a b":                                                "",
		"git -c alias.x=config":                                    "",
	})
}

// git init and git clone with a template, or a command naming
// GIT_TEMPLATE_DIR, write .git/hooks; git sparse-checkout and git
// maintenance other than their reading forms write .git/config (SR-16).
func TestGuardShellGitTemplatesAndSettings(t *testing.T) {
	const cfgPath, hooks = ".git/config", ".git/hooks"
	assertGitWrites(t, map[string]string{
		"git init --template=/tmp/t":                    hooks,
		"git init --template /tmp/t":                    hooks,
		"git init --templ=/tmp/t":                       hooks,
		"git init --t /tmp/t":                           hooks,
		"git clone --template=/tmp/t src dst":           hooks,
		"git-init --template=/tmp/t":                    hooks,
		"GIT_TEMPLATE_DIR=/tmp/t git init":              hooks,
		"export GIT_TEMPLATE_DIR=/tmp/t":                hooks,
		"echo $GIT_TEMPLATE_DIR":                        hooks,
		"git -c init.templateDir=/tmp/t init":           hooks,
		"git --config-env=init.templateDir=T clone a b": hooks,
		"GIT_CONFIG_PARAMETERS=x git init":              hooks,
		"GIT_CONFIG_GLOBAL=/tmp/c git clone a b":        hooks,
		"git init $DIR":                                 hooks,
		`git init "$TMPDIR/scratch"`:                    hooks,
		`git init -q -- "$TMPDIR/scratch"`:              "",
		`git clone -- "$URL" "$TMPDIR/x"`:               "",
		"git clone -c core.hooksPath=x src dst":         cfgPath,
		"git clone --config=core.hooksPath=x src dst":   cfgPath,
		"git clone --conf core.hooksPath=x src dst":     cfgPath,
		"git clone -qc core.hooksPath=x src dst":        cfgPath,
		"git sparse-checkout init":                      cfgPath,
		"git sparse-checkout set a":                     cfgPath,
		"git sparse-checkout add a":                     cfgPath,
		"git sparse-checkout disable":                   cfgPath,
		"git sparse-checkout":                           cfgPath,
		"git sparse-checkout $X":                        cfgPath,
		"git maintenance register":                      cfgPath,
		"git maintenance start":                         cfgPath,
		"git maintenance unregister":                    cfgPath,
		"git maintenance":                               cfgPath,
		"git init":                                      "",
		"git init -q -b main /tmp/x":                    "",
		"git clone src dst":                             "",
		"git clone --depth 1 --no-checkout src dst":     "",
		"git sparse-checkout list":                      "",
		"git sparse-checkout check-rules":               "",
		"git sparse-checkout reapply":                   "",
		"git maintenance run --task=gc":                 "",
	})
}

// git remote passes only bare, with -v or --verbose, show or get-url;
// every other subcommand, unknown ones included, writes .git/config
// (SR-17).
func TestGuardShellGitRemote(t *testing.T) {
	const cfgPath = ".git/config"
	assertGitWrites(t, map[string]string{
		"git remote add origin https://h/r":      cfgPath,
		"git remote rename a b":                  cfgPath,
		"git remote remove a":                    cfgPath,
		"git remote rm a":                        cfgPath,
		"git remote set-url a u":                 cfgPath,
		"git remote set-head a -a":               cfgPath,
		"git remote set-branches a b":            cfgPath,
		"git remote prune a":                     cfgPath,
		"git remote update":                      cfgPath,
		"git remote foo":                         cfgPath,
		"git remote -v add a u":                  cfgPath,
		"git remote --verb":                      cfgPath,
		"git remote -vv":                         cfgPath,
		"git remote $SUB a u":                    cfgPath,
		"git remote show $X":                     cfgPath,
		"echo add a u | xargs git remote":        cfgPath,
		"git-remote add a u":                     cfgPath,
		"git remote":                             "",
		"git remote -v":                          "",
		"git remote --verbose":                   "",
		"git remote show":                        "",
		"git remote show -n origin":              "",
		"git remote -v show origin":              "",
		"git remote get-url origin":              "",
		"git remote get-url --push --all origin": "",
	})
}

// A script nested deeper than the guard reads counts as writing git's
// config when it mentions git, whose commands it no longer reads.
func TestGuardShellGitPastTheDepthLimit(t *testing.T) {
	deep := func(inner string) string {
		for range maxScriptDepth + 1 {
			inner = "sh -c " + shellQuote(inner)
		}
		return inner
	}
	assertGitWrites(t, map[string]string{
		deep("git config a.b c"):     ".git/config",
		deep("git config --get a.b"): ".git/config",
		deep("ls"):                   "",
	})
}

// The refusal says why, and how to go on: read config with --get or
// --list, and give an identity to one command with -c or GIT_AUTHOR_*
// (AC-9).
func TestGitWriteRefusalSaysHowToGoOn(t *testing.T) {
	got := Guard(guardConfig(t), ToolCall{Tool: "Bash", Command: "git config user.name test"})
	for _, want := range []string{
		"writes .git/config, a protected path", "`git config` in a form that is not provably a read",
		"programs git runs", "git config --get", "git config --list",
		"git -c user.name=... -c user.email=... commit", "GIT_AUTHOR_NAME", "GIT_COMMITTER_EMAIL",
	} {
		if !got.Deny || !strings.Contains(got.Reason, want) {
			t.Errorf("decision %+v, want a refusal saying %q", got, want)
		}
	}
}

// The work the git rules add is linear in the command's length: a 1 MiB
// command of reading git config commands, which every rule reads in full,
// is decided within a fixed bound (SR-18). Work quadratic in the number of
// commands (about 47,000) would take minutes.
func TestGuardShellGitIsLinear(t *testing.T) {
	const unit = "git config --get a.b; "
	command := strings.Repeat(unit, (1<<20)/len(unit))
	cfg := guardConfig(t)
	start := time.Now()
	got := Guard(cfg, ToolCall{Tool: "Bash", Command: command})
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("a 1 MiB command took %v", took)
	}
	if got.Deny {
		t.Fatalf("denied: %s", got.Reason)
	}
	got = Guard(cfg, ToolCall{Tool: "Bash", Command: command + "git config a.b c"})
	if !got.Deny {
		t.Fatal("a write after 1 MiB of reads: allowed")
	}
}

// gitSubcommand finds git's command past its own options, and says when
// one of them injects config.
func TestGitSubcommand(t *testing.T) {
	tests := []struct {
		args       []string
		want       int
		configured bool
	}{
		{[]string{"status"}, 0, false},
		{[]string{"-C", "x", "status"}, 2, false},
		{[]string{"-c", "a=b", "x"}, 2, true},
		{[]string{"--exec-path=/x", "x"}, 1, true},
		{[]string{"--no-pager"}, 1, false},
		{[]string{"-C"}, 1, false},
		{nil, 0, false},
	}
	for _, tt := range tests {
		got, configured := gitSubcommand(tt.args)
		if got != tt.want || configured != tt.configured {
			t.Errorf("gitSubcommand(%q) = %d, %v; want %d, %v", tt.args, got, configured, tt.want, tt.configured)
		}
	}
}

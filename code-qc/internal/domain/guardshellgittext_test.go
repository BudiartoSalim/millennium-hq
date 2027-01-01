package domain

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// A git write found in text the guard reads as a script, a quoted
// argument or a here-document line, is refused with the way out for text:
// reword it, or pass it in a file; one the command runs is refused with
// the way out for a setting, asking the user (QT-1).
func TestGitWriteRefusalForText(t *testing.T) {
	textWays := []string{"in text the guard reads as a script", "reword it", "`git commit -F <file>`", "git config --get"}
	commandWays := []string{"for any other setting, ask the user", "git config --get"}
	tests := []struct {
		command string
		want    []string
		not     string
	}{
		{"git commit -m 'run git config core.x y to fix'", textWays, "ask the user"},
		{`git commit -m "see git remote add origin u"`, textWays, "ask the user"},
		{"git commit -F - <<EOF\nrun git config core.x y\nEOF", textWays, "ask the user"},
		{"cat <<'EOF' > notes.txt\nfirst\ngit config a.b c\nEOF", textWays, "ask the user"},
		{"cat <<-EOF > notes.txt\n\tgit config a.b c\n\tEOF\n", textWays, "ask the user"},
		{"sh -c 'git config core.hooksPath x'", textWays, "ask the user"},
		{"git config core.hooksPath x", commandWays, "reword"},
		{"git -C sub config a.b c", commandWays, "reword"},
		{"x=$(git config a.b c)", commandWays, "reword"},
		// A command after a here-document runs: its write is the one named.
		{"cat <<EOF > notes.txt\ngit config a.b c\nEOF\ngit config d.e f", commandWays, "reword"},
		{"cat <<-EOF > notes.txt\n\tx\n\tEOF\ngit config d.e f", commandWays, "reword"},
		{"cat <<EOF > a\nx\nEOF\ncat <<EOF > b\ny\nEOF\ngit config d.e f", commandWays, "reword"},
	}
	cfg := guardConfig(t)
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			got := Guard(cfg, ToolCall{Tool: "Bash", Command: tt.command})
			if !got.Deny || !strings.Contains(got.Reason, "writes .git/config") {
				t.Fatalf("decision %+v, want a refusal naming .git/config", got)
			}
			assertWording(t, got.Reason, tt.want, tt.not)
		})
	}
}

// assertWording checks that reason says each of want, and not not.
func assertWording(t *testing.T, reason string, want []string, not string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(reason, w) {
			t.Errorf("refusal %q, want it to say %q", reason, w)
		}
	}
	if strings.Contains(reason, not) {
		t.Errorf("refusal %q, want it not to say %q", reason, not)
	}
}

// The scanner marks the commands it reads on a here-document's lines,
// and on the line that closes it, and none other.
func TestScanShellHeredocLines(t *testing.T) {
	tests := []struct {
		command string
		want    []bool
	}{
		{"cat <<EOF\na\nb\nEOF\nls", []bool{false, true, true, true, false}},
		{"cat << 'END' > f\na\nEND", []bool{false, true, true}},
		{"cat <<-EOF\n\ta\n\tEOF\nls", []bool{false, true, true, false}},
		{"cat <<A; cat <<B\na\nA\nb\nB\nls", []bool{false, false, true, true, true, true, false}},
		{"cat <<A\na <<B\nA\nls", []bool{false, true, true, false}},
		{"cat <<<x\nls", []bool{false, false}},
		{"ls\nls", []bool{false, false}},
		{"cat <<EOF\na", []bool{false, true}},
	}
	for _, tt := range tests {
		commands := scanShell(tt.command).commands
		got := make([]bool, len(commands))
		for i, c := range commands {
			got[i] = c.heredoc
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("scanShell(%q) here-document lines %v, want %v", tt.command, got, tt.want)
		}
	}
}

// A provably read-only command runs none of its words as a script, so a
// git command in one, such as a search for it, writes nothing; a command
// substitution, or a program fed the text, still runs it (QT-2).
func TestGuardShellGitInReadOnlyText(t *testing.T) {
	const cfgPath = ".git/config"
	assertGitWrites(t, map[string]string{
		"grep -rn 'git config core.x y' docs":                   "",
		`rg "git remote add origin" .`:                          "",
		"grep -e 'git init --template=/x' -- f | head -5":       "",
		"git log --oneline; grep -rn 'git config a.b c' .":      "",
		`sh -c "grep 'git config a.b c' f"`:                     "",
		"find . -name '*.md' | grep -l 'git maintenance start'": "",
		"echo 'git config a.b c' | sh":                          cfgPath,
		"grep 'git config a.b c' f | sh":                        cfgPath,
		"grep 'git config a.b c' f && make":                     cfgPath,
		`grep "$(git config a.b c)" f`:                          cfgPath,
		"grep x \"$(echo 'git config a.b c')\"":                 cfgPath,
		"grep 'git config a.b c' f\ngit status":                 cfgPath,
		"find . -exec grep 'git config a.b c' {} +":             cfgPath,
		"grep --pre=sh 'git config a.b c' f":                    cfgPath,
		"rg --pre sh 'git config a.b c' f":                      cfgPath,
	})
}

// The git rules read a simple command's words once, so the guard's work
// is linear in a command's length however its git words repeat (PERF-1,
// PERF-2): each command here, about 1 MiB in one simple command, took
// 0.3 to 0.4 s on the machine that measured it (WSL2, coverage off),
// where reading the words after each git again took 2.1 s for a tenth of
// `git init` and would take minutes at this size — about 210 s at 1 MiB
// by that figure, so the bound still fails on quadratic work by a wide
// margin. The 6 s bound leaves room for slow CI runners and coverage
// instrumentation: a GitHub Windows runner measured 2.3 s for the linear
// case, which is why the old 2 s bound flaked there (2027-01-01).
func TestGuardShellGitWordsAreReadOnce(t *testing.T) {
	const bound = 6 * time.Second
	cfg := guardConfig(t)
	for _, unit := range []string{
		"git maintenance run ", "git init ", "git --namespace ", "git-config -f ", "git config get --all ",
		"git remote -v ", "git clone --template ", "git -C ",
	} {
		t.Run(unit, func(t *testing.T) {
			command := "echo " + strings.Repeat(unit, (1<<20)/len(unit))
			start := time.Now()
			guardShell(cfg, ToolCall{Tool: "Bash", Command: command})
			if took := time.Since(start); took > bound {
				t.Fatalf("a 1 MiB command of %q took %v, over %v", unit, took, bound)
			}
		})
	}
}

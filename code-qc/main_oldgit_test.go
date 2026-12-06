//go:build unix

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeOldGit puts a git first on PATH that reports version and refuses
// --path-format, as a git older than 2.31 does, and runs the real git for
// everything else.
func fakeOldGit(t *testing.T, version string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in --path-format=*) echo \"error: unknown option '${a#--}'\" >&2; exit 129;; esac; done\n" +
		"for a in \"$@\"; do [ \"$a\" = version ] && { echo 'git version " + version + "'; exit 0; }; done\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// plainRepo is a repository that is not opted in, with one commit.
func plainRepo(t *testing.T) string {
	t.Helper()
	plain, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, plain, "init", "-q", "-b", "main")
	writeFile(t, plain, "main.go", "package main\n")
	gitIn(t, plain, "add", "-A")
	gitIn(t, plain, "commit", "-q", "-m", "base")
	return plain
}

// notOptedInCases are a write, a read and a stop in a repository that is
// not opted in: the engine allows each, silently.
func notOptedInCases(plain string) []hookCase {
	return []hookCase{
		{name: "a write", event: toolEvent(plain, "Write", "", filepath.Join(plain, "main.go"))},
		{name: "a read", event: toolEvent(plain, "Read", "", filepath.Join(plain, "main.go"))},
		{name: "a stop", event: map[string]any{"hook_event_name": "Stop", "cwd": plain, "session_id": "s"}},
	}
}

// SR-30 (R2-CR-2): a repository that is not opted in is not checked, and the
// engine exits 0 there whatever git is installed: a git too old for the
// engine's protections must not block every tool call in every other
// repository on the machine.
func TestHookAllowsANonOptedInRepositoryOnAnOldGit(t *testing.T) {
	isolate(t)
	plain := plainRepo(t)
	fakeOldGit(t, "2.30.2")
	assertHookCases(t, notOptedInCases(plain))
}

// SR-27: in an opted-in repository the same git blocks, saying why: the
// guard denies writes, and a stop is kept working.
func TestHookBlocksAnOptedInRepositoryOnAnOldGit(t *testing.T) {
	root, _, _ := optedInRepo(t)
	fakeOldGit(t, "2.30.2")
	const tooOld = "git 2.30 is too old: millennium-code-qc needs git 2.31 or later"
	code, out := runHook(t, toolEvent(root, "Write", "", filepath.Join(root, "main.go")))
	if code != 0 || !strings.Contains(out, denied) || !strings.Contains(out, tooOld) {
		t.Fatalf("a write: exit %d, output %q; want it denied, saying why", code, out)
	}
	assertStopBlocks(t, root, tooOld)
}

// assertStopBlocks checks that a stop in root is kept working, saying want.
func assertStopBlocks(t *testing.T, root, want string) {
	t.Helper()
	code, out := runHook(t, map[string]any{"hook_event_name": "Stop", "cwd": root, "session_id": "s"})
	if code != 0 || !strings.Contains(out, `"decision":"block"`) || !strings.Contains(out, want) {
		t.Fatalf("a stop in an opted-in repository: exit %d, output %q; want it blocked with %q", code, out, want)
	}
}

// SR-30 (R2-CR-1): nor does git config the engine cannot neutralise block a
// repository that is not opted in: only the working-tree diffs, which the
// gates run, need the filter drivers listed. The same configs still block
// a stop in an opted-in repository.
func TestHookAllowsANonOptedInRepositoryWhateverItsGitConfig(t *testing.T) {
	manyDrivers := ""
	for i := range 101 {
		manyDrivers += fmt.Sprintf("[filter \"d%d\"]\n\tclean = cat\n", i)
	}
	tests := []struct {
		name, config, count, want string
	}{
		{"a filter key without a driver", "[filter]\n\tclean = cat\n", "", "names no filter driver"},
		{"more filter drivers than the cap", manyDrivers, "", "defines 101 filter drivers"},
		{"an inherited GIT_CONFIG_COUNT the engine cannot number after", "", " 1", "which is not a count of config entries"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolate(t)
			plain := plainRepo(t)
			root, _, _ := optedInRepo(t)
			for _, dir := range []string{plain, root} {
				appendGitConfig(t, dir, tt.config)
			}
			if tt.count != "" {
				t.Setenv("GIT_CONFIG_COUNT", tt.count)
				t.Setenv("GIT_CONFIG_KEY_0", "core.abbrev")
				t.Setenv("GIT_CONFIG_VALUE_0", "12")
			}
			assertHookCases(t, notOptedInCases(plain))
			assertStopBlocks(t, root, tt.want)
		})
	}
}

// appendGitConfig adds text to a repository's own git config.
func appendGitConfig(t *testing.T, dir, text string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(text)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}

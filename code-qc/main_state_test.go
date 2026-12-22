package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// These tests run the engine as main wires it (see main_test.go): where it
// keeps its state, and the GOFLAGS it reads.

// withoutUserCacheDir leaves os.UserCacheDir with nothing to go on, on
// every OS, and sends the temporary directory to a test-owned one, which
// it returns.
func withoutUserCacheDir(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	for _, name := range []string{"XDG_CACHE_HOME", "HOME", "LocalAppData", "home"} {
		t.Setenv(name, "")
	}
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, tmp)
	}
	return tmp
}

// With no chosen state folder, a fallback folder in the temporary
// directory that another process made writable to all blocks the Stop of
// an opted-in repository, uncounted, with a message naming the folder and
// MILLENNIUM_STATE_DIR (on Windows the fallback always does; SR-22f6).
func TestStopRefusesAnUntrustedFallbackStateFolder(t *testing.T) {
	root, _, _ := optedInRepo(t)
	t.Setenv("MILLENNIUM_STATE_DIR", "")
	t.Setenv("CLAUDE_PLUGIN_DATA", "")
	folder := filepath.Join(withoutUserCacheDir(t), "millennium-state")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(folder, 0o777); err != nil {
		t.Fatal(err)
	}
	code, out := runHook(t, map[string]any{"hook_event_name": "Stop", "cwd": root, "session_id": "s"})
	if code != 0 || !strings.Contains(out, `"decision":"block"`) || !strings.Contains(out, "could not be counted") ||
		!strings.Contains(out, "MILLENNIUM_STATE_DIR") || !strings.Contains(out, strings.Trim(strconv.Quote(strconv.Quote(folder)), `"`)) {
		t.Fatalf("exit %d, output %q; want a refusal naming %s and MILLENNIUM_STATE_DIR", code, out, folder)
	}
}

// GOFLAGS applies go env's own flags to go env, and the engine reads
// GOFLAGS with go env -json, which makes -u and -w an error: a GOFLAGS of
// -w or -u, in the environment or the GOENV file, leaves the GOENV file
// byte-identical, and the engine blocks with a goflags finding or go env's
// error. Real go (SR-25).
func TestGOFLAGSCannotMakeTheEngineWriteTheGOENVFile(t *testing.T) {
	tests := []struct{ name, environment, file, want string }{
		{"-w in the environment", "-w", "GOFLAGS=-trimpath\n", `holds \"-w\"`},
		{"-u in the environment", "-u", "GOFLAGS=-trimpath\n", `holds \"-u\"`},
		{"-w in the GOENV file", "", "GOFLAGS=-w\nGOPRIVATE=example.com\n", "cannot use -json with -w"},
		{"-toolexec in the GOENV file", "", "GOFLAGS=-toolexec=/bin/false\n", `set in the GOENV file (go env -w), holds \"-toolexec=/bin/false\"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, _, _ := optedInRepo(t)
			writeFile(t, root, "go.mod", "module example.invalid/a\n\ngo 1.22\n")
			writeFile(t, root, "a.go", "package a\n\nfunc A() {}\n")
			envFile := filepath.Join(t.TempDir(), "env")
			if err := os.WriteFile(envFile, []byte(tt.file), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOENV", envFile)
			t.Setenv("GOFLAGS", tt.environment)
			code, out := runHook(t, map[string]any{"hook_event_name": "Stop", "cwd": root, "session_id": "s"})
			if code != 0 || !strings.Contains(out, `"decision":"block"`) || !strings.Contains(out, tt.want) {
				t.Fatalf("exit %d, output %q; want the stop blocked with %q", code, out, tt.want)
			}
			if data, err := os.ReadFile(envFile); err != nil || string(data) != tt.file {
				t.Fatalf("the GOENV file is %q, %v; want it unchanged, %q", data, err, tt.file)
			}
		})
	}
}

// With refused flags in the environment and in the GOENV file, which the
// environment hides from the go command, one finding names both places,
// each with the command that fixes it, so the first fix does not lead to a
// second block. Real go.
func TestGOFLAGSRefusedInBothPlacesNamesBoth(t *testing.T) {
	root, _, _ := optedInRepo(t)
	writeFile(t, root, "go.mod", "module example.invalid/a\n\ngo 1.22\n")
	writeFile(t, root, "a.go", "package a\n\nfunc A() {}\n")
	envFile := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(envFile, []byte("GOFLAGS=-race -trimpath\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", envFile)
	t.Setenv("GOFLAGS", "-mod=readonly -v")
	code, out := runHook(t, map[string]any{"hook_event_name": "Stop", "cwd": root, "session_id": "s"})
	for _, want := range []string{
		`GOFLAGS, set in the environment, holds \"-v\"`, "run: export GOFLAGS='-mod=readonly'",
		`GOFLAGS, set in the GOENV file (go env -w), holds \"-race\"`, "run: go env -w GOFLAGS='-trimpath'",
	} {
		if code != 0 || !strings.Contains(out, `"decision":"block"`) || !strings.Contains(out, want) {
			t.Fatalf("exit %d, output %q; want the stop blocked with %q", code, out, want)
		}
	}
}

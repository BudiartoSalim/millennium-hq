package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

// These tests run the engine as main wires it (see main_test.go): where it
// keeps its state and its test reports, and the GOFLAGS it reads.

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

// The state folder is the one the user or the harness chose, used as it
// is, and otherwise the fallback in the temporary directory, which is
// checked before it is used.
func TestStateDirSaysWhetherToCheckTheFolder(t *testing.T) {
	isolate(t)
	t.Setenv("MILLENNIUM_STATE_DIR", "/state")
	if dir, place := stateDir(); dir != "/state" || place != domain.StateFolderChosen {
		t.Fatalf("stateDir() = %q, %s; want MILLENNIUM_STATE_DIR, chosen", dir, place)
	}
	t.Setenv("MILLENNIUM_STATE_DIR", "")
	t.Setenv("CLAUDE_PLUGIN_DATA", "/data")
	if dir, place := stateDir(); dir != filepath.Join("/data", "state") || place != domain.StateFolderChosen {
		t.Fatalf("stateDir() = %q, %s; want the plugin's data directory, chosen", dir, place)
	}
	t.Setenv("CLAUDE_PLUGIN_DATA", "")
	if cache, err := os.UserCacheDir(); err == nil {
		if dir, place := stateDir(); dir != filepath.Join(cache, "millennium", "state") || place != domain.StateFolderChosen {
			t.Fatalf("stateDir() = %q, %s; want the user cache directory, chosen", dir, place)
		}
	}
	tmp := withoutUserCacheDir(t)
	if dir, place := stateDir(); dir != filepath.Join(tmp, "millennium-state") || place != domain.StateFolderSharedTemp {
		t.Fatalf("stateDir() = %q, %s; want the fallback in %s, checked", dir, place, tmp)
	}
}

// The reports go under the plugin's data directory first, then the user
// cache directory, then the temporary directory.
func TestReportBases(t *testing.T) {
	isolate(t)
	tmp := withoutUserCacheDir(t)
	t.Setenv("CLAUDE_PLUGIN_DATA", "/data")
	if got, want := reportBases(), []string{filepath.Join("/data", "runs"), tmp}; !slices.Equal(got, want) {
		t.Fatalf("reportBases() = %q, want %q", got, want)
	}
	t.Setenv("CLAUDE_PLUGIN_DATA", "")
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
	t.Setenv("HOME", cache)
	userCache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := reportBases(), []string{filepath.Join(userCache, "millennium", "runs"), tmp}; !slices.Equal(got, want) {
		t.Fatalf("reportBases() = %q, want %q", got, want)
	}
}

// With no chosen state folder, a fallback folder in the temporary
// directory that another process made writable to all stops the stop
// hook with a message naming the folder and MILLENNIUM_STATE_DIR (on
// Windows the fallback always does).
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
	if code != 2 || !strings.Contains(out, "MILLENNIUM_STATE_DIR") || !strings.Contains(out, strings.ReplaceAll(fmt.Sprintf("%q", folder), `\\`, `\\\\`)) {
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

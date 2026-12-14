// Package fakego lets a test binary stand in for the go command, for the
// tests of the adapters that run it (goenv, buildtools, testrunner). A
// test installs a copy of its own binary first on PATH under the name go;
// the copy's TestMain sees it runs as go (Running) and plays the part the
// test set up, such as recording the environment it was given. Only test
// code may import it: it imports testing, which no engine binary may link.
package fakego

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// envOut names the file the fake writes the environment it got to.
const envOut = "MILLENNIUM_TEST_FAKE_GO_ENV"

// Running reports whether this process is the fake: the test binary run
// under the name go.
func Running() bool {
	return strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "go"
}

// RecordEnvironment writes the environment the fake got to the file
// InstallRecording named, and returns the fake's exit status; false when
// the test asked for no record.
func RecordEnvironment() (int, bool) {
	out := os.Getenv(envOut)
	if out == "" {
		return 0, false
	}
	if err := os.WriteFile(out, []byte(strings.Join(os.Environ(), "\x00")), 0o600); err != nil {
		return 3, true
	}
	return 0, true
}

// InstallRecording installs the fake, which records the environment it
// gets, and returns the file it writes it to (see Recorded).
func InstallRecording(t testing.TB) string {
	t.Helper()
	Install(t)
	out := filepath.Join(t.TempDir(), "env")
	t.Setenv(envOut, out)
	return out
}

// Recorded is the environment the fake recorded in out, sorted, without
// PWD, which exec sets to the directory a command runs in and is no Go
// variable.
func Recorded(t testing.TB, out string) []string {
	t.Helper()
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("the fake go did not run: %v", err)
	}
	return WithoutPWD(strings.Split(string(data), "\x00"))
}

// WithoutPWD is env, sorted, without PWD.
func WithoutPWD(env []string) []string {
	var kept []string
	for _, kv := range env {
		if !strings.HasPrefix(kv, "PWD=") {
			kept = append(kept, kv)
		}
	}
	slices.Sort(kept)
	return kept
}

// Install puts a copy of the running test binary first on PATH as go.
func Install(t testing.TB) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := "go"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := copyFile(self, filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// copyFile copies the executable src to the new file dst.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

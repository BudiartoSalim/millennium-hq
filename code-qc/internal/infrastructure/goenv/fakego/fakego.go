// Package fakego lets a test binary stand in for the go command, for the
// tests of the adapters that run it (goenv, buildtools, testrunner). A
// test installs a copy of its own binary first on PATH under the name go;
// the copy's TestMain sees it runs as go (Running) and plays the part the
// test set up, such as recording the environment it was given. Only test
// code may import it: it imports testing, which no engine binary may link.
package fakego

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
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
	if err := os.WriteFile(out+".argv0", []byte(os.Args[0]), 0o600); err != nil {
		return 3, true
	}
	return 0, true
}

// InstallRecording installs the fake, which records the environment it
// gets and how it was started, and returns its toolchain (see Install) and
// the file it writes the environment to (see Recorded and RecordedArgv0).
func InstallRecording(t testing.TB) (domain.GoToolchain, string) {
	t.Helper()
	toolchain := Install(t)
	out := filepath.Join(t.TempDir(), "env")
	t.Setenv(envOut, out)
	return toolchain, out
}

// RecordedArgv0 is the name the fake was started by, as it recorded it in
// out: the path its caller gave exec.
func RecordedArgv0(t testing.TB, out string) string {
	t.Helper()
	data, err := os.ReadFile(out + ".argv0")
	if err != nil {
		t.Fatalf("the fake go did not run: %v", err)
	}
	return string(data)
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

// Install puts a copy of the running test binary first on PATH as go, as
// the bin/go of a Go toolchain of its own (see Toolchain), and returns that
// toolchain.
func Install(t testing.TB) domain.GoToolchain {
	t.Helper()
	toolchain := Toolchain(t)
	bin := filepath.Dir(toolchain.Command)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return toolchain
}

// Toolchain copies the running test binary to the bin/go of a Go
// toolchain of its own, off PATH, and returns that toolchain, as a Pinned
// gives it.
func Toolchain(t testing.TB) domain.GoToolchain {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	name := "go"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(self, filepath.Join(bin, name)); err != nil {
		t.Fatal(err)
	}
	return domain.GoToolchain{Root: root, Version: "go1.26.0", Command: filepath.Join(bin, name)}
}

// Pinned gives one toolchain for every folder, as goenv.Toolchains gives
// the one it picked, and records the folders it was asked for and the runs
// they were asked for with.
type Pinned struct {
	Toolchain domain.GoToolchain
	// Err, when set, is what it gives instead.
	Err error
	// Asked are the folders it was asked for, in order, and Runs the runs.
	Asked []string
	Runs  []domain.GoRun
}

// Pin is p's toolchain, whatever dir and run are.
func (p *Pinned) Pin(_ context.Context, dir string, run domain.GoRun) (domain.GoToolchain, error) {
	p.Asked = append(p.Asked, dir)
	p.Runs = append(p.Runs, run)
	return p.Toolchain, p.Err
}

// Reader reads what a run is made of, as goenv.Environment does.
type Reader interface {
	GoSettings(ctx context.Context) (domain.GoSettings, error)
	GoEnvFileToolchain(ctx context.Context, trusted string) (string, error)
}

// CheckedRun is the run of the real trusted go env reads, made as the
// gates' Go preflight makes it: the trusted go's settings, then the GOENV
// file's GOTOOLCHAIN, checked. It fails the test when either cannot be read
// or the run is refused.
func CheckedRun(t testing.TB, env Reader) domain.GoRun {
	t.Helper()
	settings, err := env.GoSettings(t.Context())
	if err != nil {
		t.Fatalf("GoSettings: %v", err)
	}
	file, err := env.GoEnvFileToolchain(t.Context(), settings.Trusted.Version)
	if err != nil {
		t.Fatalf("GoEnvFileToolchain: %v", err)
	}
	run, message, refused := domain.NewGoRun(settings.Trusted, file)
	if refused {
		t.Fatalf("the run was refused: %s", message)
	}
	return run
}

// Run is a run whose checks passed, as the gates' Go preflight gives one:
// a trusted go 1.26 with the default checksum settings, and the GOENV file
// setting no GOTOOLCHAIN.
func Run(t testing.TB) domain.GoRun {
	t.Helper()
	run, message, refused := domain.NewGoRun(domain.GoTrusted{Version: "go1.26.0", SumDB: "sum.golang.org", Proxy: "https://proxy.golang.org,direct"}, "auto")
	if refused {
		t.Fatalf("the run was refused: %s", message)
	}
	return run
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

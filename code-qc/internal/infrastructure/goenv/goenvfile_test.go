package goenv

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/goenv/fakego"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// writeGoEnvFile writes a GOENV file of lines in a temporary folder, points
// GOENV at it, gives go a build cache it can write, and returns the file.
func writeGoEnvFile(t *testing.T, lines ...string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", file)
	t.Setenv("GOCACHE", filepath.Join(t.TempDir(), "go-build"))
	t.Setenv("GOFLAGS", "")
	return file
}

// program is a program a GOENV file names; it records that it ran, and
// fails.
type program struct{ path, marker string }

// plantProgram writes the program name in a temporary folder, off PATH.
func plantProgram(t *testing.T, name string) program {
	t.Helper()
	return plantProgramIn(t, t.TempDir(), name)
}

// plantProgramIn writes the program name in dir. It is a shell script, so
// the test is skipped on Windows.
func plantProgramIn(t *testing.T, dir, name string) program {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the planted program is a shell script")
	}
	p := program{path: filepath.Join(dir, name), marker: filepath.Join(t.TempDir(), "ran")}
	if err := os.WriteFile(p.path, []byte("#!/bin/sh\n: > '"+p.marker+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// ran reports whether the program ran.
func (p program) ran(t *testing.T) bool {
	t.Helper()
	_, err := os.Lstat(p.marker)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// assertNotRun fails the test if any of programs ran.
func assertNotRun(t *testing.T, programs ...program) {
	t.Helper()
	for _, p := range programs {
		if p.ran(t) {
			t.Errorf("%s ran", p.path)
		}
	}
}

// byName is settings keyed by name, failing the test unless they are
// exactly names, in order.
func byName(t *testing.T, settings []domain.GoEnvSetting, names []string) map[string]domain.GoEnvSetting {
	t.Helper()
	got := map[string]domain.GoEnvSetting{}
	var order []string
	for _, s := range settings {
		got[s.Name] = s
		order = append(order, s.Name)
	}
	if !slices.Equal(order, names) {
		t.Fatalf("settings for %q, want %q", order, names)
	}
	return got
}

// SR-8, real go: programs the GOENV file names for CC and GOCACHEPROG are
// reported, with defaults that are neither theirs nor the environment's,
// and do not run. The same variables in the environment hide neither:
// each is unset for both go env calls.
func TestGoEnvFileNamesPlantedProgramsWithoutRunningThem(t *testing.T) {
	cc, prog := plantProgram(t, "planted-cc"), plantProgram(t, "planted-cacheprog")
	writeGoEnvFile(t, "CC="+cc.path, "GOCACHEPROG="+prog.path, "CGO_LDFLAGS_ALLOW=.*")
	t.Setenv("CC", "/usr/bin/cc-of-the-user")
	t.Setenv("GOCACHEPROG", "/usr/bin/cacheprog-of-the-user")
	settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoEnvFile(t.Context(), domain.GoProgramSettings())
	assertNotRun(t, cc, prog)
	if err != nil {
		t.Fatalf("GoEnvFile: %v", err)
	}
	got := byName(t, settings, domain.GoProgramSettings())
	if s := got["CC"]; s.File != cc.path || s.Default == "" || s.Default == cc.path || s.Default == "/usr/bin/cc-of-the-user" {
		t.Errorf("CC = %+v, want the planted program from the file and go's own default", s)
	}
	if s := got["GOCACHEPROG"]; s.File != prog.path || s.Default != "" {
		t.Errorf("GOCACHEPROG = %+v, want the planted program from the file and no default", s)
	}
	if s := got["CGO_LDFLAGS_ALLOW"]; s.File != ".*" || s.Default != "" {
		t.Errorf("CGO_LDFLAGS_ALLOW = %+v, want the file's .* and no default", s)
	}
	for _, name := range []string{"GOROOT", "CXX", "AR", "GOAUTH"} {
		if s := got[name]; s.FromFile() || s.Refused != "" {
			t.Errorf("%s = %+v, want it at its default: the file does not set it", name, s)
		}
	}
}

// The cgo settings are read without the go command running any C
// compiler: not the default one, which programs of every default name
// stand in for, first on PATH; not one the GOENV file names, by its
// default name or by path; and not one the environment names. go env
// would run the C compiler to work them out, and a Mac without the
// command-line tools has a clang that offers to install them. The control
// runs go env as a user would and sees the default compiler run.
func TestGoEnvFileCgoSettingsRunNoCompiler(t *testing.T) {
	bin := t.TempDir()
	var compilers []program
	for _, name := range []string{"gcc", "clang", "cc", "g++", "c++", "gfortran", "pkg-config"} {
		compilers = append(compilers, plantProgramIn(t, bin, name))
	}
	toolpathtest.FirstOnPath(t, bin)
	t.Setenv("CC", "")
	files := []string{"GOPRIVATE=example.invalid", "CC=gcc", "CC=clang", "CC=" + compilers[0].path, "CGO_CFLAGS=-I/x"}
	for _, file := range files {
		writeGoEnvFile(t, file)
		if _, err := New(t.TempDir(), toolpathtest.Trusted()).GoEnvFile(t.Context(), domain.GoCgoSettings()); err != nil {
			t.Fatalf("GoEnvFile with %s: %v", file, err)
		}
		assertNotRun(t, compilers...)
	}
	t.Setenv("CC", compilers[1].path)
	if _, err := New(t.TempDir(), toolpathtest.Trusted()).GoEnvFile(t.Context(), domain.GoCgoSettings()); err != nil {
		t.Fatalf("GoEnvFile with CC in the environment: %v", err)
	}
	assertNotRun(t, compilers...)
	t.Setenv("CC", "")
	if out, err := exec.Command("go", "env", "-json", "CGO_CFLAGS").CombinedOutput(); err != nil {
		t.Fatalf("the control's go env: %v %s", err, out)
	}
	if !slices.ContainsFunc(compilers, func(p program) bool { return p.ran(t) }) {
		t.Fatal("go env, asked for CGO_CFLAGS as a user would, ran no planted compiler: the test cannot tell a run")
	}
}

// A go command whose path holds a double quote cannot be quoted for CC,
// so the cgo settings are not read: an error, never a CC go would split.
func TestGoEnvFileRefusesAGoPathItCannotQuote(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Windows path holds a double quote")
	}
	real, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), `a"b`)
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(bin, "go")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	writeGoEnvFile(t)
	settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoEnvFile(t.Context(), domain.GoCgoSettings())
	if err == nil || !strings.Contains(err.Error(), "holds a double quote") {
		t.Fatalf("GoEnvFile = %+v, %v; want an error saying go's path cannot be quoted", settings, err)
	}
}

// Settings the user set in the environment, and a GOENV file that sets
// settings that choose no program, give nothing from the file, in both
// steps.
func TestGoEnvFilePassesTheEnvironmentsSettings(t *testing.T) {
	writeGoEnvFile(t, "GOPRIVATE=example.invalid")
	for name, value := range map[string]string{"CC": "/usr/bin/cc-of-the-user", "GOAUTH": "off", "CGO_CFLAGS_ALLOW": "-x", "CGO_CFLAGS": "-O1", "PKG_CONFIG": "/usr/bin/pkg-of-the-user"} {
		t.Setenv(name, value)
	}
	env := New(t.TempDir(), toolpathtest.Trusted())
	for _, names := range [][]string{domain.GoProgramSettings(), domain.GoCgoSettings()} {
		settings, err := env.GoEnvFile(t.Context(), names)
		if err != nil {
			t.Fatalf("GoEnvFile(%q): %v", names, err)
		}
		for name, s := range byName(t, settings, names) {
			if s.FromFile() {
				t.Errorf("%s = %+v, want nothing from the file", name, s)
			}
		}
	}
}

// The cgo settings the file sets are read too, once its C compiler is the
// default.
func TestGoEnvFileReadsTheFilesCgoSettings(t *testing.T) {
	writeGoEnvFile(t, "CGO_CFLAGS=-I/nonexistent/include", "PKG_CONFIG=/nonexistent/pkg-config")
	settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoEnvFile(t.Context(), domain.GoCgoSettings())
	if err != nil {
		t.Fatalf("GoEnvFile: %v", err)
	}
	got := byName(t, settings, domain.GoCgoSettings())
	if s := got["CGO_CFLAGS"]; s.File != "-I/nonexistent/include" || !s.FromFile() {
		t.Errorf("CGO_CFLAGS = %+v, want the file's", s)
	}
	if s := got["PKG_CONFIG"]; s.File != "/nonexistent/pkg-config" || !s.FromFile() {
		t.Errorf("PKG_CONFIG = %+v, want the file's", s)
	}
	if s := got["CGO_LDFLAGS"]; s.FromFile() {
		t.Errorf("CGO_LDFLAGS = %+v, want its default", s)
	}
}

// A GOROOT in the file that does not exist keeps go from running at all;
// the rest is read with GOROOT set to its default, and GOROOT's setting
// carries go's error. A GOROOT that exists is read like the others.
func TestGoEnvFileReadsPastAGOROOTGoRefuses(t *testing.T) {
	cc := plantProgram(t, "planted-cc")
	gone := filepath.Join(t.TempDir(), "gone")
	writeGoEnvFile(t, "GOROOT="+gone, "CC="+cc.path)
	t.Setenv("GOROOT", "")
	settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoEnvFile(t.Context(), domain.GoProgramSettings())
	assertNotRun(t, cc)
	if err != nil {
		t.Fatalf("GoEnvFile: %v", err)
	}
	got := byName(t, settings, domain.GoProgramSettings())
	if s := got["GOROOT"]; !strings.Contains(s.Refused, "cannot find GOROOT directory") || !strings.Contains(s.Refused, gone) || s.Default == "" || s.Default == gone {
		t.Errorf("GOROOT = %+v, want go's refusal and the default", s)
	}
	if s := got["CC"]; s.File != cc.path {
		t.Errorf("CC = %+v, want the file's, read with the default GOROOT", s)
	}

	exists := t.TempDir()
	writeGoEnvFile(t, "GOROOT="+exists)
	settings, err = New(t.TempDir(), toolpathtest.Trusted()).GoEnvFile(t.Context(), []string{"GOROOT"})
	if err != nil || len(settings) != 1 || settings[0].File != exists || settings[0].Refused != "" || !settings[0].FromFile() {
		t.Fatalf("GoEnvFile = %+v, %v; want the file's GOROOT, %s", settings, err, exists)
	}
}

// When go env fails for another reason, and GOROOT is not asked for, the
// error says what was asked.
func TestGoEnvFileFailsWithoutGo(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, names := range [][]string{{"CC"}, {"GOROOT", "CC"}} {
		if settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoEnvFile(t.Context(), names); err == nil || !strings.Contains(err.Error(), "go env could not run") {
			t.Fatalf("GoEnvFile(%q) = %+v, %v; want an error saying go env could not run", names, settings, err)
		}
	}
}

// A GOENV file the go command refuses for a reason GOROOT does not fix is
// go's error, never a GOROOT the file sets, and only go's: what was asked
// is the caller's to say, once, and the names asked for do not help with
// an error about the file (QT-2).
func TestGoEnvFileFailsOnAFileGoRefuses(t *testing.T) {
	for _, tt := range []struct{ line, want string }{
		{"GOFLAGS=-w", "-json"},
		{"GOEXPERIMENT=xyz", "go: unknown GOEXPERIMENT xyz"},
	} {
		t.Run(tt.line, func(t *testing.T) {
			writeGoEnvFile(t, tt.line)
			settings, err := New(t.TempDir(), toolpathtest.Trusted()).GoEnvFile(t.Context(), domain.GoProgramSettings())
			if err == nil || !strings.HasPrefix(err.Error(), "go env could not run: exit status") || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("GoEnvFile = %+v, %v; want go env's error, holding %q", settings, err, tt.want)
			}
			if strings.Contains(err.Error(), "asked") || strings.Contains(err.Error(), "CGO_LDFLAGS_ALLOW") {
				t.Fatalf("%q says what was asked, which the caller says", err)
			}
		})
	}
}

// Each go env runs with GOTOOLCHAIN=local, so the toolchain line of go.mod
// starts no other go: a planted go1.99.9 that go.mod asks for, found on
// PATH, does not run (E-7).
func TestGoEnvFileRunsNoOtherToolchain(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.invalid/m\n\ngo 1.99.9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	planted := toolpathtest.Plant(t, filepath.Join(t.TempDir(), "bin"), "go1.99.9")
	writeGoEnvFile(t)
	t.Setenv("GOTOOLCHAIN", "auto")
	if _, err := New(root, toolpathtest.Trusted()).GoEnvFile(t.Context(), domain.GoProgramSettings()); err != nil {
		t.Fatalf("GoEnvFile: %v", err)
	}
	planted.AssertNotRun(t)
}

// The defaults are read with GOENV=off, GOTOOLCHAIN=local and each name
// empty, added last to the engine's environment, so they win over it.
func TestGoEnvFileReadsTheDefaultsWithoutTheFile(t *testing.T) {
	_, out := fakego.InstallRecording(t)
	t.Setenv("CC", "/usr/bin/cc-of-the-user")
	t.Setenv("GOENV", filepath.Join(t.TempDir(), "goenv"))
	_, err := New(t.TempDir(), toolpathtest.Trusted()).GoEnvFile(t.Context(), []string{"CC", "GOCACHEPROG"}) // the fake prints nothing
	if err == nil || !strings.HasPrefix(err.Error(), "with GOENV=off, for the defaults: ") {
		t.Fatalf("err = %v, want the defaults' go env to fail on the fake's empty output", err)
	}
	want := []string{"CC=", "GOCACHEPROG=", "GOENV=off", "GOTOOLCHAIN=local"}
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !slices.Contains([]string{"CC", "GOCACHEPROG", "GOENV", "GOTOOLCHAIN"}, name) {
			want = append(want, kv)
		}
	}
	if got, want := fakego.Recorded(t, out), fakego.WithoutPWD(want); !slices.Equal(got, want) {
		t.Fatalf("go env got the environment\n%q\nwant the engine's with the names empty, GOENV=off and GOTOOLCHAIN=local\n%q", got, want)
	}
}

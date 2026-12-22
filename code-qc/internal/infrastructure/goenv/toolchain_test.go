package goenv

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/goenv/fakego"
	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

const (
	// fakeAnswers names what the fake go answers go env with: a JSON object
	// of the values of the names it may be asked for; a name it does not
	// hold is left out of its output.
	fakeAnswers = "MILLENNIUM_TEST_FAKE_GO_ANSWERS"
	// fakePick names what the fake prints, as it is, when asked for GOROOT
	// and GOVERSION, the pick; fakePickFails what it prints on stderr
	// instead, exiting 1; fakePickHangs, when set, makes it wait without
	// end instead.
	fakePick      = "MILLENNIUM_TEST_FAKE_GO_PICK"
	fakePickFails = "MILLENNIUM_TEST_FAKE_GO_PICK_FAILS"
	fakePickHangs = "MILLENNIUM_TEST_FAKE_GO_PICK_HANGS"
)

// answer is the fake go env: args are go's arguments.
func answer(answers string, args []string) int {
	names := args[min(2, len(args)):]
	if slices.Equal(names, []string{"GOROOT", "GOVERSION"}) {
		if os.Getenv(fakePickHangs) != "" {
			select {}
		}
		if failure := os.Getenv(fakePickFails); failure != "" {
			_, _ = os.Stderr.WriteString(failure)
			return 1
		}
		if pick, ok := os.LookupEnv(fakePick); ok {
			_, _ = os.Stdout.WriteString(pick)
			return 0
		}
	}
	values := map[string]string{}
	if err := json.Unmarshal([]byte(answers), &values); err != nil {
		return 3
	}
	out := map[string]string{}
	for _, name := range names {
		if value, ok := values[name]; ok {
			out[name] = value
		}
	}
	data, _ := json.Marshal(out) // a map of strings always marshals
	_, _ = os.Stdout.Write(data)
	return 0
}

// trustedAnswers are what a trusted go 1.26 with a module cache outside
// any repository answers, and the toolchain it picks, at root.
func trustedAnswers(root string) map[string]string {
	return map[string]string{
		"GOVERSION": "go1.26.0", "GOMODCACHE": filepath.Join(filepath.Dir(root), "mod"), "GOSUMDB": "sum.golang.org", "GOPROXY": "https://proxy.golang.org,direct",
		"GOTOOLCHAIN": "auto", "GOROOT": root, "GOWORK": "", "GOMOD": "/x/go.mod",
	}
}

// answering makes the fake go answer with values.
func answering(t *testing.T, values map[string]string) {
	t.Helper()
	data, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeAnswers, string(data))
}

// runOf is the run of a trusted go that reports trusted, with the GOENV
// file setting GOTOOLCHAIN to file, checked as the gates' Go preflight
// checks it.
func runOf(t *testing.T, trusted domain.GoTrusted, file string) domain.GoRun {
	t.Helper()
	run, message, refused := domain.NewGoRun(trusted, file)
	if refused {
		t.Fatalf("the run was refused: %s", message)
	}
	return run
}

// trustedRun is runOf a trusted go 1.26 with the default checksum
// settings, and no GOTOOLCHAIN in the GOENV file.
func trustedRun(t *testing.T) domain.GoRun {
	t.Helper()
	return runOf(t, domain.GoTrusted{Version: "go1.26.0", SumDB: "sum.golang.org", Proxy: "https://proxy.golang.org,direct"}, "auto")
}

// checkedRun is the run of the real trusted go of env (see
// fakego.CheckedRun).
func checkedRun(t *testing.T, env *Environment) domain.GoRun {
	t.Helper()
	return fakego.CheckedRun(t, env)
}

// The pick runs the trusted go, by its absolute path, in the folder, with
// the PATH of a trusted tool, GOTOOLCHAIN as the user set it, GOSUMDB and
// GOPROXY forced to verify (here: GOSUMDB=off becomes sum.golang.org, a
// single file:// GOPROXY gets ",off"), and without GIT_HTTP_USER_AGENT and
// the switch variables; every other variable as the user set it (SR-11c).
// It is the only go that runs: the run's checks were made before.
func TestThePickRunsTheTrustedGoWithChecksumsForced(t *testing.T) {
	_, out := fakego.InstallRecording(t)
	root := t.TempDir()
	agents := filepath.Join(root, ".venv", "bin")
	toolpathtest.FirstOnPath(t, agents)
	answering(t, trustedAnswers(root))
	t.Setenv("GOTOOLCHAIN", "go1.99.0+auto")
	t.Setenv("GIT_HTTP_USER_AGENT", "proxy.golang.org")
	t.Setenv("GOTOOLCHAIN_INTERNAL_SWITCH_VERSION", "go1.99.0")
	t.Setenv("GOTOOLCHAIN_INTERNAL_SWITCH_COUNT", "0")
	goroot := t.TempDir()
	t.Setenv(fakePick, `{"GOROOT": "`+goroot+`", "GOVERSION": "go1.99.0"}`)
	run := runOf(t, domain.GoTrusted{Version: "go1.26.0", SumDB: "off", Proxy: "file:///srv/proxy"}, "auto")
	toolchain, err := NewToolchains(New(root, toolpathtest.Trusted(root))).Pin(t.Context(), root, run)
	if err != nil {
		t.Fatalf("Pin: %v", err)
	}
	if want := (domain.GoToolchain{Root: goroot, Version: "go1.99.0", Command: filepath.Join(goroot, "bin", goExecutable(runtime.GOOS))}); toolchain != want {
		t.Fatalf("Pin = %+v, want %+v", toolchain, want)
	}
	var want []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "PATH":
			kv = "PATH=" + strings.TrimPrefix(os.Getenv("PATH"), agents+string(os.PathListSeparator))
		case "GIT_HTTP_USER_AGENT", "GOTOOLCHAIN_INTERNAL_SWITCH_VERSION", "GOTOOLCHAIN_INTERNAL_SWITCH_COUNT":
			continue
		}
		want = append(want, kv)
	}
	want = append(want, "GOSUMDB=sum.golang.org", "GOPROXY=file:///srv/proxy,off")
	if got := fakego.Recorded(t, out); !slices.Equal(got, fakego.WithoutPWD(want)) {
		t.Fatalf("the pick got the environment\n%q\nwant\n%q", got, fakego.WithoutPWD(want))
	}
}

// A folder is picked once per run, and every folder on its own: two
// modules whose go.mod ask for different toolchains get different pins
// (SR-11a). Real go, and toolchains on PATH outside the repository.
func TestEachFolderGetsItsOwnPin(t *testing.T) {
	repo := t.TempDir()
	a, b := goModule(t, repo, "a", "go 1.24\n\ntoolchain go1.98.0\n"), goModule(t, repo, "b", "go 1.24\n\ntoolchain go1.97.0\n")
	bin := t.TempDir()
	rootA, logA := stubToolchain(t, bin, "go1.98.0")
	rootB, logB := stubToolchain(t, bin, "go1.97.0")
	offline(t)
	toolpathtest.FirstOnPath(t, bin)
	env := New(repo, toolpathtest.Trusted(repo))
	run := checkedRun(t, env)
	toolchains := NewToolchains(env)
	for _, tt := range []struct{ dir, root string }{{a, rootA}, {b, rootB}, {a, rootA}} {
		got, err := toolchains.Pin(t.Context(), tt.dir, run)
		if err != nil || got.Root != tt.root || got.Command != filepath.Join(tt.root, "bin", "go") {
			t.Fatalf("Pin(%s) = %+v, %v; want the toolchain at %s", tt.dir, got, err, tt.root)
		}
	}
	for _, log := range []string{logA, logB} {
		if calls := ran(t, log); len(calls) != 1 {
			t.Fatalf("%s ran %q; want one pick", log, calls)
		}
	}
}

// A go1.X planted in the repository and first on PATH is not the one the
// pick finds: with no other copy and nothing to download, the pick fails,
// naming the version and go.mod, and the planted one never runs (AC-16).
// Real go.
func TestThePickNeverRunsAPlantedToolchain(t *testing.T) {
	repo := t.TempDir()
	dir := goModule(t, repo, "svc", "go 1.99.0\n")
	planted := toolpathtest.Plant(t, filepath.Join(repo, ".venv", "bin"), "go1.99.0")
	offline(t)
	env := New(repo, toolpathtest.Trusted(repo))
	_, err := NewToolchains(env).Pin(t.Context(), dir, checkedRun(t, env))
	assertHolds(t, err, "Go toolchain go1.99.0, which go.mod, at", "cannot be had verified")
	planted.AssertNotRun(t)
}

// No verified toolchain: the finding names the version, who asked for it
// and the three fixes (SR-11f). Real go, GOPROXY=off.
func TestAnUnavailableToolchainNamesWhoAskedAndTheFixes(t *testing.T) {
	for _, tt := range []struct {
		name, goMod, goWork, environment, file, want string
	}{
		{"go.mod", "go 1.99.0\n", "", "", "", "which go.mod, at "},
		{"go.work", "go 1.24\n", "go 1.99.0\n\nuse .\n", "", "", "which go.work, at "},
		{"GOTOOLCHAIN in the environment", "go 1.24\n", "", "go1.99.0", "", "which GOTOOLCHAIN, set in the environment, asks"},
		{"GOTOOLCHAIN in the GOENV file", "go 1.24\n", "", "", "GOTOOLCHAIN=go1.99.0+auto\n", "which GOTOOLCHAIN, set in the GOENV file (go env -w), asks"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			dir := goModule(t, repo, "svc", tt.goMod)
			if tt.goWork != "" {
				writeFile(t, filepath.Join(dir, "go.work"), tt.goWork)
			}
			offline(t)
			t.Setenv("GOTOOLCHAIN", tt.environment)
			if tt.file != "" {
				goEnvFile(t, tt.file)
			}
			env := New(repo, toolpathtest.Trusted(repo))
			_, err := NewToolchains(env).Pin(t.Context(), dir, checkedRun(t, env))
			assertHolds(t, err, "Go toolchain go1.99.0, "+tt.want, "go online once", "go install golang.org/dl/go1.99.0@latest && go1.99.0 download", `GOSUMDB="sum.golang.org https://<mirror>"`)
		})
	}
}

// With GOTOOLCHAIN in path mode, in the environment or the GOENV file, the
// go command never downloads: the finding offers neither going online nor
// a mirror, and names the copy on the user's PATH the engine does not run,
// with where it is and why, which never runs (QT-1). Real go, GOPROXY=off.
func TestAToolchainOnPathOnlyNamesTheCopyItSkips(t *testing.T) {
	for _, tt := range []struct{ name, environment, file string }{
		{"in the environment", "path", ""},
		{"in the GOENV file", "", "GOTOOLCHAIN=path\n"},
		{"with a minimum, in the environment", "go1.24.0+path", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			dir := goModule(t, repo, "svc", "go 1.24\n\ntoolchain go1.99.9\n")
			copied := filepath.Join(repo, ".venv", "bin")
			planted := toolpathtest.Plant(t, copied, "go1.99.9")
			offline(t)
			t.Setenv("GOTOOLCHAIN", tt.environment)
			if tt.file != "" {
				goEnvFile(t, tt.file)
			}
			env := New(repo, toolpathtest.Trusted(repo))
			_, err := NewToolchains(env).Pin(t.Context(), dir, checkedRun(t, env))
			assertHolds(t, err, "Go toolchain go1.99.9, which go.mod, at",
				"The copy of go1.99.9 on PATH, at "+fmt.Sprintf("%q", filepath.Join(copied, "go1.99.9"))+", does not run: its path leads through "+strconv.Quote(repo),
				"look for one on PATH only", "go install golang.org/dl/go1.99.9@latest && go1.99.9 download")
			if strings.Contains(err.Error(), "online") || strings.Contains(err.Error(), "GOSUMDB") {
				t.Errorf("%q offers to go online or a mirror, which path mode never uses", err)
			}
			planted.AssertNotRun(t)
		})
	}
}

// A GOENV file that serves a toolchain through a single file:// GOPROXY,
// with GOSUMDB=off and GOPRIVATE, does not get it run: the run carries the
// effective values go env reports, and the pick forces the checksum check,
// which fails offline (SR-11c, T-16a). Real go; the same toolchain runs
// under go itself.
func TestAToolchainFromAFileProxyIsVerified(t *testing.T) {
	repo := t.TempDir()
	dir := goModule(t, repo, "svc", "go 1.99.0\n")
	marker := filepath.Join(t.TempDir(), "ran")
	proxy := plantProxy(t, filepath.Join(repo, "p"), marker)
	offline(t)
	t.Setenv("GOPROXY", "")
	t.Setenv("GOSUMDB", "")
	goEnvFile(t, "GOPROXY=file://"+filepath.ToSlash(proxy)+"\nGOSUMDB=off\nGOPRIVATE=golang.org\nGONOPROXY=example.invalid\n")
	env := New(repo, toolpathtest.Trusted(repo))
	_, err := NewToolchains(env).Pin(t.Context(), dir, checkedRun(t, env))
	assertHolds(t, err, "Go toolchain go1.99.0", "verifying")
	if _, statErr := os.Lstat(marker); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("the toolchain the proxy serves ran (%v)", statErr)
	}
}

// The module cache go env reports, wherever it was set, is told to lead
// through the repository, and where it was set is told; nothing reading
// them runs the toolchain planted in it (SR-11b, T-17). The gates' Go
// preflight refuses such a cache before any pick. Real go, offline.
func TestTheModuleCacheAndWhereItWasSetAreRead(t *testing.T) {
	for _, tt := range []struct {
		name  string
		setup func(t *testing.T, repo string) (cache string)
		want  domain.GoModCacheOrigin
	}{
		{"set in the environment", func(t *testing.T, repo string) string {
			cache := filepath.Join(repo, "mod")
			t.Setenv("GOMODCACHE", cache)
			return cache
		}, domain.GoModCacheEnvironment},
		{"set in the GOENV file", func(t *testing.T, repo string) string {
			cache := filepath.Join(repo, "mod")
			t.Setenv("GOMODCACHE", "")
			goEnvFile(t, "GOMODCACHE="+cache+"\n")
			return cache
		}, domain.GoModCacheGoEnvFile},
		{"through GOPATH in the GOENV file", func(t *testing.T, repo string) string {
			t.Setenv("GOMODCACHE", "")
			t.Setenv("GOPATH", "")
			goEnvFile(t, "GOPATH="+filepath.Join(repo, "gopath")+"\n")
			return filepath.Join(repo, "gopath", "pkg", "mod")
		}, domain.GoModCacheGoEnvFileGoPath},
		{"through a link", func(t *testing.T, repo string) string {
			cache := filepath.Join(repo, "mod")
			if err := os.MkdirAll(cache, 0o755); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(t.TempDir(), "linked")
			if err := os.Symlink(cache, link); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOMODCACHE", link)
			return cache
		}, domain.GoModCacheEnvironment},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			goModule(t, repo, "svc", "go 1.99.0\n")
			offline(t)
			marker := plantModCache(t, tt.setup(t, repo))
			t.Setenv("GOPROXY", "file://"+filepath.ToSlash(t.TempDir()))
			t.Setenv("GOSUMDB", "off")
			env := New(repo, toolpathtest.Trusted(repo))
			settings, err := env.GoSettings(t.Context())
			if err != nil {
				t.Fatalf("GoSettings: %v", err)
			}
			assertHolds(t, env.CheckOutsideAgentFolders(settings.Caches.Modules), "leads through "+strconv.Quote(repo))
			if origin, err := env.GoModCacheOrigin(t.Context()); err != nil || origin != tt.want {
				t.Fatalf("GoModCacheOrigin = %q, %v; want %q", origin, err, tt.want)
			}
			if _, statErr := os.Lstat(marker); !errors.Is(statErr, fs.ErrNotExist) {
				t.Fatalf("the toolchain in the module cache ran (%v)", statErr)
			}
		})
	}
}

// The GOENV file's GOTOOLCHAIN is read without switching to the toolchain
// it names, which never runs: an older one is refused before the pick,
// with a fix that works offline. The same in the environment is the
// user's, and the pick switches to it (U-8, SR-11e). Real go.
func TestAnOlderGOTOOLCHAINInTheGOENVFileIsReadWithoutRunningIt(t *testing.T) {
	for _, setting := range []string{"go1.22.0", "go1.22.0+auto", "go1.22.0+path"} {
		t.Run(setting, func(t *testing.T) { assertDowngradeRefused(t, setting) })
	}
	repo := t.TempDir()
	dir := goModule(t, repo, "svc", "go 1.22\n")
	bin := t.TempDir()
	root, _ := stubToolchain(t, bin, "go1.22.0")
	offline(t)
	toolpathtest.FirstOnPath(t, bin)
	t.Setenv("GOTOOLCHAIN", "go1.22.0")
	env := New(repo, toolpathtest.Trusted(repo))
	if got, err := NewToolchains(env).Pin(t.Context(), dir, checkedRun(t, env)); err != nil || got.Root != root {
		t.Fatalf("Pin = %+v, %v; want the user's go1.22.0", got, err)
	}
}

// assertDowngradeRefused fails unless a GOENV file setting GOTOOLCHAIN to
// setting, an older go1.22.0 on PATH, is read as it is, without running
// that go1.22.0, and refused with its fix.
func assertDowngradeRefused(t *testing.T, setting string) {
	t.Helper()
	repo := t.TempDir()
	goModule(t, repo, "svc", "go 1.22\n")
	bin := t.TempDir()
	_, log := stubToolchain(t, bin, "go1.22.0")
	offline(t)
	toolpathtest.FirstOnPath(t, bin)
	goEnvFile(t, "GOTOOLCHAIN="+setting+"\n")
	env := New(repo, toolpathtest.Trusted(repo))
	settings, err := env.GoSettings(t.Context())
	if err != nil {
		t.Fatalf("GoSettings: %v", err)
	}
	file, err := env.GoEnvFileToolchain(t.Context(), settings.Trusted.Version)
	if err != nil || file != setting {
		t.Fatalf("GoEnvFileToolchain = %q, %v; want %q", file, err, setting)
	}
	_, message, refused := domain.NewGoRun(settings.Trusted, file)
	if !refused || !strings.Contains(message, `sets GOTOOLCHAIN to "`+setting+`"`) || !strings.HasSuffix(message, "run: GOTOOLCHAIN=local go env -u GOTOOLCHAIN") {
		t.Fatalf("NewGoRun: %q, %v; want the downgrade refused with its fix", message, refused)
	}
	if calls := ran(t, log); len(calls) != 0 {
		t.Fatalf("go1.22.0 ran %q", calls)
	}
}

// The pick's answer is accepted only as exactly GOROOT and GOVERSION, an
// absolute and clean GOROOT, a release name, and a go command below it
// that lies in no folder agents can write (SR-11d). What go env printed,
// and the names in it, are shown quoted and escaped once, shortened by
// characters (MR-4). Fake go.
func TestThePicksAnswerIsChecked(t *testing.T) {
	repo := t.TempDir()
	outside := t.TempDir()
	linked := t.TempDir()
	if runtime.GOOS != "windows" {
		if err := os.MkdirAll(filepath.Join(repo, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(linked, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(repo, "bin", "go"), filepath.Join(linked, "bin", "go")); err != nil {
			t.Fatal(err)
		}
	}
	pick := func(root, version string) string {
		data, _ := json.Marshal(map[string]string{"GOROOT": root, "GOVERSION": version}) // strings always marshal
		return string(data)
	}
	for _, tt := range []struct{ name, pick, want string }{
		{"a missing key", `{"GOROOT": "` + outside + `"}`, `"}": it does not hold all of GOROOT and GOVERSION`},
		{"another key", `{"GOROOT": "` + outside + `", "GOVERSION": "go1.99.0", "C\u00e9\u001b": "x"}`, `: it holds "C\u00e9\x1b", which go env was not asked for`},
		{"a key twice", `{"GOROOT": "` + outside + `", "GOROOT": "/x", "GOVERSION": "go1.99.0"}`, `: it holds "GOROOT", which go env was not asked for or printed twice`},
		{"extra output", pick(outside, "go1.99.0") + "\ngo: switching", `\ngo: switching": it has more after its JSON object`},
		{"not JSON", "go1.99.0", `printed "go1.99.0": it is not a JSON object`},
		{"not JSON, escaped once", "\x1b[31m", `printed "\x1b[31m": it is not a JSON object`},
		{"a long output, cut by characters", strings.Repeat("\u00e9", 700), `printed "` + strings.Repeat(`\u00e9`, 600) + `"...: it is not a JSON object`},
		{"a value that is no string", `{"GOROOT": 1, "GOVERSION": "go1.99.0"}`, `: the value of "GOROOT": json: cannot unmarshal`},
		{"a relative path", pick("goroot", "go1.99.0"), `GOROOT "goroot", which is not an absolute path`},
		{"a newline", pick(outside+"\n/x", "go1.99.0"), "which holds a control character"},
		{"an unclean path", pick(outside+"/../x", "go1.99.0"), "which is not a clean path"},
		{"no release", pick(outside, "devel go1.27-abc"), `GOVERSION "devel go1.27-abc", which is not a Go release name`},
		{"GOROOT in the repository", pick(repo, "go1.99.0"), "has its GOROOT at " + fmt.Sprintf("%q", repo)},
		{"bin/go a link into the repository", pick(linked, "go1.99.0"), "leads through " + strconv.Quote(repo)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && tt.name == "bin/go a link into the repository" {
				t.Skip("links need privileges on Windows")
			}
			fakego.Install(t)
			answering(t, trustedAnswers(outside))
			t.Setenv(fakePick, tt.pick)
			_, err := NewToolchains(New(repo, toolpathtest.Trusted(repo))).Pin(t.Context(), outside, trustedRun(t))
			assertHolds(t, err, tt.want, "so no Go tool ran there")
		})
	}
}

// A toolchain whose GOVERSION is a release with a suffix, as a vendor's or
// a distribution's build reports it, is picked: only the release part is
// a release name (CR-1, SR-11d). Fake go.
func TestThePickAcceptsAReleaseWithASuffix(t *testing.T) {
	for _, version := range []string{"go1.23.4-bigcorp", "go1.24.1 X:boringcrypto", "go1.23.6 (Red Hat 1.23.6-1.el9_6)"} {
		t.Run(version, func(t *testing.T) {
			fakego.Install(t)
			root := t.TempDir()
			answering(t, trustedAnswers(root))
			data, _ := json.Marshal(map[string]string{"GOROOT": root, "GOVERSION": version}) // strings always marshal
			t.Setenv(fakePick, string(data))
			got, err := NewToolchains(New(root, toolpathtest.Trusted())).Pin(t.Context(), root, trustedRun(t))
			if err != nil || got.Version != version || got.Root != root {
				t.Fatalf("Pin = %+v, %v; want the toolchain %q at %s", got, err, version, root)
			}
		})
	}
}

// A pick needs the run of the gates' Go preflight: asked with one whose
// checks did not pass, it refuses, and no go runs (MR-1).
func TestAPickNeedsACheckedRun(t *testing.T) {
	_, out := fakego.InstallRecording(t)
	root := t.TempDir()
	answering(t, trustedAnswers(root))
	t.Setenv(fakePick, `{"GOROOT": "`+root+`", "GOVERSION": "go1.99.0"}`)
	toolchains := NewToolchains(New(root, toolpathtest.Trusted()))
	for range 2 {
		if _, err := toolchains.Pin(t.Context(), root, domain.GoRun{}); !errors.Is(err, errUncheckedRun) {
			t.Fatalf("Pin with an unchecked run: %v; want it refused", err)
		}
	}
	if _, err := os.Stat(out); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("go ran for an unchecked run: %v", err)
	}
	if got, err := toolchains.Pin(t.Context(), root, trustedRun(t)); err != nil || got.Root != root {
		t.Fatalf("Pin with a checked run = %+v, %v; want the pick: the refusal is not kept", got, err)
	}
}

// A pick that fails without naming a toolchain blocks with go's own error.
func TestAPickThatFailsOtherwiseQuotesGo(t *testing.T) {
	fakego.Install(t)
	root := t.TempDir()
	answering(t, trustedAnswers(root))
	t.Setenv(fakePickFails, "go: errors parsing go.mod:\n\x1b[31mgo.mod:1: unknown directive\n")
	_, err := NewToolchains(New(root, toolpathtest.Trusted())).Pin(t.Context(), root, trustedRun(t))
	assertHolds(t, err, "go env, asked which Go toolchain to run in", `go: errors parsing go.mod:\n\x1b[31mgo.mod:1: unknown directive`)
}

// A pick whose go env reached its deadline blocks, naming the folder, and
// stays a timeout, whatever go printed: no answer is read from it (MR-4).
func TestAPickThatTimesOutIsNoAnswer(t *testing.T) {
	fakego.Install(t)
	root := t.TempDir()
	answering(t, trustedAnswers(root))
	t.Setenv(fakePickHangs, "1")
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	_, err := NewToolchains(New(root, toolpathtest.Trusted())).Pin(ctx, root, trustedRun(t))
	assertHolds(t, err, "go env, asked which Go toolchain to run in "+domain.QuoteUntrusted(root, 200)+": ", "; so no Go tool ran there")
	if !errors.As(err, new(*starter.TimeoutError)) {
		t.Fatalf("Pin = %v; want a timeout", err)
	}
}

// The pick's environment loses exactly the switch variables, compared
// without case on Windows, as it reads them (T-25).
func TestWithoutVariables(t *testing.T) {
	env := []string{"PATH=/bin", "GIT_HTTP_USER_AGENT=proxy.golang.org", "git_http_user_agent=x", "GOTOOLCHAIN=auto", "GOTOOLCHAIN_INTERNAL_SWITCH_COUNT=1"}
	if got, want := withoutVariables(env, switchVariables, "linux"), []string{"PATH=/bin", "git_http_user_agent=x", "GOTOOLCHAIN=auto"}; !slices.Equal(got, want) {
		t.Errorf("on Linux: %q, want %q", got, want)
	}
	if got, want := withoutVariables(env, switchVariables, "windows"), []string{"PATH=/bin", "GOTOOLCHAIN=auto"}; !slices.Equal(got, want) {
		t.Errorf("on Windows: %q, want %q", got, want)
	}
	if goExecutable("windows") != "go.exe" || goExecutable("darwin") != "go" {
		t.Errorf("goExecutable = %q, %q; want go.exe on Windows, go elsewhere", goExecutable("windows"), goExecutable("darwin"))
	}
}

// goModule writes go.mod with directives in repo/name and returns that
// folder.
func goModule(t *testing.T, repo, name, directives string) string {
	t.Helper()
	dir := filepath.Join(repo, name)
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/"+name+"\n\n"+directives)
	return dir
}

// writeFile writes content to file, creating its folder.
func writeFile(t *testing.T, file, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// goEnvFile makes content the GOENV file.
func goEnvFile(t *testing.T, content string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "goenv")
	writeFile(t, file, content)
	t.Setenv("GOENV", file)
}

// offline isolates real go: no GOENV file, GOTOOLCHAIN as users have it,
// nothing to download from, and every proxy a closed port, so a checksum
// lookup fails at once.
func offline(t *testing.T) {
	t.Helper()
	t.Setenv("GOENV", "off")
	t.Setenv("GOTOOLCHAIN", "auto")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "")
	t.Setenv("GOMODCACHE", filepath.Join(t.TempDir(), "mod"))
	for _, proxy := range []string{"HTTPS_PROXY", "HTTP_PROXY", "https_proxy", "http_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(proxy, "http://127.0.0.1:9")
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
}

// stubToolchain writes a go1.X named name in bin, as `go install
// golang.org/dl/go1.X@latest` leaves one, that answers the pick with a
// GOROOT of its own, and returns that GOROOT and the log of its runs. It
// is a shell script, so the test is skipped on Windows.
func stubToolchain(t *testing.T, bin, name string) (root, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the toolchain is a shell script")
	}
	root, log = t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeFile(t, filepath.Join(root, "bin", "go"), "#!/bin/sh\nexit 1\n")
	writeFile(t, filepath.Join(bin, name), fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> '%s'\nprintf '{\"GOROOT\": \"%s\", \"GOVERSION\": \"%s\"}'\n", log, root, name))
	return root, log
}

// ran is what a stub's log holds, a line per run.
func ran(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// toolchainModule is the module go downloads toolchain go1.99.0 of this
// OS and architecture as.
func toolchainModule() string {
	return "golang.org/toolchain@v0.0.1-go1.99.0." + runtime.GOOS + "-" + runtime.GOARCH
}

// plantedGo is a go command that marks its run in marker.
func plantedGo(marker string) string {
	return "#!/bin/sh\nprintf '%s\\n' ran >> '" + marker + "'\n"
}

// plantModCache unpacks a go1.99.0 toolchain whose go marks its run into
// cache, with the .ziphash a download leaves, and returns the marker.
func plantModCache(t *testing.T, cache string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the planted go is a shell script")
	}
	marker := filepath.Join(t.TempDir(), "ran")
	tree := filepath.Join(cache, filepath.FromSlash(toolchainModule()))
	writeFile(t, filepath.Join(tree, "bin", "go"), plantedGo(marker))
	writeFile(t, filepath.Join(tree, "pkg", "tool", "README"), "")
	modPath, version, _ := strings.Cut(toolchainModule(), "@")
	writeFile(t, filepath.Join(cache, "cache", "download", filepath.FromSlash(modPath), "@v", version+".ziphash"), "h1:kKKNowq3dHZQKoSHQnpvo4znj7KJlW4c4rE8VO0Igc8=")
	return marker
}

// plantProxy writes a module proxy folder at dir that serves a go1.99.0
// toolchain whose go marks its run in marker, and returns dir.
func plantProxy(t *testing.T, dir, marker string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the planted go is a shell script")
	}
	modPath, version, _ := strings.Cut(toolchainModule(), "@")
	file := filepath.Join(dir, filepath.FromSlash(modPath), "@v", version+".zip")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, content := range map[string]string{"bin/go": plantedGo(marker), "bin/gofmt": plantedGo(marker), "go.env": "", "lib/README": "", "pkg/tool/README": ""} {
		header := &zip.FileHeader{Name: toolchainModule() + "/" + name, Method: zip.Deflate}
		header.SetMode(0o755)
		w, err := z.CreateHeader(header)
		if err == nil {
			_, err = w.Write([]byte(content))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(z.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	return dir
}

// assertHolds fails unless err is an error whose message holds each of
// wants.
func assertHolds(t *testing.T, err error, wants ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error; want one holding %q", wants)
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not hold %q", err, want)
		}
	}
}

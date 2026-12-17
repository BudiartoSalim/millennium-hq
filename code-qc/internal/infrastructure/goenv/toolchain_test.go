package goenv

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/goenv/fakego"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

const (
	// fakeAnswers names what the fake go answers go env with: a JSON object
	// of the values of the names it may be asked for; a name it does not
	// hold is left out of its output.
	fakeAnswers = "MILLENNIUM_TEST_FAKE_GO_ANSWERS"
	// fakePick names what the fake prints, as it is, when asked for GOROOT
	// and GOVERSION, the pick; fakePickFails what it prints on stderr
	// instead, exiting 1.
	fakePick      = "MILLENNIUM_TEST_FAKE_GO_PICK"
	fakePickFails = "MILLENNIUM_TEST_FAKE_GO_PICK_FAILS"
)

// answer is the fake go env: args are go's arguments.
func answer(answers string, args []string) int {
	names := args[min(2, len(args)):]
	if slices.Equal(names, []string{"GOROOT", "GOVERSION"}) {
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

// The pick runs the trusted go, by its absolute path, in the folder, with
// the PATH of a trusted tool, GOTOOLCHAIN as the user set it, GOSUMDB and
// GOPROXY forced to verify (here: GOSUMDB=off becomes sum.golang.org, a
// single file:// GOPROXY gets ",off"), and without GIT_HTTP_USER_AGENT and
// the switch variables; every other variable as the user set it (SR-11c).
func TestThePickRunsTheTrustedGoWithChecksumsForced(t *testing.T) {
	_, out := fakego.InstallRecording(t)
	root := t.TempDir()
	agents := filepath.Join(root, ".venv", "bin")
	toolpathtest.FirstOnPath(t, agents)
	values := trustedAnswers(root)
	values["GOSUMDB"], values["GOPROXY"] = "off", "file:///srv/proxy"
	answering(t, values)
	t.Setenv("GOTOOLCHAIN", "go1.99.0+auto")
	t.Setenv("GIT_HTTP_USER_AGENT", "proxy.golang.org")
	t.Setenv("GOTOOLCHAIN_INTERNAL_SWITCH_VERSION", "go1.99.0")
	t.Setenv("GOTOOLCHAIN_INTERNAL_SWITCH_COUNT", "0")
	goroot := t.TempDir()
	t.Setenv(fakePick, `{"GOROOT": "`+goroot+`", "GOVERSION": "go1.99.0"}`)
	toolchain, err := NewToolchains(New(root, toolpathtest.Trusted(root))).Pin(t.Context(), root)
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
	toolchains := NewToolchains(New(repo, toolpathtest.Trusted(repo)))
	for _, tt := range []struct{ dir, root string }{{a, rootA}, {b, rootB}, {a, rootA}} {
		got, err := toolchains.Pin(t.Context(), tt.dir)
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
	_, err := NewToolchains(New(repo, toolpathtest.Trusted(repo))).Pin(t.Context(), dir)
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
			_, err := NewToolchains(New(repo, toolpathtest.Trusted(repo))).Pin(t.Context(), dir)
			assertHolds(t, err, "Go toolchain go1.99.0, "+tt.want, "go online once", "go install golang.org/dl/go1.99.0@latest && go1.99.0 download", `GOSUMDB="sum.golang.org https://<mirror>"`)
		})
	}
}

// A GOENV file that serves a toolchain through a single file:// GOPROXY,
// with GOSUMDB=off and GOPRIVATE, does not get it run: the pick forces the
// checksum check, which fails offline (SR-11c, T-16a). Real go; the same
// toolchain runs under go itself.
func TestAToolchainFromAFileProxyIsVerified(t *testing.T) {
	repo := t.TempDir()
	dir := goModule(t, repo, "svc", "go 1.99.0\n")
	marker := filepath.Join(t.TempDir(), "ran")
	proxy := plantProxy(t, filepath.Join(repo, "p"), marker)
	offline(t)
	t.Setenv("GOPROXY", "")
	t.Setenv("GOSUMDB", "")
	goEnvFile(t, "GOPROXY=file://"+filepath.ToSlash(proxy)+"\nGOSUMDB=off\nGOPRIVATE=golang.org\nGONOPROXY=example.invalid\n")
	_, err := NewToolchains(New(repo, toolpathtest.Trusted(repo))).Pin(t.Context(), dir)
	assertHolds(t, err, "Go toolchain go1.99.0", "verifying")
	if _, statErr := os.Lstat(marker); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("the toolchain the proxy serves ran (%v)", statErr)
	}
}

// A module cache in the repository, wherever it was set, blocks before any
// pick, naming GOMODCACHE, the folder and where it was set; the toolchain
// planted in it never runs (SR-11b, T-17). Real go, offline.
func TestAModuleCacheAgentsCanWriteBlocks(t *testing.T) {
	for _, tt := range []struct {
		name  string
		setup func(t *testing.T, repo string) (cache string)
		want  string
	}{
		{"set in the environment", func(t *testing.T, repo string) string {
			cache := filepath.Join(repo, "mod")
			t.Setenv("GOMODCACHE", cache)
			return cache
		}, "(set in the environment)"},
		{"set in the GOENV file", func(t *testing.T, repo string) string {
			cache := filepath.Join(repo, "mod")
			t.Setenv("GOMODCACHE", "")
			goEnvFile(t, "GOMODCACHE="+cache+"\n")
			return cache
		}, "(set in the GOENV file (go env -w))"},
		{"through GOPATH in the GOENV file", func(t *testing.T, repo string) string {
			t.Setenv("GOMODCACHE", "")
			t.Setenv("GOPATH", "")
			goEnvFile(t, "GOPATH="+filepath.Join(repo, "gopath")+"\n")
			return filepath.Join(repo, "gopath", "pkg", "mod")
		}, "(GOPATH's pkg/mod, GOPATH set in the GOENV file (go env -w))"},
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
		}, "(set in the environment)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			dir := goModule(t, repo, "svc", "go 1.99.0\n")
			offline(t)
			cache := tt.setup(t, repo)
			marker := plantModCache(t, cache)
			t.Setenv("GOPROXY", "file://"+filepath.ToSlash(t.TempDir()))
			t.Setenv("GOSUMDB", "off")
			_, err := NewToolchains(New(repo, toolpathtest.Trusted(repo))).Pin(t.Context(), dir)
			assertHolds(t, err, "GOMODCACHE", tt.want, "leads through "+repo)
			if _, statErr := os.Lstat(marker); !errors.Is(statErr, fs.ErrNotExist) {
				t.Fatalf("the toolchain in the module cache ran (%v)", statErr)
			}
		})
	}
}

// A GOTOOLCHAIN in the GOENV file older than the trusted go blocks before
// the pick, with a fix that works offline; reading it switches to nothing.
// The same in the environment is the user's, and the pick switches to it
// (U-8, SR-11e). Real go.
func TestAnOlderGOTOOLCHAINInTheGOENVFileBlocks(t *testing.T) {
	for _, setting := range []string{"go1.22.0", "go1.22.0+auto", "go1.22.0+path"} {
		t.Run(setting, func(t *testing.T) {
			repo := t.TempDir()
			dir := goModule(t, repo, "svc", "go 1.22\n")
			bin := t.TempDir()
			_, log := stubToolchain(t, bin, "go1.22.0")
			offline(t)
			toolpathtest.FirstOnPath(t, bin)
			goEnvFile(t, "GOTOOLCHAIN="+setting+"\n")
			_, err := NewToolchains(New(repo, toolpathtest.Trusted(repo))).Pin(t.Context(), dir)
			assertHolds(t, err, `sets GOTOOLCHAIN to "`+setting+`"`, "run: GOTOOLCHAIN=local go env -u GOTOOLCHAIN")
			if calls := ran(t, log); len(calls) != 0 {
				t.Fatalf("go1.22.0 ran %q", calls)
			}
		})
	}
	repo := t.TempDir()
	dir := goModule(t, repo, "svc", "go 1.22\n")
	bin := t.TempDir()
	root, _ := stubToolchain(t, bin, "go1.22.0")
	offline(t)
	toolpathtest.FirstOnPath(t, bin)
	t.Setenv("GOTOOLCHAIN", "go1.22.0")
	if got, err := NewToolchains(New(repo, toolpathtest.Trusted(repo))).Pin(t.Context(), dir); err != nil || got.Root != root {
		t.Fatalf("Pin = %+v, %v; want the user's go1.22.0", got, err)
	}
}

// The pick's answer is accepted only as exactly GOROOT and GOVERSION, an
// absolute and clean GOROOT, a release name, and a go command below it
// that lies in no folder agents can write (SR-11d). Fake go.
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
		{"a missing key", `{"GOROOT": "` + outside + `"}`, "without all of GOROOT and GOVERSION"},
		{"another key", `{"GOROOT": "` + outside + `", "GOVERSION": "go1.99.0", "CC": "x"}`, `with CC, which it was not asked for`},
		{"a key twice", `{"GOROOT": "` + outside + `", "GOROOT": "/x", "GOVERSION": "go1.99.0"}`, `with GOROOT, which it was not asked for or printed twice`},
		{"extra output", pick(outside, "go1.99.0") + "\ngo: switching", "more after its JSON object"},
		{"not JSON", "go1.99.0", "not a JSON object"},
		{"a value that is no string", `{"GOROOT": 1, "GOVERSION": "go1.99.0"}`, `the value of GOROOT: json: cannot unmarshal`},
		{"a relative path", pick("goroot", "go1.99.0"), `GOROOT "goroot", which is not an absolute path`},
		{"a newline", pick(outside+"\n/x", "go1.99.0"), "which holds a control character"},
		{"an unclean path", pick(outside+"/../x", "go1.99.0"), "which is not a clean path"},
		{"no release", pick(outside, "devel go1.27-abc"), `GOVERSION "devel go1.27-abc", which is not a Go release name`},
		{"GOROOT in the repository", pick(repo, "go1.99.0"), "has its GOROOT at " + fmt.Sprintf("%q", repo)},
		{"bin/go a link into the repository", pick(linked, "go1.99.0"), "leads through " + repo},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && tt.name == "bin/go a link into the repository" {
				t.Skip("links need privileges on Windows")
			}
			fakego.Install(t)
			answering(t, trustedAnswers(outside))
			t.Setenv(fakePick, tt.pick)
			_, err := NewToolchains(New(repo, toolpathtest.Trusted(repo))).Pin(t.Context(), outside)
			assertHolds(t, err, tt.want, "so no Go tool ran there")
		})
	}
}

// What blocks a run blocks every folder, once: the trusted go's settings
// are read once, and a go too old, or one whose settings cannot be read,
// refuses each pick with the same error (SR-11e).
func TestTheRunsChecksRefuseEveryPick(t *testing.T) {
	for _, tt := range []struct {
		name   string
		values func(map[string]string)
		want   string
	}{
		{"a go older than 1.23", func(v map[string]string) { v["GOVERSION"] = "go1.22.12" }, "is go1.22.12, older than go1.23"},
		{"a devel go", func(v map[string]string) { v["GOVERSION"] = "devel go1.27-abc" }, `reports GOVERSION "devel go1.27-abc", which is not a Go release name`},
		{"a relative module cache", func(v map[string]string) { v["GOMODCACHE"] = "mod" }, `GOMODCACHE, is "mod"`},
		{"settings go env leaves out", func(v map[string]string) { delete(v, "GOPROXY") }, "go env left GOPROXY out of its output"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, out := fakego.InstallRecording(t)
			root := t.TempDir()
			values := trustedAnswers(root)
			tt.values(values)
			answering(t, values)
			t.Setenv(fakePick, `{"GOROOT": "`+root+`", "GOVERSION": "go1.99.0"}`)
			toolchains := NewToolchains(New(root, toolpathtest.Trusted()))
			_, first := toolchains.Pin(t.Context(), filepath.Join(root, "a"))
			if err := os.Remove(out); err != nil {
				t.Fatal(err)
			}
			_, second := toolchains.Pin(t.Context(), filepath.Join(root, "b"))
			assertHolds(t, first, tt.want)
			if second == nil || second.Error() != first.Error() {
				t.Fatalf("the second pick: %v; want the first's error", second)
			}
			if _, err := os.Stat(out); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("go ran again for the second folder: %v", err)
			}
		})
	}
}

// A pick that fails without naming a toolchain blocks with go's own error.
func TestAPickThatFailsOtherwiseQuotesGo(t *testing.T) {
	fakego.Install(t)
	root := t.TempDir()
	answering(t, trustedAnswers(root))
	t.Setenv(fakePickFails, "go: errors parsing go.mod:\n\x1b[31mgo.mod:1: unknown directive\n")
	_, err := NewToolchains(New(root, toolpathtest.Trusted())).Pin(t.Context(), root)
	assertHolds(t, err, "go env, asked which Go toolchain to run in", `go: errors parsing go.mod:\n\x1b[31mgo.mod:1: unknown directive`)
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

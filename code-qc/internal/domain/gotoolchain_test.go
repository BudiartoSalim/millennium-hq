package domain

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Releases order as the go command orders them, and only release names
// parse.
func TestGoReleaseOrder(t *testing.T) {
	ordered := []string{"go1.9", "go1.21", "go1.21beta1", "go1.21beta2", "go1.21rc1", "go1.21rc2", "go1.21.0", "go1.21.1", "go1.21.10", "go1.22", "go1.100"}
	for i, name := range ordered {
		r, ok := parseGoRelease(name)
		if !ok {
			t.Fatalf("%s does not parse", name)
		}
		for _, later := range ordered[i+1:] {
			l, _ := parseGoRelease(later)
			if !r.older(l) || l.older(r) {
				t.Errorf("%s is not older than %s", name, later)
			}
		}
		if r.older(r) {
			t.Errorf("%s is older than itself", name)
		}
	}
	for _, name := range []string{"", "go1", "go2.0", "go1.21.0-rc", "go1.01", "go1.21.01", "go1.21rc0", "go1.21alpha1", "devel go1.22-abc", "go1.21.0 X:nocoverageredesign", "go1.1234567", " go1.21", "go1.21.0\n"} {
		if _, ok := parseGoRelease(name); ok {
			t.Errorf("%q parses as a release", name)
		}
	}
}

// A toolchain name is a release name, optionally followed by a suffix after
// '-', a space or a tab, as the go command reads it (gover.FromToolchain):
// only the release counts (CR-1). What is no release at all is none.
func TestParseGoToolchain(t *testing.T) {
	for _, tt := range []struct{ name, release string }{
		{"go1.23.4", "go1.23.4"},
		{"go1.23.4-bigcorp", "go1.23.4"},
		{"go1.24.1 X:boringcrypto", "go1.24.1"},
		{"go1.23.6 (Red Hat 1.23.6-1.el9_6)", "go1.23.6"},
		{"go1.25rc1\tX:nocoverageredesign", "go1.25rc1"},
		{"go1.21.0-", "go1.21.0"},
		{"go1.22-\x1b[31m", "go1.22"},
	} {
		r, release, ok := parseGoToolchain(tt.name)
		want, _ := parseGoRelease(tt.release)
		if !ok || release != tt.release || r != want {
			t.Errorf("parseGoToolchain(%q) = %+v, %q, %v; want the release %s", tt.name, r, release, ok, tt.release)
		}
	}
	for _, name := range []string{"", "go1", "go1-bigcorp", "devel go1.27-abc", "devel +abc", " go1.23.4", "-go1.23.4", "go1.23.4/x", `go1.23.4-a\b`, "go1.23.4\n", "gccgo-go1.23", "mygo"} {
		if _, _, ok := parseGoToolchain(name); ok {
			t.Errorf("%q parses as a toolchain name", name)
		}
	}
}

// The trusted go must be a release, go1.23 or newer, a suffix aside
// (SR-11e, CR-1).
func TestGoTrustedProblem(t *testing.T) {
	tests := []struct {
		version string
		want    string
	}{
		{"go1.23", ""},
		{"go1.23rc1", ""},
		{"go1.26.10", ""},
		{"go1.22.12", "is go1.22.12, older than go1.23, the oldest the engine picks Go toolchains with"},
		{"go1.23beta1", ""},
		{"go1.22rc1", "is go1.22rc1, older than go1.23"},
		{"devel go1.27-abc\n", `reports GOVERSION "devel go1.27-abc\n", which is not a Go release name`},
		{"go1.23.4-bigcorp", ""},
		{"go1.24.1 X:boringcrypto", ""},
		{"go1.23.6 (Red Hat 1.23.6-1.el9_6)", ""},
		{"go1.22.5-bigcorp\x1b[31m", `is "go1.22.5-bigcorp\x1b[31m", older than go1.23`},
		{"go1", "which is not a Go release name"},
		{"go1.23/x", "which is not a Go release name"},
	}
	for _, tt := range tests {
		t.Run(tt.version, func(t *testing.T) {
			message, blocks := GoTrustedProblem(tt.version)
			if blocks != (tt.want != "") || !strings.Contains(message, tt.want) {
				t.Fatalf("GoTrustedProblem(%q) = %q, %v; want %q", tt.version, message, blocks, tt.want)
			}
			if blocks && !strings.Contains(message, "install") {
				t.Errorf("%q says no fix", message)
			}
		})
	}
}

// A GOTOOLCHAIN in the GOENV file that picks an older toolchain, or one
// that cannot be compared, blocks with the offline fix (U-8).
func TestGoToolchainDowngrade(t *testing.T) {
	tests := []struct {
		file, trusted string
		want          string
	}{
		{"", "go1.26.10", ""},
		{"+auto", "go1.26.10", ""},
		{"local", "go1.26.10", ""},
		{"auto", "go1.26.10", ""},
		{"path", "go1.26.10", ""},
		{"go1.26.10", "go1.26.10", ""},
		{"go1.27.0+auto", "go1.26.10", ""},
		{"go1.26.9", "go1.26.10", `sets GOTOOLCHAIN to "go1.26.9", which picks go1.26.9, older than the go command on PATH (go1.26.10)`},
		{"go1.22.0+auto", "go1.26.10", `which picks go1.22.0, older`},
		{"go1.22.0+path", "go1.26.10", `which picks go1.22.0, older`},
		{"go1.26rc1", "go1.26.0", `which picks go1.26rc1, older`},
		{"mygo", "go1.26.10", "which names a toolchain that is not a Go release"},
		{"go1.99.0", "devel go1.27-abc", `which picks go1.99.0, older than the go command on PATH ("devel go1.27-abc")`},
		{"go1.26.9", "go1.26.10-bigcorp", `which picks go1.26.9, older than the go command on PATH ("go1.26.10-bigcorp")`},
		{"go1.26.10-bigcorp", "go1.26.10 X:boringcrypto", ""},
		{"go1.27.0-bigcorp+auto", "go1.26.10", ""},
		{"go1.22.0-bigcorp+path", "go1.26.10", `which picks "go1.22.0-bigcorp", older`},
		{"go1.22.0/x", "go1.26.10", "which names a toolchain that is not a Go release"},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			message, blocks := GoToolchainDowngrade(tt.file, tt.trusted)
			if blocks != (tt.want != "") || !strings.Contains(message, tt.want) {
				t.Fatalf("GoToolchainDowngrade(%q, %q) = %q, %v; want %q", tt.file, tt.trusted, message, blocks, tt.want)
			}
			if blocks && !strings.HasSuffix(message, "run: GOTOOLCHAIN=local go env -u GOTOOLCHAIN") {
				t.Errorf("%q does not end with the offline fix", message)
			}
		})
	}
}

// A GOTOOLCHAIN asks for a toolchain only by naming it as its minimum.
func TestGoToolchainNames(t *testing.T) {
	for _, tt := range []struct {
		value string
		want  bool
	}{
		{"go1.99.0", true}, {"go1.99.0+auto", true}, {"go1.99.0+path", true},
		{"go1.99.1", false}, {"auto", false}, {"local", false}, {"", false}, {"go1.99.0x", false},
	} {
		if got := GoToolchainNames(tt.value, "go1.99.0"); got != tt.want {
			t.Errorf("GoToolchainNames(%q) = %v, want %v", tt.value, got, tt.want)
		}
	}
}

// The pick always checks a toolchain against sum.golang.org: GOSUMDB is
// kept only when it names it, and a single file:// GOPROXY, which would
// skip the check, gets ",off" (SR-11c, T-16a, T-16b).
func TestGoVerificationFor(t *testing.T) {
	tests := []struct {
		name, sumDB, proxy string
		want               GoVerification
	}{
		{"the defaults", "sum.golang.org", "https://proxy.golang.org,direct", GoVerification{"sum.golang.org", "https://proxy.golang.org,direct"}},
		{"off", "off", "https://proxy.golang.org", GoVerification{"sum.golang.org", "https://proxy.golang.org"}},
		{"empty", "", "direct", GoVerification{"sum.golang.org", "direct"}},
		{"another database", "sum.example.com+abc+key https://sum.example.com", "direct", GoVerification{"sum.golang.org", "direct"}},
		{"a mirror", "sum.golang.org https://mirror.example.com", "direct", GoVerification{"sum.golang.org https://mirror.example.com", "direct"}},
		{"the google.cn alias", "sum.golang.google.cn", "direct", GoVerification{"sum.golang.google.cn", "direct"}},
		{"the verifier key", sumGolangOrgVerifier + " https://m.example.com", "direct", GoVerification{sumGolangOrgVerifier + " https://m.example.com", "direct"}},
		{"a name that only starts like it", "sum.golang.org.evil.example", "direct", GoVerification{"sum.golang.org", "direct"}},
		{"a single file proxy", "off", "file:///srv/proxy", GoVerification{"sum.golang.org", "file:///srv/proxy,off"}},
		{"a file proxy and another", "off", "file:///srv/proxy,https://proxy.golang.org", GoVerification{"sum.golang.org", "file:///srv/proxy,https://proxy.golang.org"}},
		{"another and a file proxy", "off", "https://p.example.com|file:///srv/proxy", GoVerification{"sum.golang.org", "https://p.example.com|file:///srv/proxy"}},
		{"no proxy", "sum.golang.org", "", GoVerification{"sum.golang.org", "off"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := GoVerificationFor(tt.sumDB, tt.proxy); got != tt.want {
				t.Fatalf("GoVerificationFor(%q, %q) = %+v, want %+v", tt.sumDB, tt.proxy, got, tt.want)
			}
		})
	}
}

// The pick's GOROOT must be absolute, clean and without control
// characters, and its GOVERSION a release name (SR-11d).
func TestGoToolchainProblem(t *testing.T) {
	root := absoluteGoRoot()
	tests := []struct {
		name      string
		toolchain GoToolchain
		want      string
	}{
		{"fine", GoToolchain{Root: root, Version: "go1.99.0"}, ""},
		{"relative", GoToolchain{Root: "go", Version: "go1.99.0"}, `reports GOROOT "go", which is not an absolute path`},
		{"rooted without a drive", GoToolchain{Root: `\opt\go`, Version: "go1.99.0"}, `reports GOROOT "\\opt\\go", which is not an absolute path`},
		{"a newline", GoToolchain{Root: root + "\n", Version: "go1.99.0"}, `which holds a control character`},
		{"not clean", GoToolchain{Root: root + string(filepath.Separator), Version: "go1.99.0"}, "which is not a clean path"},
		{"a release with experiments", GoToolchain{Root: root, Version: "go1.99.0 X:boringcrypto"}, ""},
		{"a vendor's release", GoToolchain{Root: root, Version: "go1.99.0-bigcorp"}, ""},
		{"no release", GoToolchain{Root: root, Version: "devel go1.99-abc"}, `reports GOVERSION "devel go1.99-abc", which is not a Go release name`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message, blocks := GoToolchainProblem(tt.toolchain, "/repo/svc")
			if blocks != (tt.want != "") || !strings.Contains(message, tt.want) {
				t.Fatalf("GoToolchainProblem(%+v) = %q, %v; want %q", tt.toolchain, message, blocks, tt.want)
			}
			if blocks && !strings.Contains(message, `picked for "/repo/svc"`) {
				t.Errorf("%q does not name the folder", message)
			}
		})
	}
}

// absoluteGoRoot is an absolute GOROOT on this OS: /opt/go, and on
// Windows C:\opt\go, since a path there is absolute only with its drive.
func absoluteGoRoot() string {
	root := filepath.FromSlash("/opt/go")
	if runtime.GOOS == "windows" {
		return "C:" + root
	}
	return root
}

// A picked go command the engine does not run is named with its folder,
// version, GOROOT and the reason, and the fix installs that version.
func TestGoToolchainUntrusted(t *testing.T) {
	toolchain := GoToolchain{Root: "/repo/goroot", Version: "go1.99.0", Command: "/repo/goroot/bin/go"}
	message := GoToolchainUntrusted(toolchain, "/repo/svc", errors.New("its path leads through /repo"))
	for _, want := range []string{`picked for "/repo/svc", "go1.99.0", has its GOROOT at "/repo/goroot"`, `go command "/repo/goroot/bin/go": its path leads through /repo`, "go install golang.org/dl/go1.99.0@latest && go1.99.0 download"} {
		if !strings.Contains(message, want) {
			t.Errorf("%q does not hold %q", message, want)
		}
	}
	toolchain.Version = "devel"
	if message := GoToolchainUntrusted(toolchain, "/repo/svc", errors.New("x")); !strings.Contains(message, "golang.org/dl/go1.X@latest") {
		t.Errorf("%q does not hold the placeholder", message)
	}
	toolchain.Version = "go1.99.0-bigcorp"
	if message := GoToolchainUntrusted(toolchain, "/repo/svc", errors.New("x")); !strings.Contains(message, "go install golang.org/dl/go1.99.0@latest && go1.99.0 download") {
		t.Errorf("%q does not install the release of a vendor's toolchain", message)
	}
}

// The toolchain a failed switch wanted is read from go's output, whatever
// way it failed.
func TestGoToolchainWanted(t *testing.T) {
	for _, tt := range []struct{ output, want string }{
		{"go: downloading go1.99.0 (linux/amd64)\ngo: download go1.99.0 for linux/amd64: toolchain not available", "go1.99.0"},
		{`go: cannot find "go1.99.0" in PATH`, "go1.99.0"},
		{"go: download go1.99rc1 for linux/amd64: toolchain not available", "go1.99rc1"},
		{"go: golang.org/toolchain@v0.0.1-go1.99.0.linux-amd64: verifying module: ...\ngo: downloading go1.99.0", "go1.99.0"},
		{"go: errors parsing go.mod", ""},
		{"go: downloading example.com/m v1.0.0", ""},
	} {
		got, ok := GoToolchainWanted(tt.output)
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("GoToolchainWanted(%q) = %q, %v; want %q", tt.output, got, ok, tt.want)
		}
	}
}

// Another failure quotes go, escaped.
func TestGoPickFailed(t *testing.T) {
	message := GoPickFailed("/repo/svc", errors.New("go env could not run: \x1b[31mboom\n"))
	if want := `go env, asked which Go toolchain to run in "/repo/svc": "go env could not run: \x1b[31mboom\n"; so no Go tool ran there`; message != want {
		t.Fatalf("GoPickFailed = %q, want %q", message, want)
	}
}

// A pick that gave no answer says where, the folder quoted and shortened,
// and stays the error that says why, so a timeout is still one.
func TestGoPickNoAnswer(t *testing.T) {
	why := context.DeadlineExceeded
	folder := "/repo/\x1b" + strings.Repeat("s", 300)
	err := GoPickNoAnswer(folder, why)
	want := `go env, asked which Go toolchain to run in "/repo/\x1b` + strings.Repeat("s", 193) + `"...: context deadline exceeded; so no Go tool ran there`
	if err.Error() != want {
		t.Fatalf("GoPickNoAnswer =\n%q\nwant\n%q", err.Error(), want)
	}
	if !errors.Is(err, why) {
		t.Fatalf("GoPickNoAnswer(%v) does not wrap it", why)
	}
}

// GOMODCACHE comes from the environment before the GOENV file, and from
// GOMODCACHE before GOPATH; a file's GOMODCACHE that is its GOPATH's
// pkg/mod comes from GOPATH.
func TestGoModCacheOriginOf(t *testing.T) {
	def := filepath.Join(string(filepath.Separator)+"home", "u", "go")
	defCache := filepath.Join(def, "pkg", "mod")
	unset := func(name, value string) GoEnvSetting { return GoEnvSetting{Name: name, File: value, Default: value} }
	set := func(name, value, dflt string) GoEnvSetting {
		return GoEnvSetting{Name: name, File: value, Default: dflt}
	}
	planted := filepath.Join(string(filepath.Separator)+"repo", "gopath")
	tests := []struct {
		name                string
		envModCache, envGoP string
		modCache, goPath    GoEnvSetting
		want                GoModCacheOrigin
	}{
		{"defaults", "", "", unset("GOMODCACHE", defCache), unset("GOPATH", def), GoModCacheDefault},
		{"the environment's GOMODCACHE", "/x", "", unset("GOMODCACHE", defCache), unset("GOPATH", def), GoModCacheEnvironment},
		{"the environment's GOMODCACHE over the file's", "/x", "", set("GOMODCACHE", "/y", defCache), unset("GOPATH", def), GoModCacheEnvironment},
		{"the file's GOMODCACHE", "", "", set("GOMODCACHE", "/y", defCache), unset("GOPATH", def), GoModCacheGoEnvFile},
		{"the file's GOMODCACHE over the environment's GOPATH", "", "/p", set("GOMODCACHE", "/y", defCache), unset("GOPATH", def), GoModCacheGoEnvFile},
		{"the environment's GOPATH", "", "/p", unset("GOMODCACHE", defCache), unset("GOPATH", def), GoModCacheEnvironmentGoPath},
		{"the file's GOPATH", "", "", set("GOMODCACHE", filepath.Join(planted, "pkg", "mod"), defCache), set("GOPATH", planted+string(filepath.ListSeparator)+"/other", def), GoModCacheGoEnvFileGoPath},
		{"the file's GOPATH and GOMODCACHE", "", "", set("GOMODCACHE", "/y", defCache), set("GOPATH", planted, def), GoModCacheGoEnvFile},
		{"the file empties GOPATH", "", "", set("GOMODCACHE", "", defCache), set("GOPATH", "", def), GoModCacheGoEnvFile},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := GoModCacheOriginOf(tt.envModCache, tt.envGoP, tt.modCache, tt.goPath); got != tt.want {
				t.Fatalf("GoModCacheOriginOf = %q, want %q", got, tt.want)
			}
		})
	}
}

// The refusal names the module cache, where it was set and how to move it
// (SR-11b).
func TestGoModCacheRefused(t *testing.T) {
	tests := []struct {
		origin    GoModCacheOrigin
		where     string
		fix       string
		forbidden string
	}{
		{GoModCacheEnvironment, "(set in the environment)", "set GOMODCACHE to a folder outside the repository, or unset it", "GOPATH"},
		{GoModCacheGoEnvFile, "(set in the GOENV file (go env -w))", "run: go env -w GOMODCACHE=<a folder outside the repository>, or go env -u GOMODCACHE", "GOPATH"},
		{GoModCacheEnvironmentGoPath, "(GOPATH's pkg/mod, GOPATH set in the environment)", "set GOPATH, or GOMODCACHE, to a folder outside the repository", "GOENV"},
		{GoModCacheGoEnvFileGoPath, "(GOPATH's pkg/mod, GOPATH set in the GOENV file (go env -w))", "or go env -u GOPATH", "in the environment"},
		{GoModCacheDefault, "(GOPATH's pkg/mod, GOPATH at its default, $HOME/go)", "set GOMODCACHE to a folder outside the repository (go env -w GOMODCACHE=<folder>)", "GOENV"},
	}
	for _, tt := range tests {
		t.Run(string(tt.origin), func(t *testing.T) {
			message := GoModCacheRefused("/repo/mod\n", "it lies in /repo", tt.origin)
			assertHoldsAll(t, message, `the module cache, GOMODCACHE, is "/repo/mod\n" `+tt.where, "and it lies in /repo, so no Go tool ran", "planted", tt.fix)
			if strings.Contains(message, tt.forbidden) {
				t.Errorf("%q names %q", message, tt.forbidden)
			}
		})
	}
}

// A pick whose answer cannot be read names the folder and shows what go
// env printed, each quoted, escaped and shortened by the message itself,
// and says why as it is.
func TestGoPickUnreadable(t *testing.T) {
	message := GoPickUnreadable("/repo/\x1bsvc", "{\x1b[31m"+strings.Repeat("\u00e9", 700), "it is not a JSON object")
	want := `go env, asked which Go toolchain to run in "/repo/\x1bsvc", printed "{\x1b[31m` + strings.Repeat(`\u00e9`, 594) + `"...: it is not a JSON object; so no Go tool ran there`
	if message != want {
		t.Fatalf("GoPickUnreadable = %q, want %q", message, want)
	}
}

// Where GOMODCACHE was set cannot be told: the refusal says so, with why.
func TestGoModCacheRefusedFromUnknown(t *testing.T) {
	message := GoModCacheRefusedFromUnknown("/repo/mod\n", "it lies in /repo", errors.New("go env could not run"))
	assertHoldsAll(t, message, `the module cache, GOMODCACHE, is "/repo/mod\n", and it lies in /repo, so no Go tool ran; where it was set cannot be told: go env could not run`)
}

// assertHoldsAll fails the test for each of wants message does not hold.
func assertHoldsAll(t *testing.T, message string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(message, want) {
			t.Errorf("%q does not hold %q", message, want)
		}
	}
}

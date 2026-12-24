package domain

import (
	"strings"
	"testing"
)

// A run is made only of a trusted go the engine picks toolchains with and
// a GOENV file GOTOOLCHAIN that picks no older one; the zero run is none,
// and a made one gives what a pick needs (MR-1).
func TestNewGoRun(t *testing.T) {
	trusted := GoTrusted{Version: "go1.26.10", SumDB: "off", Proxy: "file:///srv/proxy"}
	for _, tt := range []struct {
		name    string
		trusted GoTrusted
		file    string
		want    string
	}{
		{"too old", GoTrusted{Version: "go1.22.12"}, "auto", "is go1.22.12, older than go1.23"},
		{"no release", GoTrusted{Version: "devel go1.27-abc"}, "auto", "which is not a Go release name"},
		{"no version", GoTrusted{}, "auto", "which is not a Go release name"},
		{"an older GOTOOLCHAIN in the file", trusted, "go1.22.0+auto", "run: GOTOOLCHAIN=local go env -u GOTOOLCHAIN"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			run, message, refused := NewGoRun(tt.trusted, tt.file)
			if !refused || !strings.Contains(message, tt.want) || run.Checked() {
				t.Fatalf("NewGoRun = %+v, %q, %v; want it refused with %q", run, message, refused, tt.want)
			}
		})
	}
	if (GoRun{}).Checked() {
		t.Fatal("the zero run is checked")
	}
	run, message, refused := NewGoRun(trusted, "go1.27.0+auto")
	if refused || !run.Checked() {
		t.Fatalf("NewGoRun = %+v, %q; want a checked run", run, message)
	}
	if got, want := run.Verification(), (GoVerification{SumDB: "sum.golang.org", Proxy: "file:///srv/proxy,off"}); got != want {
		t.Errorf("Verification = %+v, want %+v", got, want)
	}
	if run.FileToolchain() != "go1.27.0+auto" || run.GoToolchain("") != "go1.27.0+auto" || run.GoToolchain("path") != "path" {
		t.Errorf("FileToolchain = %q, GoToolchain(\"\") = %q, GoToolchain(path) = %q; want the file's, the file's, path", run.FileToolchain(), run.GoToolchain(""), run.GoToolchain("path"))
	}
}

// Only path and a name with +path keep the go command from downloading.
func TestGoToolchainSourceOf(t *testing.T) {
	for value, want := range map[string]GoToolchainSource{
		"path": GoToolchainPathOnly, "go1.99.0+path": GoToolchainPathOnly, "local+path": GoToolchainPathOnly,
		"auto": GoToolchainPathOrDownload, "go1.99.0+auto": GoToolchainPathOrDownload, "go1.99.0": GoToolchainPathOrDownload,
		"": GoToolchainPathOrDownload, "local": GoToolchainPathOrDownload, "pathx": GoToolchainPathOrDownload,
	} {
		if got := GoToolchainSourceOf(value); got != want {
			t.Errorf("GoToolchainSourceOf(%q) = %q, want %q", value, got, want)
		}
	}
}

// No verified toolchain: the message names the version, who asked, the
// folder, go's output, shortened, and the three fixes (SR-11f).
func TestGoUnavailableMessage(t *testing.T) {
	output := "go: download go1.99.0: verifying module: " + strings.Repeat("x", 2*maxGoOutputShown) + "\n"
	message := GoUnavailable{Version: "go1.99.0", AskedBy: `go.mod, at "/repo/svc/go.mod",`, Folder: "/repo/svc", Output: output, Source: GoToolchainPathOrDownload}.Message()
	assertHoldsAll(t, message,
		`Go toolchain go1.99.0, which go.mod, at "/repo/svc/go.mod", asks for, cannot be had verified for "/repo/svc"`,
		`"go: download go1.99.0: verifying module: xxx`, `xxx"...`,
		"go online once", "go install golang.org/dl/go1.99.0@latest && go1.99.0 download", `GOSUMDB="sum.golang.org https://<mirror>"`)
	if strings.Count(message, "x") > maxGoOutputShown+10 {
		t.Errorf("the message shows all of go's output: %d characters", len(message))
	}
	if strings.Contains(message, "on PATH, at") {
		t.Errorf("%q names a copy on PATH, though there is none", message)
	}
}

// With GOTOOLCHAIN in path mode the go command never downloads, so going
// online and a mirror fix nothing; a copy on PATH the engine does not run
// is named, with where and why (QT-1, AC-8).
func TestGoUnavailableOnPathOnly(t *testing.T) {
	message := GoUnavailable{
		Version: "go1.99.9", AskedBy: `go.mod, at "/repo/go.mod",`, Folder: "/repo", Output: `go: cannot find "go1.99.9" in PATH`,
		Source: GoToolchainPathOnly, Ignored: "/repo/.venv/bin/go1.99.9\n", IgnoredWhy: "its path leads through /repo, where agents can write",
	}.Message()
	assertHoldsAll(t, message,
		`The copy of go1.99.9 on PATH, at "/repo/.venv/bin/go1.99.9\n", does not run: its path leads through /repo, where agents can write.`,
		"GOTOOLCHAIN has the go command look for one on PATH only, never download it",
		"install it outside the repository, in a folder on PATH: go install golang.org/dl/go1.99.9@latest && go1.99.9 download")
	for _, absent := range []string{"online", "GOSUMDB"} {
		if strings.Contains(message, absent) {
			t.Errorf("%q offers %q, which cannot help in path mode", message, absent)
		}
	}
}

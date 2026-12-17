package domain

import (
	"fmt"
	"strings"
)

// GoTrusted is what the trusted go command, the first go on PATH that lies
// in no folder agents can write, reports with GOTOOLCHAIN=local: its
// GOVERSION, and the GOSUMDB and GOPROXY a pick starts from (see
// GoVerificationFor).
type GoTrusted struct {
	Version, SumDB, Proxy string
}

// GoRun is the trusted go of a run whose checks that hold for every folder
// passed, which the gates' Go preflight makes once per run (MR-1): the
// trusted go is a release, GoTrustedMinimum or newer, its module cache lies
// in no folder agents can write, and the GOENV file's GOTOOLCHAIN picks no
// older toolchain. Picking a folder's toolchain takes one, so no pick runs
// before those checks; the zero GoRun is no such run.
type GoRun struct {
	trusted       GoTrusted
	fileToolchain string
}

// NewGoRun is the run of the trusted go trusted, whose module cache the
// caller checked, and of fileToolchain, the GOTOOLCHAIN the GOENV file
// sets, or $GOROOT/go.env's where it sets none. It is refused, with the
// message, when the trusted go is not one the engine picks toolchains with
// (GoTrustedProblem) or the file's GOTOOLCHAIN picks an older toolchain
// (GoToolchainDowngrade).
func NewGoRun(trusted GoTrusted, fileToolchain string) (run GoRun, message string, refused bool) {
	if message, refused := GoTrustedProblem(trusted.Version); refused {
		return GoRun{}, message, true
	}
	if message, refused := GoToolchainDowngrade(fileToolchain, trusted.Version); refused {
		return GoRun{}, message, true
	}
	return GoRun{trusted: trusted, fileToolchain: fileToolchain}, "", false
}

// Checked reports whether r is a run whose checks passed: false for the
// zero GoRun.
func (r GoRun) Checked() bool { return r.trusted.Version != "" }

// Verification is the GOSUMDB and GOPROXY a pick runs with.
func (r GoRun) Verification() GoVerification {
	return GoVerificationFor(r.trusted.SumDB, r.trusted.Proxy)
}

// FileToolchain is the GOTOOLCHAIN the GOENV file sets, or
// $GOROOT/go.env's where it sets none.
func (r GoRun) FileToolchain() string { return r.fileToolchain }

// GoToolchain is the GOTOOLCHAIN the go command runs with, given the
// environment's value: that one when it is set, the file's otherwise.
func (r GoRun) GoToolchain(environment string) string {
	if environment != "" {
		return environment
	}
	return r.fileToolchain
}

// GoToolchainSource is how GOTOOLCHAIN lets the go command get a toolchain
// it does not have.
type GoToolchainSource string

// The ways: from PATH or, when none is there, by a download (auto, a
// toolchain name, or one with +auto), or from PATH only (path, or a name
// with +path), which never downloads.
const (
	GoToolchainPathOrDownload GoToolchainSource = "auto"
	GoToolchainPathOnly       GoToolchainSource = "path"
)

// GoToolchainSourceOf is the GoToolchainSource of a GOTOOLCHAIN value, read
// as the go command reads it.
func GoToolchainSourceOf(value string) GoToolchainSource {
	if _, mode, _ := strings.Cut(value, "+"); value == "path" || mode == "path" {
		return GoToolchainPathOnly
	}
	return GoToolchainPathOrDownload
}

// GoUnavailable is a toolchain no verified copy of which the pick could
// have (SR-11f).
type GoUnavailable struct {
	// Version is the toolchain, a release name; AskedBy who asked for it
	// (go.mod, go.work or GOTOOLCHAIN, and where); Folder the folder; and
	// Output what the go command said.
	Version, AskedBy, Folder, Output string
	// Source is how GOTOOLCHAIN let the go command get it.
	Source GoToolchainSource
	// Ignored, when not empty, is where a copy of Version on PATH lies that
	// the engine does not run, and IgnoredWhy says why (AC-8).
	Ignored, IgnoredWhy string
}

// Message names the toolchain, who asked for it, the folder, what the go
// command said, a copy on PATH the engine does not run, and the fixes:
// going online and a checksum database mirror only when GOTOOLCHAIN lets
// the go command download it.
func (u GoUnavailable) Message() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Go toolchain %s, which %s asks for, cannot be had verified for %s, so no Go tool ran there: %s. ",
		u.Version, u.AskedBy, goShown(u.Folder), QuoteUntrusted(strings.TrimSpace(u.Output), maxGoOutputShown))
	if u.Ignored != "" {
		fmt.Fprintf(&b, "The copy of %s on PATH, at %s, does not run: %s. ", u.Version, goShown(u.Ignored), u.IgnoredWhy)
	}
	install := fmt.Sprintf("install it outside the repository, in a folder on PATH: go install golang.org/dl/%[1]s@latest && %[1]s download", u.Version)
	if u.Source == GoToolchainPathOnly {
		fmt.Fprintf(&b, "The engine runs a toolchain only from outside the repository, and GOTOOLCHAIN has the go command look for one on PATH only, "+
			"never download it. To fix it: %s", install)
		return b.String()
	}
	fmt.Fprintf(&b, "The engine runs a toolchain only from outside the repository, and downloads one only with its checksum checked against sum.golang.org. To fix it: "+
		"go online once, so the go command downloads it and checks it; or %s; "+
		"or, without access to sum.golang.org, point GOSUMDB at a mirror of it: GOSUMDB=\"sum.golang.org https://<mirror>\"", install)
	return b.String()
}

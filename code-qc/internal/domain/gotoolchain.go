package domain

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// GoToolchain is the Go toolchain the engine runs go vet, go test and go
// env from in one folder: the one the trusted go picked there (go.mod's go
// and toolchain lines, go.work's, or GOTOOLCHAIN), pinned so it switches to
// no other.
type GoToolchain struct {
	// Root is its GOROOT, and Version its GOVERSION, as the pick reported
	// them.
	Root, Version string
	// Command is the absolute path of its go command: bin/go below Root,
	// bin\go.exe on Windows.
	Command string
}

// GoTrustedMinimum is the oldest trusted go the engine picks toolchains
// with: the pick relies on how Go 1.23 and later select and verify them.
const GoTrustedMinimum = "go1.23"

// goReleasePattern is a Go release name as GOVERSION gives it: go1.N, go1.N.P,
// go1.NrcK or go1.NbetaK, with numbers of at most six digits.
var goReleasePattern = regexp.MustCompile(`^go1\.(0|[1-9][0-9]{0,5})(?:\.(0|[1-9][0-9]{0,5})|(beta|rc)([1-9][0-9]{0,5}))?$`)

// goRelease is a Go release, ordered as the go command orders them:
// go1.21 < go1.21beta1 < go1.21rc1 < go1.21.0 < go1.21.1.
type goRelease struct {
	minor, stage, number int
}

// The stages of a release, in order.
const (
	stageLanguage = iota
	stageBeta
	stageRC
	stagePatch
)

// parseGoRelease reads a release name; false when name is not one.
func parseGoRelease(name string) (goRelease, bool) {
	m := goReleasePattern.FindStringSubmatch(name)
	if m == nil {
		return goRelease{}, false
	}
	minor, _ := strconv.Atoi(m[1]) // the pattern allows only digits, at most six
	switch {
	case m[2] != "":
		patch, _ := strconv.Atoi(m[2])
		return goRelease{minor: minor, stage: stagePatch, number: patch}, true
	case m[3] == "beta":
		n, _ := strconv.Atoi(m[4])
		return goRelease{minor: minor, stage: stageBeta, number: n}, true
	case m[3] == "rc":
		n, _ := strconv.Atoi(m[4])
		return goRelease{minor: minor, stage: stageRC, number: n}, true
	}
	return goRelease{minor: minor, stage: stageLanguage}, true
}

// parseGoToolchain reads a Go toolchain name as the go command does
// (gover.FromToolchain): a release name, optionally followed by a suffix
// after '-', a space or a tab, which a vendor's or a distribution's build
// adds ("go1.23.4-bigcorp", "go1.24.1 X:boringcrypto"). Only the release
// counts, and release is its name; a name that holds a path separator is
// none, as the go command reads it.
func parseGoToolchain(name string) (r goRelease, release string, ok bool) {
	if strings.ContainsAny(name, `/\`) {
		return goRelease{}, "", false
	}
	release = name
	if i := strings.IndexAny(name, " \t-"); i >= 0 {
		release = name[:i]
	}
	r, ok = parseGoRelease(release)
	return r, release, ok
}

// goVersionShown is a toolchain name as a message shows it: as it is when
// it is a release name, quoted and escaped when it has a suffix, which may
// hold anything.
func goVersionShown(name string) string {
	if _, ok := parseGoRelease(name); ok {
		return name
	}
	return goShown(name)
}

// older reports whether r comes before other.
func (r goRelease) older(other goRelease) bool {
	if r.minor != other.minor {
		return r.minor < other.minor
	}
	if r.stage != other.stage {
		return r.stage < other.stage
	}
	return r.number < other.number
}

// GoTrustedProblem is the message of a trusted go the engine cannot pick
// toolchains with: one whose GOVERSION is no release name, a suffix aside
// (see parseGoToolchain), or one older than GoTrustedMinimum. False when
// it can.
func GoTrustedProblem(version string) (string, bool) {
	release, _, ok := parseGoToolchain(version)
	minimum, _ := parseGoRelease(GoTrustedMinimum)
	switch {
	case !ok:
		return fmt.Sprintf("the go command on PATH reports GOVERSION %s, which is not a Go release name, so the engine cannot tell whether it picks Go toolchains safely, and no Go tool ran; "+
			"install a Go release, %s or newer, outside the repository, in a folder on PATH", goShown(version), GoTrustedMinimum), true
	case release.older(minimum):
		return fmt.Sprintf("the go command on PATH is %s, older than %s, the oldest the engine picks Go toolchains with, so no Go tool ran; "+
			"install Go %s or newer outside the repository, in a folder on PATH", goVersionShown(version), GoTrustedMinimum, GoTrustedMinimum), true
	}
	return "", false
}

// goToolchainMinimum is the toolchain a GOTOOLCHAIN value names, before
// any +auto or +path: "go1.22.0" for "go1.22.0+auto", its release read as
// parseGoToolchain does. named is false for local, auto, path and none,
// which name none; ok is false for a value that names something that is
// not a release name.
func goToolchainMinimum(value string) (release goRelease, name string, named, ok bool) {
	name, _, _ = strings.Cut(value, "+")
	if name == "" || name == "local" || name == "auto" || name == "path" {
		return goRelease{}, "", false, true
	}
	release, _, ok = parseGoToolchain(name)
	return release, name, true, ok
}

// GoToolchainDowngrade is the message of a GOTOOLCHAIN in the GOENV file
// that picks a toolchain older than the trusted go, trusted its GOVERSION,
// or one the engine cannot compare, either name not a release (the run
// checks trusted first, GoTrustedProblem): an older genuine release can lack fixes
// for bugs that let a repository's code run while go builds it (U-8). The
// fix sets GOTOOLCHAIN=local, since a bare `go env -u` would itself switch
// to the toolchain the file names. False when the value names none, or one
// at least as new.
func GoToolchainDowngrade(file, trusted string) (string, bool) {
	release, name, named, ok := goToolchainMinimum(file)
	current, _, known := parseGoToolchain(trusted)
	if !named || ok && known && !release.older(current) {
		return "", false
	}
	why := fmt.Sprintf("which picks %s, older than the go command on PATH (%s)", goVersionShown(name), goVersionShown(trusted))
	if !ok {
		why = "which names a toolchain that is not a Go release, so the engine cannot tell whether it is older than the go command on PATH"
	}
	return fmt.Sprintf("the GOENV file (go env -w) sets GOTOOLCHAIN to %s, %s, so no Go tool ran: an older toolchain can lack the fixes of bugs that let a repository's code run while go builds it, "+
		"and an agent could have written the file. If you chose it, set GOTOOLCHAIN in the environment, which the engine leaves to you; to remove it from the file, run: "+
		"GOTOOLCHAIN=local go env -u GOTOOLCHAIN", goShown(file), why), true
}

// GoToolchainNames reports whether a GOTOOLCHAIN value asks for the
// toolchain name: names it as its minimum.
func GoToolchainNames(value, name string) bool {
	_, minimum, named, ok := goToolchainMinimum(value)
	return named && ok && minimum == name
}

// sumGolangOrgVerifier is sum.golang.org's verifier key, as GOSUMDB may
// name it: the public key the go command checks the database's signatures
// with.
const sumGolangOrgVerifier = "sum.golang.org+033de0ae+Ac4zctda0e5eza+HJyk9SxEdh+s3Ux18htTTAD8OuAn8"

// GoVerification is the GOSUMDB and GOPROXY the pick runs with, so that a
// toolchain it downloads is checked against sum.golang.org whatever the
// GOENV file says: both are always set, and never empty, since an empty
// variable would let the file's value apply.
type GoVerification struct {
	SumDB, Proxy string
}

// GoVerificationFor is the pick's GOSUMDB and GOPROXY, from their
// effective values as the trusted go reports them. GOSUMDB is kept when its
// first field names sum.golang.org, by name, by its google.cn alias or by
// its verifier key, and is sum.golang.org otherwise: off, or another
// database's key, which would verify checksums its owner chose (T-16b).
// GOPROXY is kept, but a single file:// entry, with which the go command
// skips the checksum check of a toolchain, gets ",off" appended, which
// keeps it (T-16a); an empty GOPROXY, which downloads nothing, is off.
func GoVerificationFor(sumDB, proxy string) GoVerification {
	v := GoVerification{SumDB: "sum.golang.org", Proxy: proxy}
	if fields := strings.Fields(sumDB); len(fields) > 0 {
		switch fields[0] {
		case "sum.golang.org", "sum.golang.google.cn", sumGolangOrgVerifier:
			v.SumDB = sumDB
		}
	}
	switch {
	case proxy == "":
		v.Proxy = "off"
	case strings.HasPrefix(proxy, "file://") && !strings.ContainsAny(proxy, ",|"):
		v.Proxy = proxy + ",off"
	}
	return v
}

// GoToolchainProblem is why the toolchain the pick reported for folder
// cannot be run: a GOROOT that is not absolute, not clean or holds a
// control character, or a GOVERSION that is no release name, a suffix
// aside (see parseGoToolchain). False when neither.
func GoToolchainProblem(t GoToolchain, folder string) (string, bool) {
	var why string
	switch {
	case !filepath.IsAbs(t.Root):
		why = "is not an absolute path"
	case strings.ContainsFunc(t.Root, unicode.IsControl):
		why = "holds a control character"
	case filepath.Clean(t.Root) != t.Root:
		why = "is not a clean path"
	case !isGoToolchain(t.Version):
		return fmt.Sprintf("the Go toolchain the go command picked for %s reports GOVERSION %s, which is not a Go release name, so no Go tool ran there; "+
			"check go.mod's go and toolchain lines, go.work's and GOTOOLCHAIN", goShown(folder), goShown(t.Version)), true
	default:
		return "", false
	}
	return fmt.Sprintf("the Go toolchain the go command picked for %s reports GOROOT %s, which %s, so no Go tool ran there; "+
		"check GOROOT, go.mod's go and toolchain lines, go.work's and GOTOOLCHAIN", goShown(folder), goShown(t.Root), why), true
}

// GoToolchainUntrusted is the message of a picked toolchain whose go
// command the engine does not run: reason says why, such as that its path
// leads through a folder agents can write.
func GoToolchainUntrusted(t GoToolchain, folder string, reason error) string {
	return fmt.Sprintf("the Go toolchain the go command picked for %s, %s, has its GOROOT at %s, and the engine does not run its go command %s: %v; so no Go tool ran there. "+
		"Install that toolchain outside the repository (go install golang.org/dl/%s@latest && %s download), or change what picks it: go.mod's go and toolchain lines, go.work's or GOTOOLCHAIN",
		goShown(folder), goShown(t.Version), goShown(t.Root), goShown(t.Command), reason, goDownloadName(t.Version), goDownloadName(t.Version))
}

// isGoToolchain reports whether name is a Go toolchain name (see
// parseGoToolchain).
func isGoToolchain(name string) bool {
	_, _, ok := parseGoToolchain(name)
	return ok
}

// goDownloadName is the name golang.org/dl gives the release of a
// toolchain, or a placeholder when version is no toolchain name.
func goDownloadName(version string) string {
	_, release, ok := parseGoToolchain(version)
	if !ok {
		return "go1.X"
	}
	return release
}

// goWantedPattern finds the toolchain the go command could not switch to in
// its output: "downloading go1.99.0", "download go1.99.0 for ...",
// `cannot find "go1.99.0" in PATH`.
var goWantedPattern = regexp.MustCompile(`(?:\bdownload(?:ing)? |cannot find ")(go1\.[0-9]+(?:\.[0-9]+|(?:beta|rc)[0-9]+)?)\b`)

// GoToolchainWanted is the toolchain a failed pick's output says the go
// command could not have, or false when it names none.
func GoToolchainWanted(output string) (string, bool) {
	m := goWantedPattern.FindStringSubmatch(output)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// GoPickFailed is the message of a pick that failed for another reason
// than an unavailable toolchain.
func GoPickFailed(folder string, err error) string {
	return fmt.Sprintf("go env, asked which Go toolchain to run in %s: %s; so no Go tool ran there", goShown(folder), goShown(err.Error()))
}

// GoPickUnreadable is the message of a pick whose answer cannot be read:
// why says why, showing what go env printed already quoted and escaped
// (QuoteUntrusted), so it is not escaped again.
func GoPickUnreadable(folder, why string) string {
	return fmt.Sprintf("go env, asked which Go toolchain to run in %s: %s; so no Go tool ran there", goShown(folder), why)
}

// GoModCacheOrigin is where the go command's GOMODCACHE comes from.
type GoModCacheOrigin string

// The places GOMODCACHE is set: directly or through GOPATH, whose pkg/mod
// it is by default, in the environment or in the GOENV file, or GOPATH's
// own default, $HOME/go.
const (
	GoModCacheEnvironment       GoModCacheOrigin = "environment"
	GoModCacheGoEnvFile         GoModCacheOrigin = "goenv-file"
	GoModCacheEnvironmentGoPath GoModCacheOrigin = "environment-gopath"
	GoModCacheGoEnvFileGoPath   GoModCacheOrigin = "goenv-file-gopath"
	GoModCacheDefault           GoModCacheOrigin = "default"
)

// GoModCacheOriginOf is where GOMODCACHE comes from, as the go command
// reads it: a variable set in the environment before the GOENV file's, and
// GOMODCACHE before GOPATH, whose first entry's pkg/mod it is when unset.
// envModCache and envGoPath are the environment's values; modCache and
// goPath the GOENV file's settings, read with both unset in the
// environment, where a GOMODCACHE that is GOPATH's pkg/mod comes from GOPATH.
func GoModCacheOriginOf(envModCache, envGoPath string, modCache, goPath GoEnvSetting) GoModCacheOrigin {
	entries := filepath.SplitList(goPath.File)
	fromGoPath := len(entries) > 0 && modCache.File == filepath.Join(entries[0], "pkg", "mod")
	switch {
	case envModCache != "":
		return GoModCacheEnvironment
	case modCache.FromFile() && !fromGoPath:
		return GoModCacheGoEnvFile
	case envGoPath != "":
		return GoModCacheEnvironmentGoPath
	case goPath.FromFile():
		return GoModCacheGoEnvFileGoPath
	}
	return GoModCacheDefault
}

// describe says where a GOMODCACHE from o was set, and how to move it.
func (o GoModCacheOrigin) describe() (where, fix string) {
	const elsewhere = "a folder outside the repository"
	switch o {
	case GoModCacheEnvironment:
		return "set in the environment", "set GOMODCACHE to " + elsewhere + ", or unset it"
	case GoModCacheGoEnvFile:
		return "set in the GOENV file (go env -w)", "run: go env -w GOMODCACHE=<" + elsewhere + ">, or go env -u GOMODCACHE"
	case GoModCacheEnvironmentGoPath:
		return "GOPATH's pkg/mod, GOPATH set in the environment", "set GOPATH, or GOMODCACHE, to " + elsewhere
	case GoModCacheGoEnvFileGoPath:
		return "GOPATH's pkg/mod, GOPATH set in the GOENV file (go env -w)", "run: go env -w GOMODCACHE=<" + elsewhere + ">, or go env -u GOPATH"
	}
	return "GOPATH's pkg/mod, GOPATH at its default, $HOME/go", "set GOMODCACHE to " + elsewhere + " (go env -w GOMODCACHE=<folder>)"
}

// GoModCacheRefused is the message of a module cache the engine does not
// let the go command switch toolchains from: one that is not absolute, or
// that lies in, or is reached through, a folder agents can write, where a
// planted toolchain beside a genuine checksum would run (T-17). reason says
// why; origin is where GOMODCACHE was set.
func GoModCacheRefused(location string, reason string, origin GoModCacheOrigin) string {
	where, fix := origin.describe()
	return fmt.Sprintf("the module cache, GOMODCACHE, is %s (%s), and %s, so no Go tool ran: the go command runs a toolchain it finds there by its checksum file alone, "+
		"and an agent could have planted one; %s", goShown(location), where, reason, fix)
}

// GoModCacheRefusedFromUnknown is GoModCacheRefused when where GOMODCACHE
// was set cannot be told: err says why.
func GoModCacheRefusedFromUnknown(location, reason string, err error) string {
	return fmt.Sprintf("the module cache, GOMODCACHE, is %s, and %s, so no Go tool ran; where it was set cannot be told: %v", goShown(location), reason, err)
}

// maxGoShown is how many characters of a value a Go message shows, and
// maxGoOutputShown how many of the go command's output.
const (
	maxGoShown       = 200
	maxGoOutputShown = 600
)

// goShown is a value as a Go message shows it (see QuoteUntrusted),
// shortened to maxGoShown characters. A value from go env or a path may
// hold anything.
func goShown(value string) string { return QuoteUntrusted(value, maxGoShown) }

// QuoteUntrusted is value as a message shows a value the engine does not
// trust, such as a path, a setting or a tool's output: double-quoted, with
// every character that is not printable ASCII escaped, so it can move
// neither the terminal nor the reader, and cut to its first limit
// characters, with "..." after the closing quote when it was cut.
func QuoteUntrusted(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return strconv.QuoteToASCII(value)
	}
	return strconv.QuoteToASCII(string([]rune(value)[:limit])) + "..."
}

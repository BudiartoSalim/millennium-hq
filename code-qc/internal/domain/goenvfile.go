package domain

import (
	"fmt"
	"strings"
	"unicode"
)

// GoEnvSetting is one go command setting as the GOENV file (`go env -w`)
// gives it and as the go command's default, each read with the variable
// unset in the environment.
type GoEnvSetting struct {
	Name string
	// File is the value with the GOENV file read: the file's, or the
	// default where the file does not set it.
	File string
	// Default is the value with no GOENV file (GOENV=off).
	Default string
	// Refused is the go command's error when the file's value keeps it from
	// running at all (a GOROOT that does not exist); File is then unknown.
	Refused string
}

// FromFile reports whether the GOENV file sets the setting to something
// other than its default.
func (s GoEnvSetting) FromFile() bool { return s.Refused != "" || s.File != s.Default }

// GoProgramSettings are the settings that choose a program the go command
// runs, or the flags it gives one: a GOENV file that sets them makes go vet
// and go test run that program with the user's rights. Asking go env for
// them starts nothing. A setting in the environment is the user's own and
// is not checked; one in the GOENV file is, since the file outlives the
// session that wrote it and applies to every go command the engine runs.
func GoProgramSettings() []string {
	return []string{
		"GOROOT", "CC", "CXX", "AR", "FC", "GCCGO", "GOCACHEPROG", "GOAUTH",
		"CGO_CFLAGS_ALLOW", "CGO_CPPFLAGS_ALLOW", "CGO_CXXFLAGS_ALLOW", "CGO_FFLAGS_ALLOW", "CGO_LDFLAGS_ALLOW",
	}
}

// GoCgoSettings are the settings of the same kind that go env works out by
// running the C compiler (CC), which also opens the build cache
// (GOCACHEPROG): the engine names a C compiler that cannot exist when it
// asks for them, so go env runs none, and asks only once GoProgramSettings
// are at their defaults and the build cache can be written.
func GoCgoSettings() []string {
	return []string{"PKG_CONFIG", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_FFLAGS", "CGO_LDFLAGS"}
}

// GoEnvFileProblem is the message of the settings the GOENV file sets to
// something other than their defaults: each named with its value and
// default, escaped, and one go env -u line that removes them all. That
// line sets GOROOT to its default when GOROOT is among them, since the go
// command does not run at all while the file names a GOROOT that does not
// exist. False when the file sets none.
func GoEnvFileProblem(settings []GoEnvSetting) (string, bool) {
	var described, names []string
	goroot := ""
	for _, s := range settings {
		if !s.FromFile() {
			continue
		}
		described = append(described, s.describe())
		names = append(names, s.Name)
		if s.Name == "GOROOT" {
			goroot = goRootPrefix(s.Default)
		}
	}
	if len(names) == 0 {
		return "", false
	}
	words := goEnvFileWords[min(len(names), 2)-1]
	return fmt.Sprintf("the GOENV file (go env -w) sets %s, which %s the programs the go command runs or their flags, so no Go tool ran: %s; "+
		"go vet and go test would run %s with your rights, and an agent could have written the file. If you chose %s, set %s in the environment, "+
		"which the engine leaves to you; to remove %s from the file, run: %sgo env -u %s",
		strings.Join(names, ", "), words.choose, strings.Join(described, "; "), words.them, words.them, words.them, words.them, goroot, strings.Join(names, " ")), true
}

// goEnvFileWords are the words of GoEnvFileProblem's message for one
// setting, then for several.
var goEnvFileWords = [2]struct{ choose, them string }{{"chooses", "it"}, {"choose", "them"}}

// describe names a setting the file sets, with its value and default, both
// escaped and shortened: the file's value may hold anything.
func (s GoEnvSetting) describe() string {
	if s.Refused != "" {
		return fmt.Sprintf("%s, as the file sets it, keeps the go command from running (%s; its default is %s)",
			s.Name, QuoteUntrusted(s.Refused, maxGoOutputShown), goShown(s.Default))
	}
	return fmt.Sprintf("%s is %s (its default is %s)", s.Name, goShown(s.File), goShown(s.Default))
}

// goRootPrefix is what comes before go env -u on the fix line when it
// removes GOROOT: the default GOROOT, in single quotes, as a POSIX shell
// and Git Bash read it pasted. A default that single quotes cannot hold
// as typed is asked of go instead.
func goRootPrefix(def string) string {
	if def == "" || strings.ContainsFunc(def, func(r rune) bool { return r == '\'' || !unicode.IsPrint(r) }) {
		return `GOROOT="$(GOENV=off go env GOROOT)" `
	}
	return "GOROOT='" + def + "' "
}

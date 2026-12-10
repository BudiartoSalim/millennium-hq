package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// GoFlagsSource is where a GOFLAGS value was set.
type GoFlagsSource string

// The places GOFLAGS is read from. The go command takes the environment's
// value when it is not empty, and the GOENV file's (`go env -w`) otherwise.
const (
	GoFlagsEnvironment GoFlagsSource = "environment"
	GoFlagsGoEnvFile   GoFlagsSource = "goenv-file"
)

// GoFlagsSources lists every place GOFLAGS is read from.
func GoFlagsSources() []GoFlagsSource {
	return []GoFlagsSource{GoFlagsEnvironment, GoFlagsGoEnvFile}
}

// GoFlags is GOFLAGS as the engine finds it before it runs a Go tool.
// GOFLAGS applies a flag to every go command that defines it, go test's
// test flags included, so it can choose which tests run (-run, -skip,
// -short), swap the tools the go command runs (-toolexec, -vettool,
// -exec, -overlay, -modfile) or stamp VCS information, which runs git in
// the repository without core.fsmonitor=false (-buildvcs).
type GoFlags struct {
	// Environment is the engine's own GOFLAGS variable.
	Environment string
	// GoEnv is what `go env -json GOFLAGS` reports: Environment when it is
	// set, else the GOENV file's.
	GoEnv string
}

// goFlagValue says whether a flag's value is allowed: value is what
// follows "=", and hasValue whether there is an "=".
type goFlagValue func(value string, hasValue bool) bool

var (
	buildTags   = regexp.MustCompile(`^[A-Za-z0-9_.,]*$`)
	count       = regexp.MustCompile(`^[0-9]{1,9}$`)
	goDuration  = regexp.MustCompile(`^(0|([0-9]{1,9}(\.[0-9]{1,9})?(ns|us|ms|s|m|h)){1,6})$`)
	goFlagsRule = map[string]goFlagValue{
		"mod":        oneOf("readonly", "vendor"),
		"tags":       matching(buildTags),
		"trimpath":   boolean,
		"buildvcs":   oneOf("false", "auto"),
		"modcacherw": boolean,
		"count":      matching(count),
		"p":          matching(count),
		"a":          boolean,
		"timeout":    matching(goDuration),
	}
)

// GoFlagsAllowed lists the flags GOFLAGS may hold, as docs/checks.md gives
// them: what ordinary builds need (vendoring, build tags, reproducible
// builds) and test settings that choose no test.
func GoFlagsAllowed() []string {
	return []string{"-mod=readonly", "-mod=vendor", "-tags=", "-trimpath", "-buildvcs=false", "-buildvcs=auto",
		"-modcacherw", "-count=N", "-p=N", "-a", "-timeout=D"}
}

func oneOf(values ...string) goFlagValue {
	return func(value string, hasValue bool) bool { return hasValue && slices.Contains(values, value) }
}

func matching(pattern *regexp.Regexp) goFlagValue {
	return func(value string, hasValue bool) bool { return hasValue && pattern.MatchString(value) }
}

// boolean is a bool flag: bare, which the go command reads as true, or
// with an explicit true or false.
func boolean(value string, hasValue bool) bool {
	return !hasValue || value == "true" || value == "false"
}

// goFlagsWords splits GOFLAGS as the go command does (cmd/internal/quoted):
// at spaces, tabs, newlines and carriage returns, and nothing else. A quote
// would join words, so a word holding one is refused, never unquoted.
func goFlagsWords(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' })
}

// goFlagAllowed reports whether one word of GOFLAGS is on the allowlist.
// The go command reads "-name", "--name", "-name=value" and
// "--name=value"; anything else is refused.
func goFlagAllowed(word string) bool {
	if !strings.HasPrefix(word, "-") || strings.HasPrefix(word, "---") || strings.HasPrefix(word, "-=") ||
		strings.HasPrefix(word, "--=") || strings.ContainsAny(word, `'"`) {
		return false
	}
	name, value, hasValue := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(word, "-"), "-"), "=")
	rule, known := goFlagsRule[name]
	return known && rule(value, hasValue)
}

// Problems describes each GOFLAGS setting that holds a flag off the
// allowlist: one message per place it was set, naming the flags refused,
// escaped, and the line that keeps the rest. None means every flag is
// allowed.
func (f GoFlags) Problems() []string {
	var problems []string
	if problem, ok := goFlagsProblem(f.Environment, GoFlagsEnvironment); ok {
		problems = append(problems, problem)
	}
	if f.GoEnv == f.Environment {
		return problems
	}
	if problem, ok := goFlagsProblem(f.GoEnv, GoFlagsGoEnvFile); ok {
		problems = append(problems, problem)
	}
	return problems
}

// goFlagsProblem is the message of the refused flags of one setting.
func goFlagsProblem(value string, source GoFlagsSource) (string, bool) {
	var refused, kept []string
	for _, word := range goFlagsWords(value) {
		if goFlagAllowed(word) {
			kept = append(kept, word)
		} else {
			refused = append(refused, fmt.Sprintf("%q", word))
		}
	}
	if len(refused) == 0 {
		return "", false
	}
	return fmt.Sprintf("GOFLAGS, set in %s, holds %s, which the engine does not allow, so no Go tool ran: GOFLAGS applies to every go command the engine runs, "+
		"and a flag off the allowlist can choose which tests run, swap the tools the go command runs or run git in the repository (docs/checks.md lists the flags allowed: %s); %s",
		source.place(), strings.Join(refused, ", "), strings.Join(GoFlagsAllowed(), " "), source.fix(kept)), true
}

// place names where a setting is, for a message.
func (s GoFlagsSource) place() string {
	if s == GoFlagsEnvironment {
		return "the environment"
	}
	return "the GOENV file (go env -w)"
}

// fix is the line that keeps the allowed flags of a setting and drops the
// rest. Kept flags hold no quote or space, so single quotes keep them one
// word.
func (s GoFlagsSource) fix(kept []string) string {
	switch {
	case s == GoFlagsEnvironment && len(kept) == 0:
		return "unset GOFLAGS"
	case s == GoFlagsEnvironment:
		return "set GOFLAGS='" + strings.Join(kept, " ") + "' instead"
	case len(kept) == 0:
		return "run go env -u GOFLAGS"
	}
	return "run go env -w 'GOFLAGS=" + strings.Join(kept, " ") + "'"
}

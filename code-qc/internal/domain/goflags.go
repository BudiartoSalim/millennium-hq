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

// GoFlags is GOFLAGS as the engine finds it before it runs a Go tool, in
// each place it can be set. GOFLAGS applies a flag to every go command that
// defines it, go test's test flags included, so it can choose which tests
// run (-run, -skip, -short), swap the tools the go command runs (-toolexec,
// -vettool, -exec, -overlay, -modfile) or stamp VCS information, which runs
// git in the repository without core.fsmonitor=false (-buildvcs).
type GoFlags struct {
	// Environment is the engine's own GOFLAGS variable, which the go
	// command uses when it is not empty.
	Environment string
	// File is the GOENV file's (`go env -w`), as `go env -json GOFLAGS`
	// reports it with GOFLAGS unset. A set Environment hides it from the go
	// command only until the user unsets Environment, so it is checked
	// too: following the fix for one place must not lead to a second block.
	File string
}

// goFlagRule is one flag of the allowlist: allows decides a value (what
// follows "=", hasValue whether there is an "="), and shown is what follows
// the flag's name in the allowlist the messages give, one entry per form.
type goFlagRule struct {
	name   string
	allows func(value string, hasValue bool) bool
	shown  []string
}

var (
	buildTags  = regexp.MustCompile(`^[A-Za-z0-9_.,]*$`)
	count      = regexp.MustCompile(`^[0-9]{1,9}$`)
	goDuration = regexp.MustCompile(`^(0|([0-9]{1,9}(\.[0-9]{1,9})?(ns|us|ms|s|m|h)){1,6})$`)
	// goFlagsRules is the allowlist, in the order docs/checks.md gives it:
	// what ordinary builds need (vendoring, build tags, reproducible
	// builds) and test settings that choose no test.
	goFlagsRules = []goFlagRule{
		oneOf("mod", "readonly", "vendor"),
		matching("tags", buildTags, ""),
		boolean("trimpath"),
		oneOf("buildvcs", "false", "auto"),
		boolean("modcacherw"),
		matching("count", count, "N"),
		matching("p", count, "N"),
		boolean("a"),
		matching("timeout", goDuration, "D"),
	}
)

// GoFlagsAllowed lists the flags GOFLAGS may hold as the messages show
// them, from the rules that decide them: each rule's forms, with N for a
// number and D for a duration.
func GoFlagsAllowed() []string {
	var allowed []string
	for _, rule := range goFlagsRules {
		for _, shown := range rule.shown {
			allowed = append(allowed, "-"+rule.name+shown)
		}
	}
	return allowed
}

// oneOf is a flag that must be set to one of values.
func oneOf(name string, values ...string) goFlagRule {
	shown := make([]string, len(values))
	for i, value := range values {
		shown[i] = "=" + value
	}
	return goFlagRule{name: name, shown: shown, allows: func(value string, hasValue bool) bool {
		return hasValue && slices.Contains(values, value)
	}}
}

// matching is a flag whose value must match pattern; placeholder stands for
// the value in the allowlist shown.
func matching(name string, pattern *regexp.Regexp, placeholder string) goFlagRule {
	return goFlagRule{name: name, shown: []string{"=" + placeholder}, allows: func(value string, hasValue bool) bool {
		return hasValue && pattern.MatchString(value)
	}}
}

// boolean is a bool flag: bare, which the go command reads as true, or
// with an explicit true or false.
func boolean(name string) goFlagRule {
	return goFlagRule{name: name, shown: []string{""}, allows: func(value string, hasValue bool) bool {
		return !hasValue || value == "true" || value == "false"
	}}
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
	i := slices.IndexFunc(goFlagsRules, func(rule goFlagRule) bool { return rule.name == name })
	return i >= 0 && goFlagsRules[i].allows(value, hasValue)
}

// Problems describes each GOFLAGS setting that holds a flag off the
// allowlist: one message per place it was set, naming the flags refused,
// escaped, and the command that keeps the rest. None means every flag is
// allowed.
func (f GoFlags) Problems() []string {
	var problems []string
	for _, source := range GoFlagsSources() {
		if problem, ok := goFlagsProblem(f.in(source), source); ok {
			problems = append(problems, problem)
		}
	}
	return problems
}

// in is the value set in source.
func (f GoFlags) in(source GoFlagsSource) string {
	if source == GoFlagsEnvironment {
		return f.Environment
	}
	return f.File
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
		"and a flag off the allowlist can choose which tests run, swap the tools the go command runs or run git in the repository (docs/checks.md lists the flags allowed: %s); "+
		"to drop the refused flags, run: %s",
		source.place(), strings.Join(refused, ", "), strings.Join(GoFlagsAllowed(), " "), source.fix(kept)), true
}

// place names where a setting is, for a message.
func (s GoFlagsSource) place() string {
	if s == GoFlagsEnvironment {
		return "the environment"
	}
	return "the GOENV file (go env -w)"
}

// fix is the command, as a POSIX shell runs it pasted, that keeps the
// allowed flags of a setting and drops the rest. Kept flags hold only
// letters, digits and "-_.,=", so single quotes keep them one word.
func (s GoFlagsSource) fix(kept []string) string {
	value := "'" + strings.Join(kept, " ") + "'"
	switch {
	case s == GoFlagsEnvironment && len(kept) == 0:
		return "unset GOFLAGS"
	case s == GoFlagsEnvironment:
		return "export GOFLAGS=" + value
	case len(kept) == 0:
		return "go env -u GOFLAGS"
	}
	return "go env -w GOFLAGS=" + value
}

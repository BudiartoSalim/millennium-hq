package domain

import (
	"slices"
	"strings"
	"testing"
)

// allowedGoFlags are words GOFLAGS may hold, one of each kind the
// allowlist names, each in its "-" form.
var allowedGoFlags = []string{
	"-mod=readonly", "-mod=vendor", "-tags=", "-tags=integration", "-tags=a,b.c_1,X9",
	"-trimpath", "-trimpath=true", "-trimpath=false", "-buildvcs=false", "-buildvcs=auto",
	"-modcacherw", "-modcacherw=false", "-count=1", "-count=0", "-p=4", "-a", "-a=true", "-a=false",
	"-timeout=0", "-timeout=10m", "-timeout=1h30m", "-timeout=1.5s", "-timeout=250ms",
}

// refusedGoFlags are words GOFLAGS may not hold: the test flags that choose
// tests or change what the engine reads, the flags that swap tools or run
// git, values off the allowlist, and words the go command would read
// otherwise than the check does.
var refusedGoFlags = []string{
	// Test flags that choose tests or change their output.
	"-run=TestX", "-skip=TestX", "-short", "-v", "-failfast", "-shuffle=on", "-json", "-cover", "-coverpkg=./...",
	"-race", "-msan", "-asan", "-cpu=1", "-benchtime=1x", "-list=.", "-c", "-n", "-x", "-o=out", "-vet=off",
	// Flags that swap the tools the go command runs, or what it builds.
	"-toolexec=x", "-vettool=x", "-exec=x", "-overlay=o.json", "-modfile=m.mod", "-ldflags=-X=a", "-gcflags=-N",
	"-asmflags=x", "-pgo=off", "-pkgdir=x", "-installsuffix=x", "-compiler=gccgo", "-linkshared",
	// Stamping runs git without core.fsmonitor=false.
	"-buildvcs", "-buildvcs=true",
	// go env's own flags.
	"-u", "-w", "-changed",
	// Values off the allowlist.
	"-mod=mod", "-mod=", "-mod", "-tags=a b", "-tags=a;b", "-tags=a/b", "-tags=é", "-tags",
	"-trimpath=1", "-trimpath=yes", "-count=", "-count=-1", "-count=1x", "-count=1234567890", "-p", "-timeout=1d",
	"-timeout=", "-timeout=10", "-a=", "-modcacherw=TRUE",
	// Words the go command reads otherwise, or not as a flag at all.
	"-tags=a\v-toolexec=x", "'-toolexec=x'", `"-toolexec=x"`, "-tags='a'", "---trimpath", "-=x", "--=x", "-", "--",
	"trimpath", "x", "-unknown", "-Trimpath", "-mod\x1b[31m=readonly",
}

// problems is what GoFlags says of goflags set in the environment.
func problems(goflags string) []string {
	return GoFlags{Environment: goflags, GoEnv: goflags}.Problems()
}

// Every allowed flag passes in its "-" and "--" forms, alone and together.
func TestGoFlagsAllowed(t *testing.T) {
	for _, word := range allowedGoFlags {
		if got := append(problems(word), problems("-"+word)...); len(got) != 0 {
			t.Errorf("GOFLAGS=%q is refused: %q", word, got)
		}
	}
	if got := problems(strings.Join(allowedGoFlags, " ")); len(got) != 0 {
		t.Errorf("GOFLAGS of every allowed flag is refused: %q", got)
	}
}

// Every refused flag blocks, in its "-" and "--" forms, also beside
// allowed ones, with one problem for the setting.
func TestGoFlagsRefused(t *testing.T) {
	var forms []string
	for _, word := range refusedGoFlags {
		forms = append(forms, word, "-trimpath "+word+" -mod=vendor")
		if strings.HasPrefix(word, "-") && !strings.HasPrefix(word, "--") {
			forms = append(forms, "-"+word)
		}
	}
	for _, form := range forms {
		if got := problems(form); len(got) != 1 {
			t.Errorf("GOFLAGS=%q gives problems %q, want one", form, got)
		}
	}
}

// GOFLAGS splits where the go command splits it, at spaces, tabs, newlines
// and carriage returns; empty and blank settings hold no flag.
func TestGoFlagsWords(t *testing.T) {
	tests := []struct {
		value string
		want  []string
	}{
		{"", nil},
		{" \t\r\n", nil},
		{"-a  -trimpath", []string{"-a", "-trimpath"}},
		{"-a\t-trimpath\n-p=2\r-count=1", []string{"-a", "-trimpath", "-p=2", "-count=1"}},
		{"-tags=a\v-toolexec=x", []string{"-tags=a\v-toolexec=x"}},
		{"-tags=a\f-x", []string{"-tags=a\f-x"}},
	}
	for _, tt := range tests {
		if got := goFlagsWords(tt.value); !slices.Equal(got, tt.want) {
			t.Errorf("goFlagsWords(%q) = %q, want %q", tt.value, got, tt.want)
		}
	}
}

// The message names each refused flag escaped, where it was set, and the
// line that keeps the allowed flags: unset or go env -u when none is left,
// otherwise the setting without the refused ones.
func TestGoFlagsProblemsMessage(t *testing.T) {
	tests := []struct {
		name  string
		flags GoFlags
		want  []string
	}{
		{"environment, nothing kept", GoFlags{Environment: "-race", GoEnv: "-race"},
			[]string{`set in the environment, holds "-race"`, "; unset GOFLAGS"}},
		{"environment, some kept", GoFlags{Environment: "-mod=vendor -run=X -tags=a", GoEnv: "-mod=vendor -run=X -tags=a"},
			[]string{`holds "-run=X", which`, "; set GOFLAGS='-mod=vendor -tags=a' instead"}},
		{"GOENV file, nothing kept", GoFlags{GoEnv: "-toolexec=x\x1b[2J"},
			[]string{`set in the GOENV file (go env -w), holds "-toolexec=x\x1b[2J"`, "; run go env -u GOFLAGS"}},
		{"GOENV file, some kept", GoFlags{GoEnv: "-trimpath -buildvcs -vettool=v"},
			[]string{`holds "-buildvcs", "-vettool=v", which`, "; run go env -w 'GOFLAGS=-trimpath'"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.flags.Problems()
			if len(got) != 1 {
				t.Fatalf("Problems() = %q, want one", got)
			}
			assertHolds(t, got[0], append(tt.want, "no Go tool ran", "-mod=readonly -mod=vendor")...)
			if strings.ContainsAny(got[0], "\x1b\n\v") {
				t.Errorf("Problems() = %q prints a control character raw", got[0])
			}
		})
	}
}

// The value checked is the union of the environment's and go env's: with
// the environment set the go command uses it, and go env reports the same
// value, checked once; otherwise go env reports the GOENV file's. A value
// go env reports that differs from a set environment is checked too.
func TestGoFlagsChecksEveryPlace(t *testing.T) {
	tests := []struct {
		name  string
		flags GoFlags
		want  []string
	}{
		{"both empty", GoFlags{}, nil},
		{"both allowed", GoFlags{Environment: "-trimpath", GoEnv: "-mod=vendor"}, nil},
		{"the environment, reported by go env", GoFlags{Environment: "-race", GoEnv: "-race"}, []string{"the environment"}},
		{"the GOENV file", GoFlags{GoEnv: "-race"}, []string{"the GOENV file"}},
		{"both, differing", GoFlags{Environment: "-v", GoEnv: "-race"}, []string{"the environment", "the GOENV file"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.flags.Problems()
			if len(got) != len(tt.want) {
				t.Fatalf("Problems() = %q, want %d", got, len(tt.want))
			}
			for i, want := range tt.want {
				assertHolds(t, got[i], "set in "+want)
			}
		})
	}
}

// Every place GOFLAGS is read from is listed.
func TestGoFlagsSources(t *testing.T) {
	if got := GoFlagsSources(); !slices.Equal(got, []GoFlagsSource{GoFlagsEnvironment, GoFlagsGoEnvFile}) {
		t.Fatalf("GoFlagsSources() = %q", got)
	}
}

// assertHolds fails unless text holds each of wants.
func assertHolds(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%q does not hold %q", text, want)
		}
	}
}

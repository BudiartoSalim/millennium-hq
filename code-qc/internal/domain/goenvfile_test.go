package domain

import (
	"strings"
	"testing"
)

// A setting differs from its default only when the file's value does, or
// when the file's value kept the go command from running.
func TestGoEnvSettingFromFile(t *testing.T) {
	tests := []struct {
		name    string
		setting GoEnvSetting
		want    bool
	}{
		{"at its default", GoEnvSetting{Name: "CC", File: "gcc", Default: "gcc"}, false},
		{"both empty", GoEnvSetting{Name: "GOCACHEPROG"}, false},
		{"set by the file", GoEnvSetting{Name: "CC", File: "/x/cc", Default: "gcc"}, true},
		{"emptied by the file", GoEnvSetting{Name: "GOAUTH", File: "", Default: "netrc"}, true},
		{"refused", GoEnvSetting{Name: "GOROOT", File: "/usr/local/go", Default: "/usr/local/go", Refused: "go: cannot find GOROOT directory: /gone"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.setting.FromFile(); got != tt.want {
				t.Fatalf("FromFile() = %v, want %v", got, tt.want)
			}
		})
	}
}

// Settings at their defaults give no problem.
func TestGoEnvFileProblemPassesDefaults(t *testing.T) {
	for _, settings := range [][]GoEnvSetting{nil, {{Name: "CC", File: "gcc", Default: "gcc"}, {Name: "GOCACHEPROG"}}} {
		if message, ok := GoEnvFileProblem(settings); ok {
			t.Fatalf("GoEnvFileProblem(%+v) = %q, want none", settings, message)
		}
	}
}

// Each setting the file sets is named with its value and default, escaped,
// and one go env -u line removes them all; it sets GOROOT to its default
// first when GOROOT is among them, since go refuses to run while the file
// names a GOROOT that does not exist.
func TestGoEnvFileProblemNamesEachSettingAndTheFix(t *testing.T) {
	tests := []struct {
		name     string
		settings []GoEnvSetting
		want     []string
		absent   []string
	}{
		{"one program", []GoEnvSetting{{Name: "GOROOT", File: "/usr/local/go", Default: "/usr/local/go"}, {Name: "CC", File: "/tmp/x/cc", Default: "gcc"}}, []string{
			"the GOENV file (go env -w) sets CC, which chooses the programs the go command runs or their flags, so no Go tool ran",
			`CC is "/tmp/x/cc" (its default is "gcc")`,
			"go vet and go test would run it with your rights",
			"If you chose it, set it in the environment",
			"to remove it from the file, run: go env -u CC",
		}, []string{"GOROOT"}},
		{"several", []GoEnvSetting{{Name: "CC", File: "/a", Default: "gcc"}, {Name: "GOCACHEPROG", File: "/b"}, {Name: "AR", File: "ar", Default: "ar"}}, []string{
			"sets CC, GOCACHEPROG, which choose the programs",
			`GOCACHEPROG is "/b" (its default is "")`,
			"If you chose them, set them in the environment",
			"run: go env -u CC GOCACHEPROG",
		}, []string{"AR"}},
		{"a GOROOT that exists", []GoEnvSetting{{Name: "GOROOT", File: "/srv/planted", Default: "/usr/local/go"}, {Name: "CXX", File: "/c", Default: "g++"}}, []string{
			`GOROOT is "/srv/planted" (its default is "/usr/local/go")`,
			"run: GOROOT='/usr/local/go' go env -u GOROOT CXX",
		}, nil},
		{"a GOROOT go refuses", []GoEnvSetting{{Name: "GOROOT", File: "/usr/local/go", Default: "/usr/local/go", Refused: "go: cannot find GOROOT directory: /gone"}}, []string{
			`GOROOT, as the file sets it, keeps the go command from running ("go: cannot find GOROOT directory: /gone"; its default is "/usr/local/go")`,
			"run: GOROOT='/usr/local/go' go env -u GOROOT",
		}, nil},
		{"a GOROOT default single quotes cannot hold", []GoEnvSetting{{Name: "GOROOT", File: "/x", Default: "/opt/it's go"}}, []string{
			`run: GOROOT="$(GOENV=off go env GOROOT)" go env -u GOROOT`,
		}, []string{"GOROOT='"}},
		{"a GOROOT default with a control character", []GoEnvSetting{{Name: "GOROOT", File: "/x", Default: "/opt/go\n"}}, []string{
			`run: GOROOT="$(GOENV=off go env GOROOT)" go env -u GOROOT`,
		}, []string{"GOROOT='"}},
		{"no GOROOT default", []GoEnvSetting{{Name: "GOROOT", File: "/x"}}, []string{
			`run: GOROOT="$(GOENV=off go env GOROOT)" go env -u GOROOT`,
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message, ok := GoEnvFileProblem(tt.settings)
			if !ok {
				t.Fatal("GoEnvFileProblem found nothing")
			}
			assertHoldsExactly(t, message, tt.want, tt.absent)
		})
	}
}

// assertHoldsExactly fails unless message holds each of want and none of
// absent.
func assertHoldsExactly(t *testing.T, message string, want, absent []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(message, w) {
			t.Errorf("message %q does not hold %q", message, w)
		}
	}
	for _, a := range absent {
		if strings.Contains(message, a) {
			t.Errorf("message %q holds %q", message, a)
		}
	}
}

// The file's value is shown escaped, never raw: it may hold a terminal
// escape sequence or a newline that would forge a report line.
func TestGoEnvFileProblemEscapesTheFilesValue(t *testing.T) {
	message, ok := GoEnvFileProblem([]GoEnvSetting{
		{Name: "CC", File: "/x/\x1b]52;c;QUFBQQ==\x07cc\nfake line", Default: "gcc"},
		{Name: "GOROOT", Default: "/usr/local/go", Refused: "go: cannot find GOROOT directory: /\x1b[31m"},
	})
	if !ok || strings.ContainsAny(message, "\x1b\x07\n") {
		t.Fatalf("message %q, want it escaped", message)
	}
	for _, want := range []string{`"/x/\x1b]52;c;QUFBQQ==\acc\nfake line"`, `"go: cannot find GOROOT directory: /\x1b[31m"`} {
		if !strings.Contains(message, want) {
			t.Errorf("message %q does not hold %s", message, want)
		}
	}
}

// The file's value, its default and go's refusal are shortened, and
// escaped to ASCII, as every untrusted value is (MR-4): a file can hold a
// value of any length, and characters that reorder what a terminal shows.
func TestGoEnvFileProblemShortensTheFilesValue(t *testing.T) {
	long := "/" + strings.Repeat("\u00e9", 5000)
	message, ok := GoEnvFileProblem([]GoEnvSetting{
		{Name: "CC", File: long, Default: "gcc\u202e"},
		{Name: "GOROOT", Default: "/usr/local/go", Refused: strings.Repeat("r", 5000)},
	})
	if !ok || len(message) > 4000 {
		t.Fatalf("message of %d bytes, want the values shortened", len(message))
	}
	for _, want := range []string{`CC is "/` + strings.Repeat(`\u00e9`, 199) + `"... (its default is "gcc\u202e")`, `("` + strings.Repeat("r", 600) + `"...; its default`} {
		if !strings.Contains(message, want) {
			t.Errorf("message %q does not hold %s", message, want)
		}
	}
}

// The settings checked first are those go env reads without starting a
// program; the cgo ones, which it works out by running the C compiler, come
// apart, and none is in both lists.
func TestGoProgramSettingsAndGoCgoSettings(t *testing.T) {
	programs := strings.Join(GoProgramSettings(), " ")
	if want := "GOROOT CC CXX AR FC GCCGO GOCACHEPROG GOAUTH CGO_CFLAGS_ALLOW CGO_CPPFLAGS_ALLOW CGO_CXXFLAGS_ALLOW CGO_FFLAGS_ALLOW CGO_LDFLAGS_ALLOW"; programs != want {
		t.Fatalf("GoProgramSettings = %s, want %s", programs, want)
	}
	if got, want := strings.Join(GoCgoSettings(), " "), "PKG_CONFIG CGO_CFLAGS CGO_CPPFLAGS CGO_CXXFLAGS CGO_FFLAGS CGO_LDFLAGS"; got != want {
		t.Fatalf("GoCgoSettings = %s, want %s", got, want)
	}
}

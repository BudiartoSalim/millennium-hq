package domain

import (
	"slices"
	"strings"
	"testing"
)

// trusted are the facts of a fallback folder the engine may use.
var trusted = StateFolderFacts{OwnersChecked: true, Directory: true, OwnedByUser: true}

// The fallback folder is trusted only as the user's own directory that no
// one else can write and that was not swapped; on an OS whose owners and
// modes the engine does not check (Windows), never, whatever its mode says
// (SR-27 to SR-29).
func TestStateFolderProblem(t *testing.T) {
	tests := []struct {
		name  string
		facts func(StateFolderFacts) StateFolderFacts
		want  string
	}{
		{"the user's own private directory", func(f StateFolderFacts) StateFolderFacts { return f }, ""},
		{"owners not checked (Windows)", func(f StateFolderFacts) StateFolderFacts { f.OwnersChecked = false; return f }, "cannot check who owns it"},
		{"owners not checked, whatever else", func(StateFolderFacts) StateFolderFacts { return StateFolderFacts{Directory: true, OwnedByUser: true} }, "cannot check who owns it"},
		{"a link", func(f StateFolderFacts) StateFolderFacts { f.Link = true; return f }, "it is a link"},
		{"a regular file", func(f StateFolderFacts) StateFolderFacts { f.Directory = false; return f }, "not a directory"},
		{"replaced", func(f StateFolderFacts) StateFolderFacts { f.Replaced = true; return f }, "replaced while"},
		{"another user's", func(f StateFolderFacts) StateFolderFacts { f.OwnedByUser = false; return f }, "another user owns it"},
		{"0777, as drvfs shows every file", func(f StateFolderFacts) StateFolderFacts { f.SharedWritable = true; return f }, "group or others can write it"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.facts(trusted).Problem()
			if tt.want == "" && got != "" || tt.want != "" && !strings.Contains(got, tt.want) {
				t.Fatalf("Problem() = %q, want %q", got, tt.want)
			}
		})
	}
}

// The message names the folder, escaped, why, and the fix.
func TestUntrustedStateFolder(t *testing.T) {
	got := UntrustedStateFolder("/tmp/millennium-state\n", "another user owns it")
	for _, want := range []string{`"/tmp/millennium-state\n"`, "another user owns it", "set MILLENNIUM_STATE_DIR to an absolute path"} {
		if !strings.Contains(got, want) {
			t.Errorf("UntrustedStateFolder = %q, want it to hold %q", got, want)
		}
	}
}

// Every place is listed.
func TestStateFolderPlaces(t *testing.T) {
	if got := StateFolderPlaces(); !slices.Equal(got, []StateFolderPlace{StateFolderChosen, StateFolderSharedTemp}) {
		t.Fatalf("StateFolderPlaces() = %q", got)
	}
}

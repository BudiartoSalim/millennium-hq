package domain

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"
)

func TestSpecialKindOf(t *testing.T) {
	for _, tt := range []struct {
		mode fs.FileMode
		want SpecialKind
		ok   bool
	}{
		{fs.ModeNamedPipe | 0o644, SpecialNamedPipe, true},
		{fs.ModeSocket | 0o755, SpecialSocket, true},
		{fs.ModeDevice | 0o600, SpecialDevice, true},
		{fs.ModeDevice | fs.ModeCharDevice | 0o666, SpecialDevice, true},
		{0o644, "", false},
		{fs.ModeDir | 0o755, "", false},
		{fs.ModeSymlink | 0o777, "", false},
	} {
		if got, ok := SpecialKindOf(tt.mode); got != tt.want || ok != tt.ok {
			t.Errorf("SpecialKindOf(%v) = %q, %v, want %q, %v", tt.mode, got, ok, tt.want, tt.ok)
		}
	}
}

// The message names the program, its arguments quoted and cut, the
// deadline and each special file found, quoted (SR-22g).
func TestProgramTimeoutMessage(t *testing.T) {
	timeout := ProgramTimeout{
		Program:  "git",
		Args:     []string{"-C", "/r", "status\x1b[2J"},
		Deadline: 20 * time.Second,
		Special:  []SpecialFile{{Path: "/r/.git/HEAD", Kind: SpecialNamedPipe}, {Path: "/r/dev\nnull", Kind: SpecialDevice}},
	}
	got := timeout.Message()
	for _, want := range []string{
		`"git" did not finish within 20s`,
		`it ran as "git" "-C" "/r" "status\x1b[2J"`,
		`"/r/.git/HEAD" is a named pipe, "/r/dev\nnull" is a device`,
		"replace each with a regular file or remove it",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("message lacks %q:\n%s", want, got)
		}
	}
	if strings.ContainsAny(got, "\x1b\n") {
		t.Errorf("message holds a raw control character: %q", got)
	}
}

func TestProgramTimeoutMessageWithoutSpecialFiles(t *testing.T) {
	got := ProgramTimeout{Program: "go", Args: []string{"vet"}, Deadline: 1500 * time.Microsecond}.Message()
	for _, want := range []string{`"go" did not finish within 2ms`, "no named pipe, device or socket was found", "run the check again"} {
		if !strings.Contains(got, want) {
			t.Errorf("message lacks %q:\n%s", want, got)
		}
	}
}

// Every value is bounded: at most 20 arguments of 200 characters, and 10
// special files with paths of 200, with how many more there were.
func TestProgramTimeoutMessageIsBounded(t *testing.T) {
	timeout := ProgramTimeout{Program: "node", Deadline: time.Minute}
	for i := range 25 {
		timeout.Args = append(timeout.Args, fmt.Sprintf("%d-%s", i, strings.Repeat("a", 300)))
	}
	for i := range 13 {
		timeout.Special = append(timeout.Special, SpecialFile{Path: fmt.Sprintf("/r/%d%s", i, strings.Repeat("p", 300)), Kind: SpecialSocket})
	}
	got := timeout.Message()
	for _, want := range []string{
		`"19-` + strings.Repeat("a", 197) + `"...`,
		"and 5 more arguments",
		`"/r/9` + strings.Repeat("p", 196) + `"... is a socket`,
		"and 3 more special files",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("message lacks %q", want)
		}
	}
	for _, unwanted := range []string{`"20-`, `"/r/10`} {
		if strings.Contains(got, unwanted) {
			t.Errorf("message shows %s, past the limit", unwanted)
		}
	}
}

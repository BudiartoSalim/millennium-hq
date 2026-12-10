package boundedio

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// endless names the variable that makes the test binary print without end.
const endless = "MILLENNIUM_TEST_ENDLESS_OUTPUT"

// TestMain lets the test binary stand in for a command that prints
// without end.
func TestMain(m *testing.M) {
	if os.Getenv(endless) == "1" {
		line := []byte(strings.Repeat("x", 63) + "\n")
		for {
			if _, err := os.Stdout.Write(line); err != nil {
				os.Exit(1)
			}
		}
	}
	os.Exit(m.Run())
}

// Refuse keeps output up to the limit, exactly, and makes anything past it
// an error, never the part it kept; KeepHead keeps the head and accepts
// every write. A mode it does not know refuses.
func TestBufferModes(t *testing.T) {
	tests := []struct {
		name      string
		mode      Mode
		writes    []string
		want      string
		wantErr   bool
		wantShown string
	}{
		{"refuse, within", Refuse, []string{"ab", "cd"}, "abcd", false, "abcd"},
		{"refuse, at the limit", Refuse, []string{"abcde"}, "abcde", false, "abcde"},
		{"refuse, past it in one write", Refuse, []string{"abcdef"}, "", true, ""},
		{"refuse, past it over writes", Refuse, []string{"abc", "def"}, "", true, "abc"},
		{"keep-head, within", KeepHead, []string{"ab"}, "ab", false, "ab"},
		{"keep-head, past it", KeepHead, []string{"abc", "def", "gh"}, "abcde", false, "abcde"},
		{"an unknown mode refuses", Mode("trim"), []string{"abcdef"}, "", true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := New(5, tt.mode)
			writeAll(t, b, tt.writes)
			got, err := b.Bytes()
			if (err != nil) != tt.wantErr || string(got) != tt.want {
				t.Fatalf("Bytes() = %q, %v; want %q, error %v", got, err, tt.want, tt.wantErr)
			}
			if err != nil && (!errors.Is(err, ErrLimit) || !strings.Contains(err.Error(), "more than 5 bytes")) {
				t.Fatalf("Bytes() error = %v, want ErrLimit naming the limit", err)
			}
			if b.String() != tt.wantShown {
				t.Fatalf("String() = %q, want %q", b.String(), tt.wantShown)
			}
		})
	}
}

// writeAll writes each of writes to b, failing the test unless each is
// taken whole or refused with ErrLimit.
func writeAll(t *testing.T, b *Buffer, writes []string) {
	t.Helper()
	for _, w := range writes {
		if n, err := b.Write([]byte(w)); err != nil && !errors.Is(err, ErrLimit) || err == nil && n != len(w) {
			t.Fatalf("Write(%q) = %d, %v; want all of it taken, or ErrLimit", w, n, err)
		}
	}
}

// Every mode is listed.
func TestModes(t *testing.T) {
	if got := Modes(); len(got) != 2 || got[0] != Refuse || got[1] != KeepHead {
		t.Fatalf("Modes() = %q", got)
	}
}

// A refusing buffer as a command's stdout stops a command that prints
// without end, instead of filling memory: the write fails, the pipe
// closes, and the output is an error.
func TestRefuseStopsAnEndlessCommand(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b := New(1<<10, Refuse)
	cmd := exec.CommandContext(t.Context(), self)
	cmd.Env = append(os.Environ(), endless+"=1")
	cmd.Stdout = b
	if err := cmd.Run(); err == nil {
		t.Fatal("the endless command exited 0")
	}
	if _, err := b.Bytes(); !errors.Is(err, ErrLimit) {
		t.Fatalf("Bytes() = %v, want ErrLimit", err)
	}
}

package usecase

import "testing"

// QT-5: the line is anchored at the root and escapes what a .gitignore
// pattern reads as special; gitrepo's tests check each line with real git.
func TestIgnoreLine(t *testing.T) {
	tests := []struct{ dir, want string }{
		{"vendor", "/vendor/"},
		{"web/a", "/web/a/"},
		{"scripts/[x]", `/scripts/\[x\]/`},
		{"a*b", `/a\*b/`},
		{"**", `/\*\*/`},
		{"a?b", `/a\?b/`},
		{`a\b`, `/a\\b/`},
		{"#x", "/#x/"},
		{"!x", "/!x/"},
		{"x ", "/x /"},
		{`sp ace "q" é`, `/sp ace "q" é/`},
	}
	for _, tt := range tests {
		got, ok := IgnoreLine(tt.dir)
		if !ok || got != tt.want {
			t.Errorf("IgnoreLine(%q) = %q, %v; want %q", tt.dir, got, ok, tt.want)
		}
	}
}

// A name that is not printable text, or holds the backtick that delimits
// the line in messages, gets no line, and the way out offers none.
func TestIgnoreLineRefusesWhatItCannotPrint(t *testing.T) {
	for _, dir := range []string{"a\nb", "a\x1b[31mc", "a\tb", "a‮b", "a`b", "a\xffb"} {
		if got, ok := IgnoreLine(dir); ok || got != "" {
			t.Errorf("IgnoreLine(%q) = %q, %v; want no line", dir, got, ok)
		}
		if got := IgnoreWayOut(dir); got != "" {
			t.Errorf("IgnoreWayOut(%q) = %q; want nothing", dir, got)
		}
	}
	const want = ", or add it to .gitignore at the repository's root as the line `/web/\\[x\\]/`"
	if got := IgnoreWayOut("web/[x]"); got != want {
		t.Errorf("IgnoreWayOut(web/[x]) = %q; want %q", got, want)
	}
}

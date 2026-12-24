package domain

import (
	"strings"
	"testing"
)

// Untrusted values are shown quoted, escaped to ASCII and shortened to the
// limit, counted in characters (MR-4); Go messages show at most 200.
func TestQuoteUntrusted(t *testing.T) {
	for _, tt := range []struct {
		value string
		limit int
		want  string
	}{
		{"a\x1b[31m\u00e9", 10, `"a\x1b[31m\u00e9"`},
		{"\u00e9\u00e9\u00e9", 2, `"\u00e9\u00e9"...`},
		{"\u00e9\u00e9", 2, `"\u00e9\u00e9"`},
		{"say \"hi\"\n", 20, `"say \"hi\"\n"`},
		{"\u202eabc", 2, `"\u202ea"...`},
		{"", 0, `""`},
	} {
		if got := QuoteUntrusted(tt.value, tt.limit); got != tt.want {
			t.Errorf("QuoteUntrusted(%q, %d) = %s, want %s", tt.value, tt.limit, got, tt.want)
		}
	}
	if got, want := goShown(strings.Repeat("x", 201)), `"`+strings.Repeat("x", 200)+`"...`; got != want {
		t.Errorf("goShown cuts at %d characters, want 200", len(got)-5)
	}
}

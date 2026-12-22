package domain

import (
	"strings"
	"testing"
)

// SR-24f: a repository's folder comes from files agents can write, so
// every name of one quotes it and bounds it.
func TestSessionNamesQuoteAndBoundTheFolder(t *testing.T) {
	hostile := "/p\n\x1b[2J" + strings.Repeat("x", 500)
	for _, name := range []string{RepositoryAt(hostile), SessionProject(hostile), EnclosingProject(hostile), SessionProjectGuard(SessionProject(hostile))} {
		if strings.ContainsAny(name, "\n\x1b") || strings.Contains(name, strings.Repeat("x", maxRootShown+1)) || !strings.Contains(name, `"/p\n\x1b[2J`) {
			t.Errorf("%q: want the folder quoted and bounded", name)
		}
	}
	if got := SessionProject("/p"); got != "the session's project \"/p\" (`CLAUDE_PROJECT_DIR`), which every Stop of this session checks" {
		t.Errorf("SessionProject = %q", got)
	}
	if got := SessionProjectGuard(EnclosingProject("/mono")); !strings.HasPrefix(got, `in "/mono", an opted-in repository around the session's project`) ||
		!strings.HasSuffix(got, "whose rules apply to every tool call of this session") {
		t.Errorf("SessionProjectGuard = %q", got)
	}
}

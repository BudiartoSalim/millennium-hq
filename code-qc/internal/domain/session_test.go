package domain

import (
	"strings"
	"testing"
)

// SR-24f: a repository's folder comes from files agents can write, so
// every name of one quotes it and bounds it.
func TestSessionNamesQuoteAndBoundTheFolder(t *testing.T) {
	hostile := "/p\n\x1b[2J" + strings.Repeat("x", 500)
	for _, name := range []string{RepositoryAt(hostile), SessionProject(hostile, FromProjectDir), SessionProject(hostile, FromHookCwd), EnclosingProject(hostile), SessionProjectGuard(SessionProject(hostile, FromProjectDir)), SessionProjectStop(EnclosingProject(hostile))} {
		if strings.ContainsAny(name, "\n\x1b") || strings.Contains(name, strings.Repeat("x", maxRootShown+1)) || !strings.Contains(name, `"/p\n\x1b[2J`) {
			t.Errorf("%q: want the folder quoted and bounded", name)
		}
	}
	// MR-10: a Stop's heading says which Stops check the project; a
	// guard's, which tool calls its rules apply to; each names it once.
	if got := SessionProjectStop(SessionProject("/p", FromProjectDir)); got != "the session's project \"/p\" (`CLAUDE_PROJECT_DIR`), which every Stop of this session checks" {
		t.Errorf("SessionProjectStop = %q", got)
	}
	if got := SessionProjectGuard(SessionProject("/p", FromProjectDir)); got != "in the session's project \"/p\" (`CLAUDE_PROJECT_DIR`), whose rules apply to every tool call of this session" {
		t.Errorf("SessionProjectGuard = %q", got)
	}
	if got := SessionProjectGuard(EnclosingProject("/mono")); got != `in "/mono", an opted-in repository around the session's project, whose rules apply to every tool call of this session` {
		t.Errorf("SessionProjectGuard = %q", got)
	}
}

// SEC-2 (round 5): without CLAUDE_PROJECT_DIR, as under pi, the project's
// folder is the hook's cwd: the project's name, and a message naming the
// project's folder, say so, and do not name the variable as its source.
func TestTheProjectIsNamedWithWhereItsFolderComesFrom(t *testing.T) {
	tests := []struct {
		source        ProjectFolderSource
		heading, from string
	}{
		{FromProjectDir, "the session's project \"/p\" (`CLAUDE_PROJECT_DIR`)", "the folder the session started in (CLAUDE_PROJECT_DIR)"},
		{FromHookCwd, "the session's project \"/p\" (the hook's `cwd`, as under pi, which sets no `CLAUDE_PROJECT_DIR`)",
			"the hook's working directory (`cwd`), which stands for the session's folder while CLAUDE_PROJECT_DIR is not set (as under pi)"},
	}
	for _, tt := range tests {
		if got := SessionProject("/p", tt.source); got != tt.heading {
			t.Errorf("SessionProject(%d) = %q, want %q", tt.source, got, tt.heading)
		}
		if got := tt.source.Folder(); got != tt.from {
			t.Errorf("Folder(%d) = %q, want %q", tt.source, got, tt.from)
		}
	}
}

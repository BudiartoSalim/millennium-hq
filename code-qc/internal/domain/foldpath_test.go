package domain

import (
	"strings"
	"testing"
)

func TestRelativeFold(t *testing.T) {
	tests := []struct {
		base, target string
		want         string
		ok           bool
	}{
		{"/repo", "/repo/.millennium/config.json", ".millennium/config.json", true},
		{"/repo", "/REPO/Src/A.go", "Src/A.go", true},
		{"/repo", "/repo", "", true},
		{"/", "/etc/x", "etc/x", true},
		{"C:/Users/u/repo", "c:/users/U/Repo/x", "x", true},
		{"/repo", "/repository/x", "", false},
		{"/repo/sub", "/repo", "", false},
		{"/repo", "/other/repo/x", "", false},
		{".millennium", ".Millennium/deps/x.json", "deps/x.json", true},
		{".claude/settings.json", ".claude/settings.json.bak", "", false},
	}
	for _, tt := range tests {
		got, ok := RelativeFold(tt.base, tt.target)
		if got != tt.want || ok != tt.ok {
			t.Errorf("RelativeFold(%q, %q) = %q, %v; want %q, %v", tt.base, tt.target, got, ok, tt.want, tt.ok)
		}
	}
}

func TestWithinFold(t *testing.T) {
	for _, tt := range []struct {
		p, root string
		want    bool
	}{
		{".MILLENNIUM/config.json", ".millennium", true},
		{".millennium", ".millennium", true},
		{"anything", "", true},
		{".millenniumx/config.json", ".millennium", false},
		{"docs/.millennium", ".millennium", false},
	} {
		if got := WithinFold(tt.p, tt.root); got != tt.want {
			t.Errorf("WithinFold(%q, %q) = %v, want %v", tt.p, tt.root, got, tt.want)
		}
	}
}

func TestHasSegmentsFold(t *testing.T) {
	for _, tt := range []struct {
		p, seq string
		want   bool
	}{
		{"/tmp/x/moved/.millennium/config.json", ".millennium", true},
		{".millennium", ".millennium", true},
		{"/home/u/.CLAUDE/Settings.json", ".claude/settings.json", true},
		{"C:/work/.pi/extensions", ".pi/extensions", true},
		{"/repo/.claude/\u017fettings.json", ".claude/settings.json", true},
		{"/repo/.millenniumx/config.json", ".millennium", false},
		{"/repo/x.millennium/config.json", ".millennium", false},
		{"/repo/.claude/x/settings.json", ".claude/settings.json", false},
		{"/repo/.claude", ".claude/settings.json", false},
		{"", ".millennium", false},
		{"C:/repo/.claude/settings.local.json.", ".claude/settings.local.json", true},
		{"C:/repo/.pi/extensions./x.ts", ".pi/extensions", true},
		{"C:/repo/.claude/settings.json::$DATA", ".claude/settings.json", true},
		{"C:/repo/.pi::$INDEX_ALLOCATION/settings.json", ".pi/settings.json", true},
		{"C:/repo/.millennium . ./config.json", ".millennium", true},
		{"C:/repo/.claude/settings.json.bak", ".claude/settings.json", false},
		{"C:/repo/.claude/settings:json", ".claude/settings.json", false},
		{"/r/.git/worktrees/a/commondir", ".git/worktrees/*/commondir", true},
		{"/r/.GIT/Worktrees/b./CommonDir::$DATA", ".git/worktrees/*/commondir", true},
		{"/r/.git/worktrees/commondir", ".git/worktrees/*/commondir", false},
		{"/r/.git/worktrees/a/b/commondir", ".git/worktrees/*/commondir", false},
		{"C:/r/GIT~1/config", ".git/config", true},
		{"C:/r/git~12./hooks/x", ".git/hooks", true},
		{"C:/r/GIT~/config", ".git/config", false},
		{"C:/r/GIT~1A/config", ".git/config", false},
		{"C:/r/CLAUDE~1/settings.json", ".claude/settings.json", true},
		{"C:/r/.git/WORKTR~1/a/COMMON~1", ".git/worktrees/*/commondir", true},
		{"C:/r/CLAUDE~1/SETTIN~1", ".claude/settings.json", false},
	} {
		if got := hasSegmentsFold(win32Segments(tt.p), strings.Split(tt.seq, "/")); got != tt.want {
			t.Errorf("hasSegmentsFold(%q, %q) = %v, want %v", tt.p, tt.seq, got, tt.want)
		}
	}
}

func TestEndsWithSegmentsFold(t *testing.T) {
	for _, tt := range []struct {
		p, seq string
		want   bool
	}{
		{".pi", ".pi", true},
		{"sub/.PI", ".pi", true},
		{"/repo/.Claude. ", ".claude", true},
		{"C:/repo/.pi::$DATA", ".pi", true},
		{"a/.claude/settings.json", ".claude/settings.json", true},
		{"sub/.pi/x", ".pi", false},
		{"sub/x.pi", ".pi", false},
		{".pid", ".pi", false},
		{"", ".pi", false},
		{"settings.json", ".claude/settings.json", false},
		{"sub/.git/worktrees/x.", ".git/worktrees/*", true},
		{"sub/.git/worktrees", ".git/worktrees/*", false},
		{"C:/r/Git~3", ".git", true},
	} {
		if got := endsWithSegmentsFold(win32Segments(tt.p), strings.Split(tt.seq, "/")); got != tt.want {
			t.Errorf("endsWithSegmentsFold(%q, %q) = %v, want %v", tt.p, tt.seq, got, tt.want)
		}
	}
}

// A target below where a symlink leads is named below the symlink, in any
// spelling that reaches it.
func TestRebaseFold(t *testing.T) {
	tests := []struct {
		target, from, to string
		want             string
		ok               bool
	}{
		{"/repo/conf/extensions/evil.ts", "/repo/conf/extensions", "/repo/.pi/extensions", "/repo/.pi/extensions/evil.ts", true},
		{"/repo/conf/extensions", "/repo/conf/extensions", "/repo/.pi/extensions", "/repo/.pi/extensions", true},
		{"/REPO/Conf/Extensions/A/b.ts", "/repo/conf/extensions", "/repo/.pi/extensions", "/repo/.pi/extensions/A/b.ts", true},
		{"C:/repo/conf/extensions./x.ts", "C:/repo/conf/extensions", "C:/repo/.pi/extensions", "C:/repo/.pi/extensions/x.ts", true},
		{"C:/repo/conf.json::$DATA", "C:/repo/conf.json", "C:/repo/.claude/settings.json", "C:/repo/.claude/settings.json", true},
		{"/etc/passwd", "/", "/repo/.millennium", "/repo/.millennium/etc/passwd", true},
		{"/repo/conf/extensionsx/x.ts", "/repo/conf/extensions", "/repo/.pi/extensions", "", false},
		{"/repo/conf", "/repo/conf/extensions", "/repo/.pi/extensions", "", false},
		{"/other/conf/extensions/x.ts", "/repo/conf/extensions", "/repo/.pi/extensions", "", false},
	}
	for _, tt := range tests {
		got, ok := RebaseFold(tt.target, tt.from, tt.to)
		if got != tt.want || ok != tt.ok {
			t.Errorf("RebaseFold(%q, %q, %q) = %q, %v; want %q, %v", tt.target, tt.from, tt.to, got, ok, tt.want, tt.ok)
		}
	}
}

// Win32 opens `name:stream` as a stream of name and strips trailing dots
// and spaces, so those spellings name the protected files on Windows.
func TestWin32Name(t *testing.T) {
	for segment, want := range map[string]string{
		"settings.json":          "settings.json",
		"settings.json.":         "settings.json",
		"settings.json .. ":      "settings.json",
		"settings.json::$DATA":   "settings.json",
		"settings.json:x:$DATA":  "settings.json",
		"settings.json. :stream": "settings.json",
		".millennium":            ".millennium",
		".pi.":                   ".pi",
		"..":                     "",
		"":                       "",
	} {
		if got := win32Name(segment); got != want {
			t.Errorf("win32Name(%q) = %q, want %q", segment, got, want)
		}
	}
}

// On a volume that makes 8.3 names, Windows opens each segment of a
// protected path that is not a valid 8.3 name by its short name: `.git` by
// `GIT~1`, or a later number when another name took that one first, and
// `settings.json` by `SETTIN~1.JSO`. A valid 8.3 name (`config`, `hooks`)
// has no other.
func TestIsShortNameFold(t *testing.T) {
	for _, tt := range []struct {
		name, long string
		want       bool
	}{
		{"GIT~1", ".git", true},
		{"git~4", ".git", true},
		{"Git~10", ".git", true},
		{"MILLEN~1", ".millennium", true},
		{"claude~2", ".claude", true},
		{"PI~1", ".pi", true},
		{"SETTIN~1.JSO", "settings.json", true},
		{"settin~3.jso", "settings.local.json", true},
		{"EXTENS~1", "extensions", true},
		{"COMMON~1", "commondir", true},
		{"CONFIG~1.WOR", "config.worktree", true},
		{"WORKTR~1", "worktrees", true},
		{"ſETTIN~1.JSO", "settings.json", true},
		{"GIT~", ".git", false},
		{"GIT~1A", ".git", false},
		{"GIT-1", ".git", false},
		{"XGIT~1", ".git", false},
		{".git", ".git", false},
		{"", ".git", false},
		{"GIT~1", ".pi", false},
		{"GIT~1", "*", false},
		{"SETTIN~1", "settings.json", false},
		{"SETTIN~1.JS", "settings.json", false},
		{"SETTIN~1.JSON", "settings.json", false},
		{"SETTI~1.JSO", "settings.json", false},
		{"CONFIG~1", "config.worktree", false},
		{"CONFIG~1", "config", false},
		{"HOOKS~1", "hooks", false},
		{"GITDIR~1", "gitdir", false},
		{"MODULE~1", "modules", false},
		{"COMMON~1.X", "commondir", false},
		{"SE1A2B~1.JSO", "settings.json", false},
	} {
		if got := isShortNameFold(tt.name, tt.long); got != tt.want {
			t.Errorf("isShortNameFold(%q, %q) = %v, want %v", tt.name, tt.long, got, tt.want)
		}
	}
}

// Windows makes a short name of a long one by dropping its leading dots,
// splitting the rest at its last dot, dropping dots and spaces and
// replacing `+,;=[]` with `_` in each part, and keeping the base's first
// six characters and the extension's first three.
func TestShortNameOf(t *testing.T) {
	for long, want := range map[string]shortName{
		".git":                         {"git", ""},
		".millennium":                  {"millen", ""},
		"commondir":                    {"common", ""},
		"config.worktree":              {"config", "wor"},
		"settings.json":                {"settin", "jso"},
		"settings.local.json":          {"settin", "jso"},
		"This is a long name.txt.html": {"Thisis", "htm"},
		"a+b,c;d=e[f]g.t+t":            {"a_b_c_", "t_t"},
		"..x.y":                        {"x", "y"},
		"a.b c.d e.f":                  {"abcde", "f"},
		"naïveté.md":                   {"naïvet", "md"},
		"x.":                           {"x", ""},
	} {
		if got := shortNameOf(long); got != want {
			t.Errorf("shortNameOf(%q) = %+v, want %+v", long, got, want)
		}
	}
}

// A valid 8.3 name has a base of one to eight characters and an optional
// extension of one to three, of ASCII letters, digits and the punctuation
// a short name allows; Windows gives it no other short name.
func TestIsValidShortName(t *testing.T) {
	for name, want := range map[string]bool{
		"config":          true,
		"hooks":           true,
		"gitdir":          true,
		"modules":         true,
		"README.TXT":      true,
		"a.b":             true,
		"12345678.123":    true,
		"a-b_c~1":         true,
		"A!#$%&'(":        true,
		"@^`{}.~)":        true,
		"":                false,
		".":               false,
		".git":            false,
		"commondir":       false,
		"config.worktree": false,
		"settings.json":   false,
		"abc.1234":        false,
		"a.b.c":           false,
		"x.":              false,
		"a b":             false,
		"a+b":             false,
		"a[b]":            false,
		"naïve":           false,
		"x\x7f":           false,
	} {
		if got := isValidShortName(name); got != want {
			t.Errorf("isValidShortName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestMatchSegmentFold(t *testing.T) {
	for _, tt := range []struct {
		pattern, name string
		want          bool
	}{
		{"api", "API", true},
		{"svc-*", "SVC-Billing", true},
		{"?pi", "Api", true},
		{"services", "\u017fervices", true},
		{"api", "apis", false},
		{"svc-*", "web", false},
	} {
		if got := matchSegmentFold(tt.pattern, tt.name); got != tt.want {
			t.Errorf("matchSegmentFold(%q, %q) = %v, want %v", tt.pattern, tt.name, got, tt.want)
		}
	}
}

func TestContainsFold(t *testing.T) {
	for _, tt := range []struct {
		s, sub string
		want   bool
	}{
		{"cp x .MILLENNIUM/config.json", ".millennium", true},
		{"tee .claude/\u017fettings.json", ".claude/settings.json", true},
		{"rm -rf .Pi/Extensions", ".pi/extensions", true},
		{"cat README.md", ".millennium", false},
		{"", "", true},
	} {
		if got := ContainsFold(tt.s, tt.sub); got != tt.want {
			t.Errorf("ContainsFold(%q, %q) = %v, want %v", tt.s, tt.sub, got, tt.want)
		}
	}
}

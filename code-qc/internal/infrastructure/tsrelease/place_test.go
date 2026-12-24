package tsrelease

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// noPlaceFix is the end of the error of a run with no private place: what to
// set.
var noPlaceFix = "set CLAUDE_PLUGIN_DATA (Claude Code sets it for the plugin's hooks), or the user cache directory (" + cacheSetting(runtime.GOOS) +
	"), to a folder outside the repository that you can write"

// assertNoPlace fails unless err is the error of a run with no private
// place: it says that the copy is kept only in one, names each place with
// why it could not be used, in their order, and ends with what to set. It
// never calls a folder a program.
func assertNoPlace(t *testing.T, err error, problems ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error; want the one of a run with no private place")
	}
	msg := err.Error()
	want := "never in the repository or a temporary folder, and no private place can be used: " + strings.Join(problems, "; ") + "; " + noPlaceFix
	if !strings.Contains(msg, want) || !strings.HasSuffix(msg, noPlaceFix) || strings.Contains(msg, "program") {
		t.Fatalf("err = %v\nwant it to end with %s", err, want)
	}
}

// cachePlace is the place in the user cache directory the environment now
// names.
func cachePlace(t *testing.T) string {
	t.Helper()
	dir, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "millennium", "typescript")
}

// setCache points the user cache directory at dir, on every OS.
func setCache(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{"XDG_CACHE_HOME", "HOME", "LocalAppData"} {
		t.Setenv(name, dir)
	}
}

// AC-2, SR-12 (U-16): with neither place set, nothing is kept: the error
// names each place and why, and says what to set, and no folder is made in
// the temporary directory.
func TestNoPlaceWhenNeitherIsSet(t *testing.T) {
	privateEnv(t, false, false)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	kept := false
	_, err := inPrivatePlace(toolpathtest.Trusted(), func(string) error { kept = true; return nil })
	_, cacheErr := os.UserCacheDir()
	assertNoPlace(t, err, "CLAUDE_PLUGIN_DATA is not set", "the user cache directory is not known: "+cacheErr.Error())
	if kept {
		t.Error("something was kept with no place to keep it")
	}
	assertEmpty(t, tmp, "with no private place")
}

// AC-2, SR-12 (QT-3): places that lie in the repository are not private,
// and the error says where agents can write without calling the folder a
// program; nothing is made in them or in a temporary directory there.
func TestNoPlaceInTheRepository(t *testing.T) {
	root := t.TempDir()
	data, cache, tmp := filepath.Join(root, "pd"), filepath.Join(root, "xc"), filepath.Join(root, "tmp")
	mkdir(t, tmp)
	t.Setenv("CLAUDE_PLUGIN_DATA", data)
	setCache(t, cache)
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	_, err := inPrivatePlace(toolpathtest.Trusted(root), func(string) error { return errors.New("kept where agents write") })
	leads := "is refused: its path leads through " + strconv.Quote(root) + ", where agents can write"
	assertNoPlace(t, err,
		"CLAUDE_PLUGIN_DATA, "+strconv.QuoteToASCII(filepath.Join(data, "typescript"))+", "+leads,
		"the user cache directory, "+strconv.QuoteToASCII(cachePlace(t))+", "+leads)
	for _, dir := range []string{data, cache} {
		if _, err := os.Lstat(dir); err == nil {
			t.Errorf("%s was made in the repository", dir)
		}
	}
	assertEmpty(t, tmp, "with both places in the repository")
}

// AC-2, SR-21 (MR-5): a place in a folder that counts because of a worktree
// record is refused with why the folder counts, still without calling the
// folder a program.
func TestNoPlaceInAFolderARecordNames(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_PLUGIN_DATA", filepath.Join(root, "pd"))
	setCache(t, filepath.Join(root, "xc"))
	tools := toolpathtest.Trusted()
	tools.RefuseFolders(toolpath.Folder{Path: root, Origin: "the worktree record r names it"})
	_, err := inPrivatePlace(tools, func(string) error { return errors.New("kept where agents write") })
	leads := "is refused: its path leads through " + strconv.Quote(root) + ", where agents can write; " + strconv.Quote(root) + " counts because the worktree record r names it"
	assertNoPlace(t, err,
		"CLAUDE_PLUGIN_DATA, "+strconv.QuoteToASCII(filepath.Join(root, "pd", "typescript"))+", "+leads,
		"the user cache directory, "+strconv.QuoteToASCII(cachePlace(t))+", "+leads)
}

// A refusal that is not of a folder agents can write is given as it is.
func TestFolderReasonOfAnotherRefusal(t *testing.T) {
	if got := folderReason(errors.New("resolve /x: unknown")); got != "resolve /x: unknown" {
		t.Errorf("folderReason = %q, want the error as it is", got)
	}
}

// AC-2: a place that is not absolute is not used.
func TestNoPlaceThatIsRelative(t *testing.T) {
	privateEnv(t, false, false)
	t.Setenv("CLAUDE_PLUGIN_DATA", "data")
	_, err := inPrivatePlace(toolpathtest.Trusted(), func(string) error { return nil })
	_, cacheErr := os.UserCacheDir()
	assertNoPlace(t, err, "CLAUDE_PLUGIN_DATA, "+strconv.QuoteToASCII(filepath.Join("data", "typescript"))+", is not an absolute path",
		"the user cache directory is not known: "+cacheErr.Error())
}

// AC-2: a place where nothing can be kept gives way to the next; with
// neither, the error says why each failed.
func TestAPlaceThatCannotBeWrittenGivesWay(t *testing.T) {
	data, _ := privateEnv(t, true, true)
	var tried []string
	keep := func(dir string) error {
		tried = append(tried, dir)
		return os.MkdirAll(filepath.Join(dir, "x"), 0o700)
	}
	writeFile(t, filepath.Join(data, "typescript"), "a file, not a folder")
	got, err := inPrivatePlace(toolpathtest.Trusted(), keep)
	if err != nil || got != cachePlace(t) || len(tried) != 2 {
		t.Fatalf("inPrivatePlace = %s, %v after trying %q; want the user cache directory's place", got, err, tried)
	}
	removeFile(t, cachePlace(t))
	writeFile(t, cachePlace(t), "a file, not a folder")
	_, err = inPrivatePlace(toolpathtest.Trusted(), keep)
	if err == nil {
		t.Fatal("something was kept with no place to keep it")
	}
	for _, place := range []string{filepath.Join(data, "typescript"), cachePlace(t)} {
		if want := strconv.QuoteToASCII(place) + ", cannot be used: mkdir "; !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v; want it to say %s", err, want)
		}
	}
}

// The fix names where the user cache directory is on each OS.
func TestCacheSetting(t *testing.T) {
	for goos, want := range map[string]string{
		"linux":   "$XDG_CACHE_HOME, or $HOME/.cache when that is not set",
		"freebsd": "$XDG_CACHE_HOME, or $HOME/.cache when that is not set",
		"darwin":  "$HOME/Library/Caches",
		"windows": "%LocalAppData%",
	} {
		if got := cacheSetting(goos); got != want {
			t.Errorf("cacheSetting(%s) = %q, want %q", goos, got, want)
		}
	}
}

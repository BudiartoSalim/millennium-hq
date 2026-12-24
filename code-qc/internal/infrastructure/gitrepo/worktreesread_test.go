package gitrepo

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// gitListed is the worktrees `git worktree list --porcelain` names in dir,
// each path cleaned; none of them holds a newline.
func gitListed(t *testing.T, dir string) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "worktree", "list", "--porcelain").Output()
	if err != nil {
		t.Fatalf("git worktree list: %v", err)
	}
	var roots []string
	for _, line := range strings.Split(string(out), "\n") {
		if root, ok := strings.CutPrefix(line, "worktree "); ok {
			roots = append(roots, filepath.Clean(filepath.FromSlash(root)))
		}
	}
	return roots
}

// localGit is the version of the git the tests run.
func localGit(t *testing.T) gitVersion {
	t.Helper()
	out, err := exec.Command("git", "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	v, err := parseGitVersion(trimLine(out))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// symlinkOrSkip makes a symlink, or skips where the OS lets this user
// make none (Windows without developer mode).
func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot make a symlink here: %v", err)
		}
		t.Fatal(err)
	}
}

// recordFile is the path of a file of the worktree record named id.
func recordFile(common, id, name string) string {
	return filepath.Join(common, "worktrees", id, name)
}

// rewriteGitdir replaces the gitdir of the record id with what edit makes
// of its content, its trailing newline removed.
func rewriteGitdir(t *testing.T, common, id string, edit func(string) string) {
	t.Helper()
	p := recordFile(common, id, "gitdir")
	content, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, p, edit(strings.TrimRight(string(content), "\n")))
}

// worktreeCase changes a repository made by worktreeRepoIn, its main
// checkout, common directory and linked worktree, into a case to list.
type worktreeCase func(t *testing.T, main, common, linked string)

// setGitdir is a case whose `agent` record's gitdir holds content.
func setGitdir(content string) worktreeCase {
	return func(t *testing.T, _, common, _ string) { writeFile(t, recordFile(common, "agent", "gitdir"), content) }
}

// editGitdir is a case whose `agent` record's gitdir is edited.
func editGitdir(edit func(string) string) worktreeCase {
	return func(t *testing.T, _, common, _ string) { rewriteGitdir(t, common, "agent", edit) }
}

// worktreeCases are the records SR-8 names, each read by the engine as git
// lists it.
var worktreeCases = map[string]worktreeCase{
	"linked and gone": func(*testing.T, string, string, string) {},
	"locked":          func(t *testing.T, main, _, linked string) { gitT(t, main, "worktree", "lock", "--reason", "x", linked) },
	"an empty gitdir": setGitdir(""),
	"a gitdir of white space, which git takes as the record directory": setGitdir(" \t\r\n"),
	"trailing white space": editGitdir(func(s string) string { return s + " \t \n" }),
	"CRLF":                 editGitdir(func(s string) string { return s + "\r\n" }),
	"a vertical tab and a form feed, which git keeps": editGitdir(func(s string) string { return s + "\v\f\n" }),
	"no /.git":                         editGitdir(func(s string) string { return strings.TrimSuffix(s, "/.git") }),
	"the OS's separators":              editGitdir(filepath.FromSlash), // on Windows `\.git`, which git keeps (WIN-1)
	"a relative gitdir":                setGitdir("../../../.claude/worktrees/agent/.git\n"),
	"a relative gitdir to nowhere":     setGitdir("../../../nowhere/x/.git\n"),
	"a relative gitdir of the records": setGitdir("..\n"),
	"a relative gitdir through a link": func(t *testing.T, main, common, _ string) {
		symlinkOrSkip(t, filepath.Join(main, ".claude"), filepath.Join(main, "lnk"))
		writeFile(t, recordFile(common, "agent", "gitdir"), "../../../lnk/worktrees/agent/.git\n")
	},
	"a relative gitdir with .. after a link, taken where the link leads": func(t *testing.T, main, common, _ string) {
		symlinkOrSkip(t, filepath.Join(main, ".claude", "worktrees"), filepath.Join(main, "up"))
		writeFile(t, recordFile(common, "agent", "gitdir"), "../../../up/../worktrees/agent/.git\n")
	},
	"a non-directory entry": func(t *testing.T, _, common, _ string) {
		writeFile(t, filepath.Join(common, "worktrees", "stray"), "/elsewhere/.git\n")
	},
	"a record link to a regular file": func(t *testing.T, _, common, _ string) {
		target := filepath.Join(t.TempDir(), "file")
		writeFile(t, target, "/elsewhere/.git\n")
		symlinkOrSkip(t, target, filepath.Join(common, "worktrees", "file"))
	},
	"a record directory without a gitdir": func(t *testing.T, _, common, _ string) { mkdir(t, filepath.Join(common, "worktrees", "pad")) },
	"a linked record directory": func(t *testing.T, _, common, _ string) {
		moved := filepath.Join(resolvedTempDir(t), "agent")
		if err := os.Rename(filepath.Join(common, "worktrees", "agent"), moved); err != nil {
			t.Fatal(err)
		}
		symlinkOrSkip(t, moved, filepath.Join(common, "worktrees", "agent"))
	},
	"a dangling record link": func(t *testing.T, main, common, _ string) {
		symlinkOrSkip(t, filepath.Join(main, "nowhere"), filepath.Join(common, "worktrees", "dangling"))
	},
	"an unreadable gitdir": func(t *testing.T, _, common, _ string) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("needs POSIX modes and a user they apply to")
		}
		p := recordFile(common, "gone", "gitdir")
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	},
}

// The engine reads the worktree records as git lists them (SR-8): for
// every case, the main checkout and OtherWorktrees from it are the
// worktrees `git worktree list --porcelain` names. git reads relative
// gitdirs from 2.48 on; an older git is no oracle for them.
func TestOtherWorktreesReadsRecordsAsGitLists(t *testing.T) {
	relativeGit := localGit(t).atLeast(gitVersion{2, 48})
	for name, change := range worktreeCases {
		t.Run(name, func(t *testing.T) {
			if strings.Contains(name, "relative") && !relativeGit {
				t.Skip("git before 2.48 lists a relative gitdir as written")
			}
			main, common, linked, _ := worktreeRepoIn(t, dotGit)
			change(t, main, common, linked)
			got, err := open(t, main).OtherWorktrees(t.Context())
			if err != nil {
				t.Fatalf("OtherWorktrees: %v", err)
			}
			assertSameSet(t, append(got, main), gitListed(t, main))
		})
	}
}

// Worktrees git itself adds with relative paths (git 2.48's
// --relative-paths) are read as git lists them.
func TestOtherWorktreesReadsRelativePathsGitWrites(t *testing.T) {
	if !localGit(t).atLeast(gitVersion{2, 48}) {
		t.Skip("git before 2.48 writes no relative paths; worktreeCases covers hand-written ones")
	}
	main, _, linked, _ := worktreeRepoIn(t, dotGit)
	relative := filepath.Join(main, ".claude", "worktrees", "relative")
	gitT(t, main, "worktree", "add", "-q", "--relative-paths", "-b", "relative", relative)
	for _, from := range []string{main, linked, relative} {
		got, err := open(t, from).OtherWorktrees(t.Context())
		if err != nil {
			t.Fatalf("from %s: %v", from, err)
		}
		assertSameSet(t, append(got, filepath.Clean(from)), gitListed(t, main))
	}
}

// A gitdir larger than a path can be, or holding a NUL byte, blocks
// (SR-10), naming the record and the way out.
func TestOtherWorktreesRefusesAnOddGitdir(t *testing.T) {
	for name, content := range map[string]string{
		"over 64 KiB": strings.Repeat("a", maxGitdirSize+1),
		"a NUL byte":  "/x\x00/y/.git\n",
	} {
		t.Run(name, func(t *testing.T) {
			main, common, _, _ := worktreeRepoIn(t, dotGit)
			writeFile(t, recordFile(common, "agent", "gitdir"), content)
			_, err := open(t, main).OtherWorktrees(t.Context())
			assertErrorSays(t, err, recordFile(common, "agent", "gitdir"), "git worktree prune")
		})
	}
	main, common, linked, _ := worktreeRepoIn(t, dotGit)
	padded := filepath.Join(linked, ".git")
	writeFile(t, recordFile(common, "agent", "gitdir"), padded+strings.Repeat(" ", maxGitdirSize-len(padded)))
	if _, err := open(t, main).OtherWorktrees(t.Context()); err != nil {
		t.Fatalf("a gitdir of 64 KiB: %v", err)
	}
}

// assertErrorSays fails unless err mentions each of wants.
func assertErrorSays(t *testing.T, err error, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !errorMatches(err, want) {
			t.Fatalf("err = %v, want it to say %q", err, want)
		}
	}
}

// More than 10,000 records block (SR-10), without reading them all.
func TestOtherWorktreesRefusesTooManyRecords(t *testing.T) {
	main, common, _, _ := worktreeRepoIn(t, dotGit)
	for i := range maxWorktreeRecords - 1 {
		writeFile(t, filepath.Join(common, "worktrees", fmt.Sprintf("stray%d", i)), "")
	}
	if _, err := open(t, main).OtherWorktrees(t.Context()); err == nil || !errorMatches(err, "more than 10000 entries") {
		t.Fatalf("10,001 records: err = %v", err)
	}
	if err := os.Remove(filepath.Join(common, "worktrees", "stray0")); err != nil {
		t.Fatal(err)
	}
	if _, err := open(t, main).OtherWorktrees(t.Context()); err != nil {
		t.Fatalf("10,000 records: %v", err)
	}
}

// The records directory is listed when it is one; without it there is no
// linked worktree, and anything else there blocks (SR-20a).
func TestWorktreeRecords(t *testing.T) {
	dir := t.TempDir()
	if got, exists, err := worktreeRecords(dir); err != nil || !exists || len(got) != 0 {
		t.Fatalf("empty: %v, %v, %v", got, exists, err)
	}
	if got, exists, err := worktreeRecords(filepath.Join(dir, "missing")); err != nil || exists || got != nil {
		t.Fatalf("missing: %v, %v, %v; want no records and no error", got, exists, err)
	}
	file := filepath.Join(dir, "file")
	writeFile(t, file, "")
	if _, exists, err := worktreeRecords(file); !exists || !errorMatches(err, "must be a directory, found a regular file") {
		t.Fatalf("a file: %v, %v; want it refused", exists, err)
	}
	link := filepath.Join(dir, "link")
	if os.Symlink(t.TempDir(), link) == nil { // Windows may not allow links
		if _, exists, err := worktreeRecords(link); !exists || !errorMatches(err, "must be a directory, found a symlink") {
			t.Fatalf("a link to a directory: %v, %v; want it refused", exists, err)
		}
	}
}

// windowsSyntax is how Windows reads a path, for gitdirPath.
var windowsSyntax = pathSyntax{isAbs: windowsIsAbs, volumeName: windowsVolume, isSeparator: windowsSeparator}

// windowsSeparator: Windows separates names with `\` and `/` alike.
func windowsSeparator(c byte) bool { return c == '/' || c == '\\' }

// windowsVolume is the volume a Windows path starts with: a drive letter
// and a colon, or the start of a UNC path; "" for none.
func windowsVolume(p string) string {
	isLetter := len(p) >= 2 && (p[0]|0x20 >= 'a' && p[0]|0x20 <= 'z')
	switch {
	case isLetter && p[1] == ':':
		return p[:2]
	case len(p) >= 2 && windowsSeparator(p[0]) && windowsSeparator(p[1]):
		return p[:2]
	}
	return ""
}

// windowsIsAbs: a UNC path, or a drive followed by a separator.
func windowsIsAbs(p string) bool {
	switch v := windowsVolume(p); {
	case v == "":
		return false
	case v[1] != ':':
		return true
	}
	return len(p) > 2 && windowsSeparator(p[2])
}

// unixSyntax is how Linux and macOS read a path.
var unixSyntax = pathSyntax{
	isAbs:       func(p string) bool { return strings.HasPrefix(p, "/") },
	volumeName:  func(string) string { return "" },
	isSeparator: func(c byte) bool { return c == '/' },
}

// A gitdir is read as git reads it: trailing white space (git's) and
// `/.git` removed, absolute or relative to the record. On Windows a path
// rooted without a drive, as WSL's git writes into the same records, or
// one with a drive and no root, blocks (SR-11).
func TestGitdirPath(t *testing.T) {
	tests := []struct {
		name, content string
		syntax        pathSyntax
		want          string
		kind          pathKind
		wantErr       string
	}{
		{"absolute", "/r/w/.git\n", unixSyntax, "/r/w", pathAbsolute, ""},
		{"CRLF and spaces", "/r/w/.git \t\r\n", unixSyntax, "/r/w", pathAbsolute, ""},
		{"a vertical tab stays", "/r/w/.git\v", unixSyntax, "/r/w/.git\v", pathAbsolute, ""},
		{"/.git only once", "/r/.git/.git", unixSyntax, "/r/.git", pathAbsolute, ""},
		{"no /.git", "/r/w", unixSyntax, "/r/w", pathAbsolute, ""},
		{"relative", "../../w/.git\n", unixSyntax, "../../w", pathRelative, ""},
		{"white space only", " \n", unixSyntax, "", pathRelative, ""},
		{"a Windows path on Linux", "D:/r/w/.git\n", unixSyntax, "D:/r/w", pathRelative, ""},
		{"a backslash on Linux", `\r\w\.git`, unixSyntax, `\r\w\.git`, pathRelative, ""},
		{"Windows, absolute", "D:/r/w/.git\n", windowsSyntax, "D:/r/w", pathAbsolute, ""},
		{"Windows, backslashes keep .git", `D:\r\w\.git`, windowsSyntax, `D:\r\w\.git`, pathAbsolute, ""},
		{"Windows, UNC", "//server/share/w/.git", windowsSyntax, "//server/share/w", pathAbsolute, ""},
		{"Windows, relative", "../../w/.git", windowsSyntax, "../../w", pathRelative, ""},
		{"Windows, a WSL path", "/mnt/d/r/w/.git\n", windowsSyntax, "", 0, `"/mnt/d/r/w", which is neither absolute nor plainly relative`},
		{"Windows, rooted", `\r\w`, windowsSyntax, "", 0, "neither absolute nor plainly relative"},
		{"Windows, a drive without a root", "D:r/w/.git", windowsSyntax, "", 0, "neither absolute nor plainly relative"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, kind, err := gitdirPath(tt.content, tt.syntax)
			if got != tt.want || kind != tt.kind || !errorMatches(err, tt.wantErr) {
				t.Fatalf("gitdirPath(%q) = %q, %v, %v; want %q, %v, error %q", tt.content, got, kind, err, tt.want, tt.kind, tt.wantErr)
			}
		})
	}
}

// A relative gitdir is taken from the record's directory with its links
// followed; the part from the first missing name on is joined as written,
// and a `..` there, or a name below a file, blocks (SR-11).
func TestResolveFromRecord(t *testing.T) {
	root := resolvedTempDir(t)
	record := filepath.Join(root, "repo", ".git", "worktrees", "w")
	mkdir(t, record)
	mkdir(t, filepath.Join(root, "real", "w"))
	writeFile(t, filepath.Join(root, "file"), "")
	symlinkOrSkip(t, filepath.Join(root, "real"), filepath.Join(root, "repo", "lnk"))
	tests := []struct{ rel, want, wantErr string }{
		{"../../../lnk/w", filepath.Join(root, "real", "w"), ""},
		{"../../../lnk/../file", filepath.Join(root, "file"), ""},
		{"../../../lnk/new/x", filepath.Join(root, "real", "new", "x"), ""},
		{"./.", record, ""},
		{"../../../../missing/../x", "", "has a `..` after"},
		{"../../../../file/x", "", "is not a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.rel, func(t *testing.T) {
			got, err := resolveFromRecord(newOSFiles(), record, filepath.FromSlash(tt.rel))
			if got != tt.want || !errorMatches(err, tt.wantErr) {
				t.Fatalf("resolveFromRecord(%q) = %q, %v; want %q, error %q", tt.rel, got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// The main checkout is the common directory's real path without `/.git`;
// a common directory named otherwise is left to git (SR-12).
func TestMainWorktree(t *testing.T) {
	root := resolvedTempDir(t)
	mkdir(t, filepath.Join(root, "main", ".git"))
	mkdir(t, filepath.Join(root, "repo.git"))
	symlinkOrSkip(t, filepath.Join(root, "main"), filepath.Join(root, "link"))
	tests := []struct {
		common, want string
		named        bool
		wantErr      string
	}{
		{filepath.Join(root, "main", ".git"), filepath.Join(root, "main"), true, ""},
		{filepath.Join(root, "link", ".git"), filepath.Join(root, "main"), true, ""},
		{filepath.Join(root, "repo.git"), "", false, ""},
	}
	for _, tt := range tests {
		got, named, err := mainWorktree(newOSFiles(), tt.common)
		if got != tt.want || named != tt.named || !errorMatches(err, tt.wantErr) {
			t.Errorf("mainWorktree(%s) = %q, %v, %v; want %q, %v, error %q", tt.common, got, named, err, tt.want, tt.named, tt.wantErr)
		}
	}
	if runtime.GOOS != "windows" {
		if _, _, err := mainWorktree(newOSFiles(), "/proc/self/x/.git"); !errorMatches(err, "resolve the repository's common git directory") {
			t.Errorf("an unresolvable common directory: err = %v", err)
		}
	}
}

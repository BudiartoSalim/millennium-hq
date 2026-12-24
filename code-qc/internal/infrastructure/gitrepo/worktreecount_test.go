package gitrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// assertCounts fails unless the folders agents can write around from hold
// w, or, when want is false, do not.
func assertCounts(t *testing.T, from, w string, want bool) {
	t.Helper()
	if got := slices.Contains(sessionPaths(t, from), w); got != want {
		t.Fatalf("from %s, %s counts: %v, want %v", from, w, got, want)
	}
}

// setGitfile replaces the `.git` of the worktree at w with a file holding
// content.
func setGitfile(t *testing.T, w, content string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(w, ".git")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(w, ".git"), content)
}

// farWorktree adds a linked worktree outside the main checkout of the
// repository at main, and returns it and its record.
func farWorktree(t *testing.T, main, common string) (w, record string) {
	t.Helper()
	w = filepath.Join(resolvedTempDir(t), "far")
	gitT(t, main, "worktree", "add", "-q", "--detach", w)
	return w, filepath.Join(common, "worktrees", "far")
}

// gitRecord is what git writes into a worktree record's `gitdir` for the
// worktree at w: the path of its `.git` with `/` between names, on Windows
// too, which is the form git removes `/.git` from when it reads the record.
func gitRecord(w string) string {
	return filepath.ToSlash(filepath.Join(w, ".git")) + "\n"
}

// A worktree record anyone who can write the repository can forge makes no
// folder one agents can write unless that folder is a worktree that points
// back to it: a record naming git's folder, the only one on PATH, or a link
// in the repository to it, leaves git usable, and every hook with it
// (SR-17, SEC-1). Without the check, Open blocks here. The folder is git's
// own: a link to git in a folder of the test's would be no git on Windows,
// which looks for git.exe, and for the DLLs git needs beside the link.
func TestAForgedRecordMakesNoFolderCount(t *testing.T) {
	elsewhere(t)
	main, common, linked, gone := worktreeRepoIn(t, dotGit)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	sys := filepath.Dir(git)
	for name, forged := range map[string]func(t *testing.T) string{
		"naming the folder": func(*testing.T) string { return sys },
		"naming a link in the repository to it": func(t *testing.T) string {
			link := filepath.Join(main, "sys")
			symlinkOrSkip(t, sys, link)
			return link
		},
	} {
		t.Run(name, func(t *testing.T) {
			mkdir(t, filepath.Join(common, "worktrees", "forged"))
			writeFile(t, recordFile(common, "forged", "gitdir"), gitRecord(forged(t)))
			t.Setenv("PATH", sys)
			repo, err := Open(t.Context(), main)
			if err != nil {
				t.Fatalf("Open with the only git in %s: %v", sys, err)
			}
			if got, err := repo.Tools().Find("git"); err != nil || got != git {
				t.Fatalf("Find(git) = %q, %v; want %s", got, err, git)
			}
			assertSameSet(t, sessionPaths(t, main), []string{main, linked, gone})
		})
	}
}

// A linked worktree outside the main checkout counts when its `.git` names
// its record: by an absolute path, one relative to the worktree, through a
// link to the record, or itself a link to a gitfile elsewhere. A tool
// refused through it names the record and the fix (SR-17, SR-21).
func TestAWorktreeThatPointsBackCounts(t *testing.T) {
	elsewhere(t)
	main, common, _, _ := worktreeRepoIn(t, dotGit)
	w, record := farWorktree(t, main, common)
	rel, err := filepath.Rel(w, record)
	if err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(filepath.Join(w, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	// Each case writes the whole gitfile: one case's temporary folders are
	// gone in the next.
	for _, tt := range []struct {
		name    string
		gitfile func(t *testing.T)
	}{
		{"as git wrote it", func(t *testing.T) { setGitfile(t, w, string(written)) }},
		{"absolute", func(t *testing.T) { setGitfile(t, w, "gitdir: "+record+"\n") }},
		{"CRLF", func(t *testing.T) { setGitfile(t, w, "gitdir: "+record+"\r\n") }},
		{"relative", func(t *testing.T) { setGitfile(t, w, "gitdir: "+filepath.ToSlash(rel)+"\n") }},
		{"through a link to the record", func(t *testing.T) {
			link := filepath.Join(resolvedTempDir(t), "record")
			symlinkOrSkip(t, record, link)
			setGitfile(t, w, "gitdir: "+link+"\n")
		}},
		{"a link to a gitfile elsewhere", func(t *testing.T) {
			target := filepath.Join(resolvedTempDir(t), "gitfile")
			writeFile(t, target, "gitdir: "+record+"\n")
			relink(t, target, filepath.Join(w, ".git"))
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.gitfile(t)
			assertCounts(t, main, w, true)
			err := open(t, main).Tools().Check(filepath.Join(w, "bin"))
			assertSays(t, err, strconv.QuoteToASCII(w)+", where agents can write", "the worktree record "+strconv.QuoteToASCII(record), "git worktree remove --force "+strconv.QuoteToASCII(w), "git worktree prune")
		})
	}
}

// assertSays fails unless err mentions each of wants.
func assertSays(t *testing.T, err error, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !errorMatches(err, want) {
			t.Errorf("err = %v; want it to say %q", err, want)
		}
	}
}

// What the walks tell of a folder found, and pass on for the refusal, is
// what os.Stat tells of its path: the same folder, by device and inode
// (SR-19). A path that is a link is passed on without it, to be looked up.
func TestFoldersComeWithTheirIdentity(t *testing.T) {
	elsewhere(t)
	main, common, linked, _ := worktreeRepoIn(t, dotGit)
	w, _ := farWorktree(t, main, common)
	project := filepath.Join(resolvedTempDir(t), "project")
	symlinkOrSkip(t, main, project)
	t.Setenv(projectDirVariable, project)
	folders, err := sessionFolders(newOSFiles(), linked)
	if err != nil {
		t.Fatal(err)
	}
	given := map[string]bool{}
	for _, f := range folders.paths {
		if f.Info == nil {
			continue
		}
		given[f.Path] = true
		if info, err := os.Stat(f.Path); err != nil || !os.SameFile(info, f.Info) {
			t.Errorf("%s comes with the identity of another folder (os.Stat: %v)", f.Path, err)
		}
	}
	for _, p := range []string{main, linked, w} {
		if !given[p] {
			t.Errorf("%s comes without its identity", p)
		}
	}
	if given[project] {
		t.Errorf("%s, a link, comes with an identity", project)
	}
}

// A linked worktree whose `.git` is missing, reaches nothing, is a
// repository of its own, or names anything but its record does not count;
// one whose `.git` cannot be read, or is no gitfile, does (SR-17).
func TestAWorktreeCountsByItsGitfile(t *testing.T) {
	elsewhere(t)
	main, common, _, _ := worktreeRepoIn(t, dotGit)
	w, record := farWorktree(t, main, common)
	file := filepath.Join(resolvedTempDir(t), "file")
	writeFile(t, file, "")
	for name, tt := range map[string]struct {
		gitfile func(t *testing.T)
		counts  bool
	}{
		"missing":                 {func(t *testing.T) { removeAll(t, filepath.Join(w, ".git")) }, false},
		"a directory":             {func(t *testing.T) { removeAll(t, filepath.Join(w, ".git")); mkdir(t, filepath.Join(w, ".git")) }, false},
		"a link to nothing":       {func(t *testing.T) { relink(t, filepath.Join(w, "nowhere"), filepath.Join(w, ".git")) }, false},
		"a link to itself":        {func(t *testing.T) { relink(t, ".git", filepath.Join(w, ".git")) }, false},
		"another record":          {func(t *testing.T) { setGitfile(t, w, "gitdir: "+recordFile(common, "agent", "")+"\n") }, false},
		"the common directory":    {func(t *testing.T) { setGitfile(t, w, "gitdir: "+common+"\n") }, false},
		"a path that is missing":  {func(t *testing.T) { setGitfile(t, w, "gitdir: "+record+"x\n") }, false},
		"a path below a file":     {func(t *testing.T) { setGitfile(t, w, "gitdir: "+filepath.Join(file, "x")+"\n") }, false},
		"no gitfile":              {func(t *testing.T) { setGitfile(t, w, "x") }, true},
		"an empty gitdir":         {func(t *testing.T) { setGitfile(t, w, "gitdir: \n") }, true},
		"a NUL byte":              {func(t *testing.T) { setGitfile(t, w, "gitdir: "+record+"\x00\n") }, true},
		"larger than any gitfile": {func(t *testing.T) { setGitfile(t, w, "gitdir: "+strings.Repeat("x", maxGitdirSize)) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			tt.gitfile(t)
			assertCounts(t, main, w, tt.counts)
		})
	}
}

// relink makes link a symlink to target, replacing what is there.
func relink(t *testing.T, target, link string) {
	t.Helper()
	removeAll(t, link)
	symlinkOrSkip(t, target, link)
}

// A worktree inside the main checkout counts without a look at its `.git`,
// unless a link lies on the way; a worktree behind a link in the checkout
// still counts when it points back, and a tool there is refused (SR-17).
func TestAWorktreeInsideACountedFolder(t *testing.T) {
	elsewhere(t)
	main, common, linked, _ := worktreeRepoIn(t, dotGit)
	removeAll(t, filepath.Join(linked, ".git"))
	assertCounts(t, main, linked, true)

	elsewhereDir := resolvedTempDir(t)
	symlinkOrSkip(t, elsewhereDir, filepath.Join(main, "linked"))
	behind := filepath.Join(main, "linked", "w")
	gitT(t, main, "worktree", "add", "-q", "--detach", behind)
	real := filepath.Join(elsewhereDir, "w")
	for _, recorded := range []string{real, behind} {
		t.Run("recorded as "+recorded, func(t *testing.T) {
			writeFile(t, recordFile(common, "w", "gitdir"), gitRecord(recorded))
			if err := open(t, main).Tools().Check(filepath.Join(real, "bin")); !errorMatches(err, "where agents can write") {
				t.Fatalf("Check(%s) = %v; want it refused", filepath.Join(real, "bin"), err)
			}
		})
	}
	setGitfile(t, real, "gitdir: "+recordFile(common, "agent", "")+"\n")
	assertCounts(t, main, behind, false)
}

// A main checkout that a `commondir` file names counts only when its `.git`
// is that common directory: a commondir naming a folder with no `.git`
// makes nothing count but the worktree it lies in (SR-18).
func TestTheMainCheckoutACommondirNames(t *testing.T) {
	elsewhere(t)
	main, common, linked, gone := worktreeRepoIn(t, dotGit)
	sys := resolvedTempDir(t)
	for name, tt := range map[string]struct {
		common string
		want   []string
	}{
		"a folder with no .git": {filepath.Join(sys, ".git"), nil},
		"a repository":          {common, []string{main, linked, gone}},
	} {
		t.Run(name, func(t *testing.T) {
			wt := resolvedTempDir(t)
			gitDir := filepath.Join(wt, "gd")
			mkdir(t, gitDir)
			writeFile(t, filepath.Join(wt, ".git"), "gitdir: "+gitDir+"\n")
			writeFile(t, filepath.Join(gitDir, "commondir"), tt.common+"\n")
			assertSameSet(t, sessionPaths(t, wt), append([]string{wt}, tt.want...))
		})
	}
}

// A gitfile is read as git reads it: `gitdir: ` and a path, its line end
// removed, absolute or relative in the OS's syntax. A file without
// `gitdir: `, an empty path, a NUL byte, and on Windows a path rooted
// without a drive or with a drive and no root, name a path that cannot be
// told (SR-17, MR-8).
func TestReadGitfile(t *testing.T) {
	dir := resolvedTempDir(t)
	tests := []struct {
		name, content string
		syntax        pathSyntax
		want          string
		kind          pathKind
	}{
		{"absolute", "gitdir: /r/w\n", unixSyntax, "/r/w", pathAbsolute},
		{"CRLF", "gitdir: /r/w\r\n", unixSyntax, "/r/w", pathAbsolute},
		{"a trailing space stays", "gitdir: /r/w \n", unixSyntax, "/r/w ", pathAbsolute},
		{"relative", "gitdir: ../r/w\n", unixSyntax, "../r/w", pathRelative},
		{"no gitdir", "/r/w\n", unixSyntax, "", pathUnknown},
		{"an empty path", "gitdir: \r\n", unixSyntax, "", pathUnknown},
		{"a NUL byte", "gitdir: /r/\x00w\n", unixSyntax, "", pathUnknown},
		{"Windows, absolute", "gitdir: D:/r/w\n", windowsSyntax, "D:/r/w", pathAbsolute},
		{"Windows, relative", "gitdir: ../w", windowsSyntax, "../w", pathRelative},
		{"Windows, rooted without a drive", "gitdir: /mnt/d/r/w\n", windowsSyntax, "", pathUnknown},
		{"Windows, a drive without a root", "gitdir: D:r/w", windowsSyntax, "", pathUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := filepath.Join(dir, "gitfile")
			writeFile(t, p, tt.content)
			got, kind, err := readGitfile(p, tt.syntax)
			if err != nil || got != filepath.FromSlash(tt.want) || kind != tt.kind {
				t.Fatalf("readGitfile(%q) = %q, %v, %v; want %q, %v", tt.content, got, kind, err, tt.want, tt.kind)
			}
		})
	}
	if _, _, err := readGitfile(filepath.Join(dir, "missing"), hostSyntax); !absent(err) {
		t.Errorf("a missing gitfile: %v, want an error that says nothing is there", err)
	}
	if _, _, err := readGitfile(dir, hostSyntax); err == nil || absent(err) {
		t.Errorf("a directory for a gitfile: %v, want it refused", err)
	}
}

// A path a gitfile names leads to its record when the walk, or else the
// OS, follows it there; one that leads elsewhere or nowhere does not, and
// one whose record cannot be looked at may (SR-17).
func TestNamesRecord(t *testing.T) {
	type namesCase struct {
		name, named, record string
		want                bool
	}
	record := resolvedTempDir(t)
	tests := []namesCase{
		{"the record", record, record, true},
		{"another folder", filepath.Dir(record), record, false},
		{"a missing path", record + "x", record, false},
		{"a record that cannot be looked at", record, filepath.Join(record, "missing"), true},
	}
	if link := filepath.Join(resolvedTempDir(t), "link"); os.Symlink(record, link) == nil { // Windows may not allow links
		tests = append(tests, namesCase{"a link to it", link, record, true},
			namesCase{"through a link and back", link + string(filepath.Separator) + ".." + string(filepath.Separator) + filepath.Base(record), record, true})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := namesRecord(newOSFiles(), tt.named, tt.record); got != tt.want {
				t.Fatalf("namesRecord(%s, %s) = %v, want %v", tt.named, tt.record, got, tt.want)
			}
		})
	}
}

// A record and the worktree it names come from files agents can write: the
// reason a folder counts shows them quoted, escaped and cut short (MR-6).
func TestRecordOriginQuotesItsPaths(t *testing.T) {
	long := "/w/" + strings.Repeat("x", maxPathShown)
	origin := recordOrigin("/r/records/a\x1b[31m\n", long)
	for _, want := range []string{`the worktree record "/r/records/a\x1b[31m\n" names it`, "--force " + strconv.QuoteToASCII(long[:maxPathShown]) + "..."} {
		if !strings.Contains(origin, want) {
			t.Errorf("recordOrigin = %s; want it to say %s", origin, want)
		}
	}
	if strings.ContainsAny(origin, "\x1b\n") {
		t.Errorf("recordOrigin = %q; want no control character in it", origin)
	}
}

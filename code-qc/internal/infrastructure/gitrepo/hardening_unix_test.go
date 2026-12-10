//go:build !windows

package gitrepo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"millennium-code-qc/internal/domain"
)

// These tests give a repository's config programs that leave a marker file
// when git runs them, and check that the engine's git calls run none. Git
// runs filter commands through sh, so they run on Unix only.

// markers is a directory outside every repository for marker files.
type markers string

func newMarkers(t *testing.T) markers { return markers(t.TempDir()) }

// command is a shell command that leaves the marker name, then runs then.
func (m markers) command(name, then string) string {
	return "touch '" + filepath.Join(string(m), name) + "'; " + then
}

// assertNone fails the test for every marker left.
func (m markers) assertNone(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(string(m))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("git ran a program the repository's config names: marker %q exists", e.Name())
	}
}

// statDirty rewrites files with the content they have, under another
// modification time, so git must read them, through their filters, to
// tell whether they changed.
func statDirty(t *testing.T, dir string, names ...string) {
	t.Helper()
	later := time.Now().Add(time.Hour)
	for _, name := range names {
		path := filepath.Join(dir, filepath.FromSlash(name))
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		write(t, dir, name, string(data))
		if err := os.Chtimes(path, later, later); err != nil {
			t.Fatal(err)
		}
	}
}

// assertReadsWithoutPrograms runs both working-tree diffs on repo: each
// succeeds, finds no change, and runs nothing the config names.
func assertReadsWithoutPrograms(t *testing.T, repo *Repository, m markers, files ...string) {
	t.Helper()
	assertChanges(t, changes(t, repo, ""))
	for _, f := range files {
		if lines, err := repo.ChangedLines(t.Context(), "HEAD", f); err != nil || len(lines.Ranges) != 0 {
			t.Fatalf("ChangedLines(%s) = %+v, %v; want no change", f, lines, err)
		}
	}
	m.assertNone(t)
}

// SR-20: every driver is neutralised, whatever its name: "a=b", which -c
// would split at "=", "-x", which looks like an option, and "A.B", which
// holds a dot. Each has a clean and a process command that leave markers.
func TestDiffsRunNoFilterDriver(t *testing.T) {
	dir := newRepo(t)
	m := newMarkers(t)
	write(t, dir, ".gitattributes", "a.txt filter=a=b\nx.txt filter=-x\nab.txt filter=A.B\n")
	write(t, dir, "a.txt", "a\n")
	write(t, dir, "x.txt", "x\n")
	write(t, dir, "ab.txt", "ab\n")
	commitAll(t, dir, "base")
	for _, driver := range []string{"a=b", "-x", "A.B"} {
		gitT(t, dir, "config", "filter."+driver+".clean", m.command(driver+".clean", "cat"))
		gitT(t, dir, "config", "filter."+driver+".process", m.command(driver+".process", "exit 1"))
	}
	statDirty(t, dir, "a.txt", "x.txt", "ab.txt")
	assertReadsWithoutPrograms(t, open(t, dir), m, "a.txt", "x.txt", "ab.txt")
}

// SR-22: a required driver whose commands are emptied would fail every
// read ("clean filter ... failed"), so required is turned off too.
func TestDiffsReadARequiredFilterDriversFiles(t *testing.T) {
	dir := newRepo(t)
	m := newMarkers(t)
	write(t, dir, ".gitattributes", "*.txt filter=crypt\n")
	write(t, dir, "secret.txt", "secret\n")
	commitAll(t, dir, "base")
	gitT(t, dir, "config", "filter.crypt.clean", m.command("crypt.clean", "cat"))
	gitT(t, dir, "config", "filter.crypt.required", "true")
	statDirty(t, dir, "secret.txt")
	assertReadsWithoutPrograms(t, open(t, dir), m, "secret.txt")
}

// U-12: with its filter neutralised, a file is compared as it is on disk,
// so one stored through a filter shows as changed: noise, never a miss.
func TestAFilteredFileShowsAsChanged(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, ".gitattributes", "*.txt filter=upper\n")
	gitT(t, dir, "config", "filter.upper.clean", "tr a-z A-Z")
	write(t, dir, "a.txt", "text\n")
	commitAll(t, dir, "base")
	statDirty(t, dir, "a.txt")
	repo := open(t, dir)
	assertChanges(t, changes(t, repo, ""), domain.ChangedFile{Path: "a.txt", Kind: domain.ChangeModified})
	if lines, err := repo.ChangedLines(t.Context(), "HEAD", "a.txt"); err != nil || len(lines.Ranges) != 1 || lines.Ranges[0] != (domain.LineRange{First: 1, Last: 1}) {
		t.Fatalf("ChangedLines = %+v, %v; want line 1", lines, err)
	}
}

// The environment may already carry config entries; the engine's come
// after them, and theirs still count: here a core.excludesFile that keeps
// an untracked file out of the change, and a filter driver, neutralised.
func TestInheritedConfigEntriesStand(t *testing.T) {
	dir := newRepo(t)
	m := newMarkers(t)
	excludes := filepath.Join(t.TempDir(), "excludes")
	if err := os.WriteFile(excludes, []byte("ignored.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, dir, ".gitattributes", "a.txt filter=inherited\n")
	write(t, dir, "a.txt", "a\n")
	commitAll(t, dir, "base")
	write(t, dir, "ignored.txt", "x")
	statDirty(t, dir, "a.txt")
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "core.excludesFile")
	t.Setenv("GIT_CONFIG_VALUE_0", excludes)
	t.Setenv("GIT_CONFIG_KEY_1", "filter.inherited.clean")
	t.Setenv("GIT_CONFIG_VALUE_1", m.command("inherited.clean", "cat"))
	assertReadsWithoutPrograms(t, open(t, dir), m, "a.txt")
}

// SR-21: what the listing cannot read blocks with the reason: a filter key
// without a driver, and a config git cannot parse. ChangedLines lists the
// filters before any other call, which the broken config would stop first.
func TestDiffsBlockOnAnUnreadableFilterListing(t *testing.T) {
	tests := []struct {
		name, config, want string
	}{
		{"a key without a driver", "[filter]\n\tclean = cat\n", `"filter.clean", which names no filter driver`},
		{"a config git cannot parse", "[filter \"x\"\n", "list the filter drivers in git's config"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := newRepo(t)
			write(t, dir, "a.txt", "a\n")
			commitAll(t, dir, "base")
			repo := open(t, dir)
			appendConfig(t, dir, tt.config)
			if _, err := repo.ChangedLines(t.Context(), "HEAD", "a.txt"); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ChangedLines: err = %v, want %q", err, tt.want)
			}
		})
	}
}

// SR-23: a nested repository's own config is not read: git starts no
// `git status` in it, so its filters cannot run; a change of the commit it
// is at still shows, as a gitlink left out (AC-11).
func TestDiffsRunNothingInANestedRepository(t *testing.T) {
	dir := newRepo(t)
	m := newMarkers(t)
	inner := filepath.Join(dir, "sub")
	gitT(t, dir, "init", "-q", "-b", "main", "sub")
	write(t, inner, ".gitattributes", "f.txt filter=nested\n")
	write(t, inner, "f.txt", "f\n")
	commitAll(t, inner, "inner")
	write(t, dir, "top.txt", "top\n")
	gitT(t, dir, "add", "top.txt", "sub")
	gitT(t, dir, "commit", "-q", "-m", "outer")
	gitT(t, inner, "config", "filter.nested.clean", m.command("nested.clean", "cat"))
	statDirty(t, inner, "f.txt")
	repo := open(t, dir)
	assertReadsWithoutPrograms(t, repo, m, "sub")

	gitT(t, inner, "config", "--unset", "filter.nested.clean")
	gitT(t, inner, "commit", "-q", "--allow-empty", "-m", "moved")
	set, err := repo.Changes(t.Context(), "")
	if err != nil || len(set.Files) != 0 || !slices.Equal(set.LeftOut, []domain.LeftOut{{Path: "sub", Reason: domain.LeftOutGitlink}}) {
		t.Fatalf("Changes = %+v, %v; want only the gitlink sub, left out", set, err)
	}
}

// SR-24: no git call can use a transport, so none fetches, whatever makes
// a remote a promisor: here remote.origin.partialclonefilter alone, in a
// config that allows every protocol. A partial clone fetches the objects it
// lacks, running the remote's uploadpack; reading one fails instead, even
// with GIT_NO_LAZY_FETCH turned off, as git before 2.45 ignores it. The
// same read as a user runs it fetches, which shows the clone would.
func TestNoCallFetches(t *testing.T) {
	m := newMarkers(t)
	clone, blob := bloblessClone(t)
	script := filepath.Join(t.TempDir(), "upload-pack")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+m.command("uploadpack", `exec git-upload-pack "$@"`)+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, clone, "config", "remote.origin.uploadpack", script)

	repo := open(t, clone)
	if data, found, err := repo.ReadAt(t.Context(), "HEAD", "a.go"); err == nil {
		t.Fatalf("ReadAt = %q, %v; want an error for a blob the clone lacks", data, found)
	}
	assertLazyReadFails(t, repo, blob)
	m.assertNone(t)

	if out, err := exec.Command("git", "-C", clone, "cat-file", "blob", blob).CombinedOutput(); err != nil {
		t.Fatalf("git's defaults did not fetch the blob: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(string(m), "uploadpack")); err != nil {
		t.Fatalf("git's defaults fetched without running uploadpack: %v", err)
	}
}

// SR-24 (U-16): the transport allowlist names no helper a repository can
// answer. The promisor's transport may be a remote helper, which git runs
// as `git remote-<name>` and a repository alias answers: one named empty
// (an empty remote.origin.vcs, or a "::x" URL), which an empty allowlist
// allows as the list of one empty name; one named "none", which an
// allowlist of that word allows; and one named "%", the engine's
// allowlist, whose alias git refuses as a key, so it is written as an
// [alias "remote-%"] section, which git runs from 2.54 (U-20). Each alias
// leaves a marker. With GIT_NO_LAZY_FETCH off, as git before 2.45 ignores
// it, the engine's read of a missing blob fails and leaves none; the same
// read under the allowlist that names the helper leaves it, which shows
// the alias runs. For "%" that control runs only on a git that runs the
// section, where only the engine's alias override stops it; an older git
// says in the log that it cannot test the override.
func TestNoRemoteHelperRuns(t *testing.T) {
	tests := []struct {
		name     string
		remote   func(t *testing.T, clone, alias string)
		allowing []string
	}{
		{"an empty vcs", func(t *testing.T, clone, alias string) {
			gitT(t, clone, "config", "remote.origin.vcs", "")
			gitT(t, clone, "config", "alias.remote-", alias)
		}, []string{""}},
		{"a ::x url", func(t *testing.T, clone, alias string) {
			gitT(t, clone, "config", "remote.origin.url", "::x")
			gitT(t, clone, "config", "alias.remote-", alias)
		}, []string{""}},
		{"the vcs none", func(t *testing.T, clone, alias string) {
			gitT(t, clone, "config", "remote.origin.vcs", "none")
			gitT(t, clone, "config", "alias.remote-none", alias)
		}, []string{"none"}},
		// Not named after "%": t.TempDir() takes the test's name, and the
		// file:// URL would read a "%" in it as an escape.
		{"the vcs percent", func(t *testing.T, clone, alias string) {
			gitT(t, clone, "config", "remote.origin.vcs", "%")
			appendConfig(t, clone, "[alias \"remote-%\"]\n\tcommand = \""+alias+"\"\n")
		}, percentControl(t)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMarkers(t)
			clone, blob := bloblessClone(t)
			tt.remote(t, clone, "!"+m.command("helper", "false"))

			assertLazyReadFails(t, open(t, clone), blob)
			m.assertNone(t)

			for _, allow := range tt.allowing {
				assertHelperRuns(t, clone, blob, allow, m)
			}
		})
	}
}

// percentControl is the allowlist under which git, run as a user runs it,
// must run the "%" helper's alias: "%" on a git that runs [alias "<name>"]
// sections, from 2.54, where the engine's alias override is all that stops
// it; none on an older git, which runs no alias named "remote-%" and so
// cannot test the override. Either way it logs which.
func percentControl(t *testing.T) []string {
	t.Helper()
	const section, override = `[alias "remote-%"]`, "alias.remote-%.command="
	if subsectionAliases(t) {
		t.Logf("this git runs %s sections: the vcs percent case tests the engine's %s", section, override)
		return []string{"%"}
	}
	t.Logf("this git does not run %s sections, as git before 2.54 does not: the vcs percent case cannot test the engine's %s (TestEveryCallPassesTheProtectingOptions checks every call passes it)", section, override)
	return nil
}

// subsectionAliases reports whether this git runs an alias defined as an
// [alias "<name>"] section: it defines "probe-%", a name the older alias.*
// keys cannot hold, in a scratch repository and runs it. A run that
// succeeds without leaving the marker, or fails after leaving it, fails
// the test rather than guess.
func subsectionAliases(t *testing.T) bool {
	t.Helper()
	dir := newRepo(t)
	m := newMarkers(t)
	appendConfig(t, dir, "[alias \"probe-%\"]\n\tcommand = \"!"+m.command("probe", "true")+"\"\n")
	out, err := exec.Command("git", "-C", dir, "probe-%").CombinedOutput()
	_, statErr := os.Stat(filepath.Join(string(m), "probe"))
	if (err == nil) != (statErr == nil) {
		t.Fatalf("git probe-%%: %v; marker: %v; want both to succeed or both to fail\n%s", err, statErr, out)
	}
	return err == nil
}

// assertHelperRuns reads blob as git does with GIT_ALLOW_PROTOCOL set to
// allow and lazy fetches on, and fails the test unless the read fails and
// the helper's alias left its marker.
func assertHelperRuns(t *testing.T, clone, blob, allow string, m markers) {
	t.Helper()
	cmd := exec.Command("git", "-C", clone, "cat-file", "blob", blob)
	cmd.Env = append(os.Environ(), "GIT_ALLOW_PROTOCOL="+allow, "GIT_NO_LAZY_FETCH=0")
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("GIT_ALLOW_PROTOCOL=%q: the read fetched the blob: %s", allow, out)
	}
	if _, err := os.Stat(filepath.Join(string(m), "helper")); err != nil {
		t.Fatalf("GIT_ALLOW_PROTOCOL=%q did not run the helper's alias: %v", allow, err)
	}
}

// bloblessClone clones a repository holding a.go without its blobs, over
// file://, and returns the clone and a.go's blob. Only
// remote.origin.partialclonefilter makes origin a promisor, and the
// clone's config allows every protocol.
func bloblessClone(t *testing.T) (clone, blob string) {
	t.Helper()
	src := newRepo(t)
	write(t, src, "a.go", "package a\n")
	commitAll(t, src, "base")
	gitT(t, src, "config", "uploadpack.allowFilter", "true")
	clone = filepath.Join(t.TempDir(), "clone")
	gitT(t, src, "clone", "-q", "--filter=blob:none", "--no-checkout", "file://"+src, clone)
	gitT(t, clone, "config", "--unset", "remote.origin.promisor")
	gitT(t, clone, "config", "--get", "remote.origin.partialclonefilter")
	gitT(t, clone, "config", "protocol.allow", "always")
	gitT(t, clone, "config", "protocol.file.allow", "always")
	out, err := exec.Command("git", "-C", src, "rev-parse", "HEAD:a.go").Output()
	if err != nil {
		t.Fatalf("git rev-parse HEAD:a.go: %v", err)
	}
	return clone, trimLine(out)
}

// assertLazyReadFails reads blob through the engine's git call with
// GIT_NO_LAZY_FETCH off, and fails the test unless the read errors.
func assertLazyReadFails(t *testing.T, repo *Repository, blob string) {
	t.Helper()
	lazy := repo.pinned()
	lazy.env = append(lazy.env, "GIT_NO_LAZY_FETCH=0")
	if data, err := lazy.output(t.Context(), maxSourceBytes, "cat-file", "blob", blob); err == nil {
		t.Fatalf("with GIT_NO_LAZY_FETCH off: cat-file = %q; want an error for a blob the clone lacks", data)
	}
}

// SR-25: Open pins the git directory, common directory and working tree, so
// what an agent can rewrite in its worktree after the config was listed
// changes nothing: its gitfile, naming a git directory with a filter the
// listing never saw; the commondir file of its git directory, naming
// another common directory, with such a filter; or its own config, naming
// another work tree.
func TestRewritingAWorktreeAfterOpenChangesNothing(t *testing.T) {
	tests := map[string]func(t *testing.T, main, linked string, m markers){
		"its gitfile": func(t *testing.T, _, linked string, m markers) {
			decoy := newRepo(t)
			write(t, decoy, "a.txt", "decoy")
			commitAll(t, decoy, "decoy")
			decoyFilter(t, filepath.Join(decoy, ".git"), m)
			write(t, linked, ".git", "gitdir: "+filepath.Join(decoy, ".git")+"\n")
		},
		"its commondir file": func(t *testing.T, main, _ string, m markers) {
			decoy := filepath.Join(t.TempDir(), "decoy.git")
			gitT(t, main, "clone", "-q", "--bare", main, decoy)
			decoyFilter(t, decoy, m)
			write(t, main, ".git/worktrees/agent/commondir", decoy+"\n")
		},
		"its config naming another work tree": func(t *testing.T, main, _ string, _ markers) {
			write(t, main, ".git/worktrees/agent/config.worktree", "[core]\n\tworktree = "+t.TempDir()+"\n")
		},
	}
	for name, rewrite := range tests {
		t.Run(name, func(t *testing.T) {
			main, linked, _ := worktreeRepo(t)
			gitT(t, main, "config", "extensions.worktreeConfig", "true")
			m := newMarkers(t)
			repo := open(t, linked)
			changes(t, repo, "")
			rewrite(t, main, linked, m)
			statDirty(t, linked, "a.txt")

			assertReadsWithoutPrograms(t, repo, m, "a.txt")
			if repo.Root() != linked {
				t.Fatalf("Root() = %q, want %q", repo.Root(), linked)
			}
			if identity, err := repo.Identity(); err != nil || identity != filepath.Join(main, ".git") {
				t.Fatalf("Identity() = %q, %v; want the main checkout's", identity, err)
			}
		})
	}
}

// decoyFilter gives the git directory dir a filter for every file that
// leaves a marker.
func decoyFilter(t *testing.T, dir string, m markers) {
	t.Helper()
	write(t, dir, "info/attributes", "* filter=decoy\n")
	gitT(t, dir, "config", "filter.decoy.clean", m.command("decoy.clean", "cat"))
}

// SR-26: a directory laid out as a bare repository, whose config names a
// work tree elsewhere, is not taken for a repository; a linked worktree,
// whose git directory is inside .git, still is.
func TestOpenRefusesToDiscoverABareRepository(t *testing.T) {
	_, linked, _ := worktreeRepo(t)
	decoy := t.TempDir()
	bare := filepath.Join(t.TempDir(), "bare")
	gitT(t, decoy, "init", "-q", "--bare", bare)
	gitT(t, bare, "config", "core.bare", "false")
	gitT(t, bare, "config", "core.worktree", decoy)

	repo, err := Open(t.Context(), bare)
	if err == nil || errors.Is(err, ErrNotRepository) || !strings.Contains(err.Error(), "safe.bareRepository") {
		root := ""
		if repo != nil {
			root = repo.Root()
		}
		t.Fatalf("Open(bare) = %q, %v; want it refused", root, err)
	}
	if got := open(t, linked).Root(); got != linked {
		t.Fatalf("a linked worktree: Root() = %q, want %q", got, linked)
	}
}

// SR-27 and SR-30: with a git too old for the working-tree diffs, one whose
// version cannot be read or one that fails to say, Open still finds the
// repository, without --path-format, which such a git lacks: from a
// subdirectory of the main checkout, and from a linked worktree. The calls
// that read objects alone work, so whether the repository is opted in can
// be told; Supported and both working-tree diffs report the git.
func TestOpenFindsARepositoryWithAnOldGit(t *testing.T) {
	main, linked, _ := worktreeRepo(t)
	write(t, main, "sub/b.txt", "b")
	tests := []struct {
		name, version, want string
	}{
		{"too old", `echo "git version 2.30.9"`, "git 2.30 is too old: millennium-code-qc needs git 2.31 or later"},
		{"unreadable", `echo "git version unknown"`, `cannot read git's version from "git version unknown"`},
		{"failing", `echo broken >&2; exit 3`, "ask git for its version: git version: exit status 3: broken"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeGitVersion(t, tt.version)
			common := filepath.Join(main, ".git")
			assertFoundWithAnOldGit(t, filepath.Join(main, "sub"), main, common, common, tt.want)
			assertFoundWithAnOldGit(t, linked, linked, filepath.Join(common, "worktrees", "agent"), common, tt.want)
			if _, err := Open(t.Context(), t.TempDir()); !errors.Is(err, ErrNotRepository) {
				t.Fatalf("outside a repository: err = %v, want ErrNotRepository", err)
			}
			if _, err := Open(t.Context(), filepath.Join(main, "gone")); !errors.Is(err, ErrNoDirectory) {
				t.Fatalf("a directory that does not exist: err = %v, want ErrNoDirectory", err)
			}
		})
	}
}

// assertFoundWithAnOldGit opens dir and checks the locations Open pinned,
// that the object reads work, and that Supported and the working-tree
// diffs report want.
func assertFoundWithAnOldGit(t *testing.T, dir, root, gitDir, common, want string) {
	t.Helper()
	repo := open(t, dir)
	if repo.Root() != root || repo.gitDir != gitDir {
		t.Fatalf("Open(%s): root %q, git directory %q; want %q, %q", dir, repo.Root(), repo.gitDir, root, gitDir)
	}
	if repo.commonDir != common {
		t.Fatalf("Open(%s): common directory %q, want %q", dir, repo.commonDir, common)
	}
	if tracked, err := repo.Tracked(t.Context(), "HEAD", "a.txt"); err != nil || !tracked {
		t.Fatalf("Open(%s): Tracked = %v, %v; want the file found", dir, tracked, err)
	}
	if err := repo.Supported(); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Open(%s): Supported() = %v, want %q", dir, err, want)
	}
	if _, err := repo.Changes(t.Context(), ""); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Open(%s): Changes: err = %v, want %q", dir, err, want)
	}
	if _, err := repo.ChangedLines(t.Context(), "HEAD", "a.txt"); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Open(%s): ChangedLines: err = %v, want %q", dir, err, want)
	}
}

// fakeGitVersion puts a git first on PATH that runs script for `git
// version`, refuses --path-format as a git older than 2.31 does, and runs
// the real git for everything else.
func fakeGitVersion(t *testing.T, script string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	fake := "#!/bin/sh\nfor last; do case \"$last\" in --path-format=*) echo \"error: unknown option '${last#--}'\" >&2; exit 129;; esac; done\n" +
		"if [ \"$last\" = version ]; then\n" + script + "\nexit\nfi\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

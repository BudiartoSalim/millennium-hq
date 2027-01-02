package gitrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

// gitText is what git prints in dir, one trimmed line: the setup of these
// tests asks for ids, and fails loudly when git does.
func gitText(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitOutput(dir, args...)
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out))
}

// replaceRepo is a repository at its base commit with a fake commit holding
// different content, as a replacement points at: HEAD and the working tree
// are at the base, the fake commit exists but is not checked out.
func replaceRepo(t *testing.T) (dir, base, fake string) {
	t.Helper()
	dir = newRepo(t)
	write(t, dir, "a.sh", "good\n")
	commitAll(t, dir, "base")
	base = gitText(t, dir, "rev-parse", "HEAD")
	write(t, dir, "a.sh", "bad\n")
	commitAll(t, dir, "fake")
	fake = gitText(t, dir, "rev-parse", "HEAD")
	gitT(t, dir, "reset", "-q", "--hard", base)
	return dir, base, fake
}

// probe is what the engine reads from a repository at its base: the change
// set, the base's version of a.sh and its changed lines.
type probe struct {
	files    []domain.ChangedFile
	readAt   string
	changed  domain.LineSet
	baseTree string
}

func readProbe(t *testing.T, repo *Repository) probe {
	t.Helper()
	set, err := repo.Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	data, found, err := repo.ReadAt(t.Context(), set.Base, "a.sh")
	if err != nil || !found {
		t.Fatalf("ReadAt(a.sh): %q, %v, %v", data, found, err)
	}
	lines, err := repo.ChangedLines(t.Context(), set.Base, "a.sh")
	if err != nil {
		t.Fatalf("ChangedLines: %v", err)
	}
	return probe{files: set.Files, readAt: string(data), changed: lines, baseTree: set.Base}
}

// SR-1 and AC-1: a replaced commit, tree or blob changes nothing of what
// the engine reads: Changes, ReadAt and ChangedLines report the same with
// the replacement as without it, and gate --base and scope --base, which
// read through these, report the same (E-1, E-3).
func TestReplacementsChangeNothing(t *testing.T) {
	tests := []struct {
		name string
		// replace swaps object for object, after the probe below.
		replace func(t *testing.T, dir, base, fake string)
	}{
		{"commit", func(t *testing.T, dir, base, fake string) { gitT(t, dir, "replace", base, fake) }},
		{"tree", func(t *testing.T, dir, base, fake string) {
			gitT(t, dir, "replace", gitText(t, dir, "rev-parse", base+"^{tree}"), gitText(t, dir, "rev-parse", fake+"^{tree}"))
		}},
		{"blob", func(t *testing.T, dir, base, fake string) {
			gitT(t, dir, "replace", gitText(t, dir, "rev-parse", base+":a.sh"), gitText(t, dir, "rev-parse", fake+":a.sh"))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, base, fake := replaceRepo(t)
			repo := open(t, dir)
			before := readProbe(t, repo)
			if len(before.files) != 0 || before.readAt != "good\n" || len(before.changed.Ranges) != 0 {
				t.Fatalf("the clean repository at its base is not clean: %+v", before)
			}
			tt.replace(t, dir, base, fake)
			after := readProbe(t, open(t, dir))
			if !slices.Equal(after.files, before.files) || after.readAt != before.readAt || !slices.Equal(after.changed.Ranges, before.changed.Ranges) || after.baseTree != before.baseTree {
				t.Fatalf("a replaced %s changed the report: before %+v, after %+v", tt.name, before, after)
			}
		})
	}
}

// AC-1 and E-2: a replacement made in a linked worktree lives in the common
// directory and must not reach the main checkout, nor the worktree itself.
func TestReplacementMadeInALinkedWorktreeReachesNeither(t *testing.T) {
	dir, base, _ := replaceRepo(t)
	linked := filepath.Join(t.TempDir(), "wt")
	gitT(t, dir, "worktree", "add", "-q", "-b", "engineer", linked)
	write(t, linked, "a.sh", "bad\n")
	commitAll(t, linked, "fake")
	fake := gitText(t, linked, "rev-parse", "HEAD")
	// Back at the base before the replacement exists: a checkout made
	// after it would read the replaced tree and write its content.
	gitT(t, linked, "checkout", "-q", "--detach", base)
	gitT(t, linked, "replace", base, fake)

	for _, at := range []string{dir, linked} {
		repo := open(t, at)
		set, err := repo.Changes(t.Context(), "")
		if err != nil {
			t.Fatalf("Changes in %s: %v", at, err)
		}
		if len(set.Files) != 0 {
			t.Fatalf("Changes in %s lists %+v, want nothing: the replacement was followed", at, set.Files)
		}
		data, _, err := repo.ReadAt(t.Context(), set.Base, "a.sh")
		if err != nil || string(data) != "good\n" {
			t.Fatalf("ReadAt in %s = %q, %v; want the base's version", at, data, err)
		}
	}
}

// AC-1: an inherited GIT_REPLACE_REF_BASE, with a replacement made under
// it, changes nothing (E-5).
func TestInheritedReplaceRefBaseChangesNothing(t *testing.T) {
	dir, base, fake := replaceRepo(t)
	gitT(t, dir, "update-ref", "refs/replace-custom/"+base, fake)
	t.Setenv("GIT_REPLACE_REF_BASE", "refs/replace-custom")

	repo := open(t, dir)
	set, err := repo.Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	if len(set.Files) != 0 {
		t.Fatalf("Changes lists %+v, want nothing: GIT_REPLACE_REF_BASE was followed", set.Files)
	}
	data, _, err := repo.ReadAt(t.Context(), set.Base, "a.sh")
	if err != nil || string(data) != "good\n" {
		t.Fatalf("ReadAt = %q, %v; want the base's version", data, err)
	}
}

// AC-1 and SR-1: core.useReplaceRefs=true in the config changes nothing:
// the -c on every call beats it, which a current git alone cannot prove
// for git 2.31, where the config setting wins over the variable (E-12).
// The setting arrives through GIT_CONFIG_COUNT, the channel a config file
// would take.
func TestConfigUseReplaceRefsTrueChangesNothing(t *testing.T) {
	dir, base, fake := replaceRepo(t)
	gitT(t, dir, "replace", base, fake)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.useReplaceRefs")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")

	repo := open(t, dir)
	set, err := repo.Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	if len(set.Files) != 0 {
		t.Fatalf("Changes lists %+v, want nothing: core.useReplaceRefs=true was followed", set.Files)
	}
}

// AC-2 and AC-3: the marks the index carries are listed in Hidden: every
// assume-unchanged, and every skip-worktree while sparse checkout is off.
func TestHiddenListsTheMarks(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "a")
	write(t, dir, "b.txt", "b")
	commitAll(t, dir, "base")
	gitT(t, dir, "update-index", "--assume-unchanged", "a.txt")
	gitT(t, dir, "update-index", "--skip-worktree", "b.txt")

	set, err := open(t, dir).Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	want := []domain.HiddenFile{
		{Path: "a.txt", Mark: domain.HiddenAssumeUnchanged},
		{Path: "b.txt", Mark: domain.HiddenSkipWorktree},
	}
	if !slices.Equal(set.Hidden, want) {
		t.Fatalf("Hidden = %+v, want %+v", set.Hidden, want)
	}
}

// setSparseCheckout sets core.sparseCheckout in the environment of the git
// calls the engine runs, as the repository's config would set it.
func setSparseCheckout(t *testing.T, value string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.sparseCheckout")
	t.Setenv("GIT_CONFIG_VALUE_0", value)
}

// SR-3: the table of each mark against the state of the path and sparse
// checkout: an assume-unchanged mark always hides, whatever sparse checkout
// says, since git never sets it for one; a skip-worktree mark hides unless
// sparse checkout is on and nothing is on disk at the path, where a
// directory counts as present; a file carrying both marks always hides,
// since the assume-unchanged bit does (SEC-1). Older gits keep the mark of
// a file on disk even in a sparse checkout, so the engine looks at the disk
// itself.
func TestHiddenMarkTable(t *testing.T) {
	tests := []struct {
		name   string
		mark   domain.HiddenMark
		state  string
		sparse string
		want   bool
	}{
		{"assume-unchanged, a file, sparse off", domain.HiddenAssumeUnchanged, "file", "", true},
		{"assume-unchanged, a file, sparse on", domain.HiddenAssumeUnchanged, "file", "true", true},
		{"assume-unchanged, nothing, sparse off", domain.HiddenAssumeUnchanged, "absent", "", true},
		{"assume-unchanged, nothing, sparse on", domain.HiddenAssumeUnchanged, "absent", "true", true},
		{"skip-worktree, a file, sparse off", domain.HiddenSkipWorktree, "file", "", true},
		{"skip-worktree, an empty file, sparse off", domain.HiddenSkipWorktree, "empty", "", true},
		{"skip-worktree, a file, sparse on", domain.HiddenSkipWorktree, "file", "true", true},
		{"skip-worktree, an empty file, sparse on", domain.HiddenSkipWorktree, "empty", "true", true},
		{"skip-worktree, a directory, sparse on", domain.HiddenSkipWorktree, "directory", "true", true},
		{"skip-worktree, a directory, sparse off", domain.HiddenSkipWorktree, "directory", "", true},
		{"skip-worktree, nothing, sparse on", domain.HiddenSkipWorktree, "absent", "true", false},
		{"skip-worktree, nothing, sparse off", domain.HiddenSkipWorktree, "absent", "", true},
		{"skip-worktree, a file, sparse explicitly false", domain.HiddenSkipWorktree, "file", "false", true},
		{"skip-worktree+assume-unchanged, a file, sparse off", domain.HiddenSkipWorktreeAssumeUnchanged, "file", "", true},
		{"skip-worktree+assume-unchanged, a file, sparse on", domain.HiddenSkipWorktreeAssumeUnchanged, "file", "true", true},
		{"skip-worktree+assume-unchanged, nothing, sparse off", domain.HiddenSkipWorktreeAssumeUnchanged, "absent", "", true},
		{"skip-worktree+assume-unchanged, nothing, sparse on", domain.HiddenSkipWorktreeAssumeUnchanged, "absent", "true", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := newRepo(t)
			write(t, dir, "a.txt", "a")
			commitAll(t, dir, "base")
			repo := open(t, dir)
			putInState(t, dir, tt.state)
			if tt.sparse != "" {
				setSparseCheckout(t, tt.sparse)
			}
			hidden, err := repo.keepHidden(t.Context(), []markedEntry{{path: "a.txt", mark: tt.mark}})
			if err != nil {
				t.Fatalf("keepHidden: %v", err)
			}
			if tt.want != (len(hidden) == 1) {
				t.Fatalf("keepHidden = %+v, want hidden: %v", hidden, tt.want)
			}
		})
	}
}

// putInState leaves a.txt in the state the table names: a changed file, an
// empty file, a directory at the path, or nothing.
func putInState(t *testing.T, dir, state string) {
	t.Helper()
	switch state {
	case "file":
		write(t, dir, "a.txt", "changed")
	case "empty":
		write(t, dir, "a.txt", "")
	case "directory":
		removeFile(t, dir)
		if err := os.Mkdir(filepath.Join(dir, "a.txt"), 0o755); err != nil {
			t.Fatal(err)
		}
	case "absent":
		removeFile(t, dir)
	}
}

func removeFile(t *testing.T, dir string) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal(err)
	}
}

// AC-3, D2 and E-7 on a current git: with sparse checkout on, a marked
// file that is on disk reports no mark and its edit stays visible, and a
// marked file that is gone is not reported: the index still holds it, so a
// commit keeps it (D2).
func TestSparseCheckoutMarkedFilesOnACurrentGit(t *testing.T) {
	t.Run("on disk", func(t *testing.T) {
		dir := newRepo(t)
		write(t, dir, "a.txt", "a")
		commitAll(t, dir, "base")
		gitT(t, dir, "update-index", "--skip-worktree", "a.txt")
		write(t, dir, "a.txt", "changed")
		setSparseCheckout(t, "true")

		set, err := open(t, dir).Changes(t.Context(), "")
		if err != nil {
			t.Fatalf("Changes: %v", err)
		}
		if len(set.Hidden) != 0 {
			t.Fatalf("Hidden = %+v, want nothing: git dropped the mark of the file on disk", set.Hidden)
		}
		if len(set.Files) != 1 || set.Files[0].Path != "a.txt" {
			t.Fatalf("Files = %+v, want the edit listed", set.Files)
		}
	})
	t.Run("gone", func(t *testing.T) {
		dir := newRepo(t)
		write(t, dir, "a.txt", "a")
		commitAll(t, dir, "base")
		gitT(t, dir, "update-index", "--skip-worktree", "a.txt")
		removeFile(t, dir)
		setSparseCheckout(t, "true")

		set, err := open(t, dir).Changes(t.Context(), "")
		if err != nil {
			t.Fatalf("Changes: %v", err)
		}
		if len(set.Hidden) != 0 {
			t.Fatalf("Hidden = %+v, want nothing (D2): a marked file gone under sparse checkout is not reported", set.Hidden)
		}
	})
}

// SEC-1: a file carrying both marks is never exempted by sparse checkout:
// git tags it with the lower-case s, and the assume-unchanged bit hides
// whatever stands at the path, so a doubly-marked file gone from disk is
// still reported, although the index holds it and a commit keeps it.
func TestDoublyMarkedFileGoneUnderSparseCheckoutIsReported(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "a")
	commitAll(t, dir, "base")
	gitT(t, dir, "update-index", "--assume-unchanged", "a.txt")
	gitT(t, dir, "update-index", "--skip-worktree", "a.txt")
	removeFile(t, dir)
	setSparseCheckout(t, "true")

	set, err := open(t, dir).Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	want := []domain.HiddenFile{{Path: "a.txt", Mark: domain.HiddenSkipWorktreeAssumeUnchanged}}
	if !slices.Equal(set.Hidden, want) {
		t.Fatalf("Hidden = %+v, want %+v: a doubly-marked file gone under sparse checkout was exempted", set.Hidden, want)
	}
}

// AC-3 and E-7: an ordinary sparse checkout passes: git marks the files it
// leaves out skip-worktree and takes them off disk, and reads sparse
// checkout as on, so none of them is hidden.
func TestOrdinarySparseCheckoutPasses(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a/one.txt", "1")
	write(t, dir, "b/two.txt", "2")
	write(t, dir, "top.txt", "3")
	commitAll(t, dir, "base")
	gitT(t, dir, "sparse-checkout", "init", "--cone")
	gitT(t, dir, "sparse-checkout", "set", "a")

	set, err := open(t, dir).Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	if len(set.Hidden) != 0 {
		t.Fatalf("Hidden = %+v, want nothing: an ordinary sparse checkout blocks", set.Hidden)
	}
}

// SR-3: a value core.sparseCheckout holds that git cannot read as a
// boolean is an error, not a guess (fail closed). The setting sits in the
// repository's config, as a broken one does; whatever git call meets it
// first refuses it, and the message names the value.
func TestUnreadableSparseCheckoutIsAnError(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "a")
	commitAll(t, dir, "base")
	repo := open(t, dir)
	gitT(t, dir, "update-index", "--skip-worktree", "a.txt")
	gitT(t, dir, "config", "core.sparseCheckout", "notabool")

	if _, err := repo.Changes(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "notabool") {
		t.Fatalf("Changes: err = %v; want an error naming the value git refused", err)
	}
}

// SR-4 and AC-6: an index the environment names with GIT_INDEX_FILE is not
// the index the engine checks, in the main checkout and in a linked
// worktree: the marks and the changes are the worktree's own (E-6).
func TestInheritedGitIndexFileIsIgnored(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "a")
	write(t, dir, "b.txt", "b")
	write(t, dir, "c.txt", "c")
	commitAll(t, dir, "base")
	linked := filepath.Join(t.TempDir(), "wt")
	gitT(t, dir, "worktree", "add", "-q", "-b", "engineer", linked)

	// An alternate index, holding a mark neither real index has.
	alt := filepath.Join(t.TempDir(), "altindex")
	gitWithEnv(t, alt, dir, "read-tree", "HEAD")
	gitWithEnv(t, alt, dir, "update-index", "--assume-unchanged", "a.txt")
	// The real indexes carry marks of their own, each a different file.
	gitT(t, dir, "update-index", "--assume-unchanged", "b.txt")
	gitT(t, linked, "update-index", "--assume-unchanged", "c.txt")
	write(t, linked, "b.txt", "changed")

	t.Setenv("GIT_INDEX_FILE", alt)
	for _, at := range []string{dir, linked} {
		set, err := open(t, at).Changes(t.Context(), "")
		if err != nil {
			t.Fatalf("Changes in %s: %v", at, err)
		}
		var paths []string
		for _, h := range set.Hidden {
			paths = append(paths, h.Path)
		}
		want := []string{"b.txt"}
		if at == linked {
			want = []string{"c.txt"}
		}
		if !slices.Equal(paths, want) {
			t.Fatalf("Hidden in %s = %q, want %q: the inherited index was read", at, paths, want)
		}
	}
}

// gitWithEnv runs git in dir with GIT_INDEX_FILE set to index, as a caller
// with an index of its own would.
func gitWithEnv(t *testing.T, index, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+index)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// SR-3: a marked submodule entry hides like any marked path: the gates
// would check none of its changes while the index keeps it. A gitlink
// carries the same tags as a file: a skip-worktree gitlink gets S, an
// assume-unchanged one h.
func TestHiddenListsMarkedSubmoduleEntries(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "main.txt", "m")
	commitAll(t, dir, "base")
	const id = "1111111111111111111111111111111111111111"
	gitT(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+id+",sub")
	gitT(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+id+",sub2")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub2"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "update-index", "--assume-unchanged", "sub")
	gitT(t, dir, "update-index", "--skip-worktree", "sub2")

	set, err := open(t, dir).Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	want := []domain.HiddenFile{
		{Path: "sub", Mark: domain.HiddenAssumeUnchanged},
		{Path: "sub2", Mark: domain.HiddenSkipWorktree},
	}
	if !slices.Equal(set.Hidden, want) {
		t.Fatalf("Hidden = %+v, want %+v", set.Hidden, want)
	}
}

// SR-3: the tags of `git ls-files -v` the parser knows, and the output it
// refuses: an unknown tag, or a field that is not a tag, a space and a
// path, is an error rather than a guess. A marked path is checked like any
// listed path; an unmarked one, backslash and all, is left alone (SR-6).
func TestParseMarks(t *testing.T) {
	tests := []markTable{
		{"nothing", "", nil, ""},
		{"cached", "H a.txt\x00", nil, ""},
		{"assume-unchanged", "h a.txt\x00", []markedEntry{{path: "a.txt", mark: domain.HiddenAssumeUnchanged}}, ""},
		{"skip-worktree and both marks", "S a.txt\x00s b.txt\x00", []markedEntry{{path: "a.txt", mark: domain.HiddenSkipWorktree}, {path: "b.txt", mark: domain.HiddenSkipWorktreeAssumeUnchanged}}, ""},
		{"unmerged, one per stage", "M a.txt\x00M a.txt\x00", nil, ""},
		{"a marked path with a backslash", "h dir\\sub.go\x00", nil, "backslash"},
		{"an unmarked path with a backslash", "H dir\\sub.go\x00", nil, ""},
		{"an unknown tag", "Z a.txt\x00", nil, "unexpected git ls-files tag"},
		{"a field without its space", "a.txt\x00", nil, "unexpected git ls-files output"},
		{"a tag alone", "H\x00", nil, "unexpected git ls-files output"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkParseMarks(t, tt)
		})
	}
}

// markTable is one row of the parseMarks table: the output, the entries it
// lists, or the error it refuses.
type markTable struct {
	name    string
	out     string
	want    []markedEntry
	wantErr string
}

// checkParseMarks is one row of the table: the output it refuses, or the
// entries it lists.
func checkParseMarks(t *testing.T, tt markTable) {
	t.Helper()
	got, err := parseMarks([]byte(tt.out))
	if tt.wantErr != "" {
		if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Fatalf("parseMarks(%q) = %+v, %v; want an error mentioning %q", tt.out, got, err, tt.wantErr)
		}
		return
	}
	if err != nil {
		t.Fatalf("parseMarks(%q): %v", tt.out, err)
	}
	if !slices.Equal(got, tt.want) {
		t.Fatalf("parseMarks(%q) = %+v, want %+v", tt.out, got, tt.want)
	}
}

// An unmerged path carries no mark: git refuses to mark one, its diff still
// lists it as changed, and resolving the conflict clears the mark, so the
// M tag hides nothing and the check passes it.
func TestUnmergedEntriesHideNothing(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "c.txt", "v0")
	commitAll(t, dir, "base")
	gitT(t, dir, "checkout", "-q", "-b", "side")
	write(t, dir, "c.txt", "v2")
	commitAll(t, dir, "side")
	gitT(t, dir, "checkout", "-q", "main")
	write(t, dir, "c.txt", "v1")
	commitAll(t, dir, "trunk")
	// The merge conflicts: git exits non-zero, which is the point.
	cmd := exec.Command("git", "-C", dir, "merge", "side")
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("the merge did not conflict: %s", out)
	}

	set, err := open(t, dir).Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes while conflicted: %v", err)
	}
	if len(set.Hidden) != 0 {
		t.Fatalf("Hidden = %+v, want nothing", set.Hidden)
	}
	var found bool
	for _, f := range set.Files {
		found = found || f.Path == "c.txt"
	}
	if !found {
		t.Fatalf("the conflicted file is not listed as changed: %+v", set.Files)
	}
}

//go:build unix

package gitrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"millennium-code-qc/internal/domain"
)

// SR-1: both the variable and the -c option are on every git call, from
// the first to the last: a current git cannot prove the git 2.31 case, in
// which the config setting beats the variable alone (E-12).
func TestEveryGitCallRefusesReplacements(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "a")
	commitAll(t, dir, "base")
	write(t, dir, "a.txt", "b")
	write(t, dir, "new.txt", "n")
	log := recordingGit(t, currentGit)

	repo := open(t, dir)
	set, err := repo.Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	if _, _, err := repo.ReadAt(t.Context(), set.Base, "a.txt"); err != nil {
		t.Fatalf("ReadAt: %v", err)
	}
	if _, err := repo.ChangedLines(t.Context(), set.Base, "a.txt"); err != nil {
		t.Fatalf("ChangedLines: %v", err)
	}

	calls := strings.TrimSpace(recordedCalls(t, log))
	if calls == "" {
		t.Fatal("the recording git ran no calls")
	}
	for _, line := range strings.Split(calls, "\n") {
		if !strings.Contains(line, "-c core.useReplaceRefs=false") || !strings.HasSuffix(line, "repl=1") {
			t.Errorf("a git call lacks the replacement protection: %s", line)
		}
	}
}

// SR-3: a sparse setting the engine cannot read is an error even when
// every other git call works: git 2.31 does not refuse every command over
// a value it cannot read as it does later gits, so the read of the setting
// is where the failure lands. A git that fails only that read stands in
// for the older one.
func TestUnreadableSparseSettingIsAnErrorWhenOnlyTheReadFails(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "a")
	commitAll(t, dir, "base")
	gitT(t, dir, "update-index", "--skip-worktree", "a.txt")
	failingSparseGit(t)

	_, err := open(t, dir).Changes(t.Context(), "")
	if err == nil || !strings.Contains(err.Error(), "core.sparseCheckout") {
		t.Fatalf("Changes: err = %v; want it to name core.sparseCheckout", err)
	}
}

// An unreadable core.sparseCheckout cannot block a repository whose only
// marks carry both bits: the setting is read when an entry can take the
// sparse exemption, and a doubly-marked entry never does (SEC-1), so the
// entry is reported with its mark rather than the read failing.
func TestUnreadableSparseSettingDoesNotBlockADoublyMarkedRepository(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "a")
	commitAll(t, dir, "base")
	gitT(t, dir, "update-index", "--assume-unchanged", "a.txt")
	gitT(t, dir, "update-index", "--skip-worktree", "a.txt")
	failingSparseGit(t)

	set, err := open(t, dir).Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v; want the doubly-marked entry reported, not the sparse read refused", err)
	}
	want := []domain.HiddenFile{{Path: "a.txt", Mark: domain.HiddenSkipWorktreeAssumeUnchanged}}
	if !slices.Equal(set.Hidden, want) {
		t.Fatalf("Hidden = %+v, want %+v", set.Hidden, want)
	}
}

// SR-3: a sparse setting git answers with anything other than true or
// false is an error, not a guess: the read is where the setting is told,
// and a current git always answers true or false, so the fake stands in
// for one that does not.
func TestUnexpectedSparseAnswerIsAnError(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "a")
	commitAll(t, dir, "base")
	gitT(t, dir, "update-index", "--skip-worktree", "a.txt")
	sparseGit(t, "echo yes; exit 0")

	_, err := open(t, dir).Changes(t.Context(), "")
	if err == nil || !strings.Contains(err.Error(), "core.sparseCheckout") {
		t.Fatalf("Changes: err = %v; want it to name core.sparseCheckout", err)
	}
}

// failingSparseGit puts a git first on PATH that refuses
// `config --bool --get core.sparseCheckout` as git does on a value it
// cannot read, and runs the real git for everything else.
func failingSparseGit(t *testing.T) {
	sparseGit(t, "echo 'fatal: bad boolean config value' >&2; exit 128")
}

// sparseGit puts a git first on PATH that answers
// `config --bool --get core.sparseCheckout` with what, and runs the real
// git for everything else.
func sparseGit(t *testing.T, what string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nlast=\nfor a in \"$@\"; do last=$a; done\n" +
		"if [ \"$last\" = core.sparseCheckout ]; then\n  " + what + "\nfi\n" +
		"exec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// PERF-1: the disk checks of the skip-worktree marks run at once, bounded,
// and any check that fails blocks the run: the first error in entry order
// is returned, whatever order the checks finish in (fail closed).
func TestDiskCheckFailureBlocksAndNamesTheFirst(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "a")
	commitAll(t, dir, "base")
	repo := open(t, dir)
	setSparseCheckout(t, "true")

	// a.txt/b.txt cannot be looked at: a.txt is a file, so the path is not
	// a directory on the way (ENOTDIR), and the check fails.
	entries := []markedEntry{
		{path: "a.txt/b.txt", mark: domain.HiddenSkipWorktree},
		{path: "a.txt", mark: domain.HiddenSkipWorktree},
		{path: "a.txt/c.txt", mark: domain.HiddenSkipWorktree},
	}
	_, err := repo.keepHidden(t.Context(), entries)
	if err == nil || !strings.Contains(err.Error(), "a.txt/b.txt") {
		t.Fatalf("keepHidden: err = %v; want it to name the first path that cannot be looked at", err)
	}
}

// SR-6: an unmarked tracked file whose name holds a backslash does not
// block: the marks listing looks at marked paths alone. A changed or
// untracked name with a backslash still blocks, as it always has (QT-6).
func TestUnmarkedBackslashNameDoesNotBlock(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, `dir\sub.go`, "package x")
	commitAll(t, dir, "base")

	set, err := open(t, dir).Changes(t.Context(), "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	if len(set.Hidden) != 0 || len(set.Files) != 0 {
		t.Fatalf("change set = %+v, want nothing: an unmarked name blocked", set)
	}
}

// SR-3: a special file at a marked path counts as absent: Claude Code's
// sandbox puts a device over a protected path whose file is missing, and
// the file is not there to hide. A fifo stands in for the device: inspect
// reads both the same way, and a character device cannot be made without
// root. With sparse checkout off the mark hides whatever stands at the
// path.
func TestSpecialFileAtAMarkedPathCountsAbsent(t *testing.T) {
	tests := []struct {
		name   string
		sparse string
		want   bool
	}{
		{"sparse on", "true", false},
		{"sparse off", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := newRepo(t)
			write(t, dir, "a.txt", "a")
			commitAll(t, dir, "base")
			repo := open(t, dir)
			removeFile(t, dir)
			if err := syscall.Mkfifo(filepath.Join(dir, "a.txt"), 0o644); err != nil {
				t.Fatal(err)
			}
			if tt.sparse != "" {
				setSparseCheckout(t, tt.sparse)
			}
			hidden, err := repo.keepHidden(t.Context(), []markedEntry{{path: "a.txt", mark: domain.HiddenSkipWorktree}})
			if err != nil {
				t.Fatalf("keepHidden: %v", err)
			}
			if tt.want != (len(hidden) == 1) {
				t.Fatalf("keepHidden = %+v, want hidden: %v", hidden, tt.want)
			}
		})
	}
}

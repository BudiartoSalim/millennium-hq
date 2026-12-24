//go:build unix

package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"millennium-code-qc/internal/infrastructure/starter"
)

// pipeRepo is a repository whose committed sub/x.go is changed, with a
// named pipe at name, relative to its root, made after the commit.
func pipeRepo(t *testing.T, name string) (dir, pipe string) {
	t.Helper()
	dir = newRepo(t)
	write(t, dir, "sub/x.go", "package sub\n")
	commitAll(t, dir, "base")
	write(t, dir, "sub/x.go", "package sub\n\nvar X = 1\n")
	pipe = filepath.Join(dir, filepath.FromSlash(name))
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	return dir, pipe
}

// assertTimeoutNames fails unless err is a timeout naming pipe.
func assertTimeoutNames(t *testing.T, err error, pipe string) {
	t.Helper()
	var timeout *starter.TimeoutError
	if !errors.As(err, &timeout) || !strings.Contains(err.Error(), quote(pipe)+" is a named pipe") {
		t.Fatalf("err = %v, want a timeout naming %s", err, pipe)
	}
}

// CR-5: a git call that walks the working tree, such as the listing of
// untracked files, waits on a named pipe at a `.gitignore` in any folder,
// one on a changed path included; its timeout names that pipe, which the
// call's Trees lead the probe to.
func TestATimeoutOfAWalkOfTheTreeNamesAPipeOnAChangedPath(t *testing.T) {
	dir, pipe := pipeRepo(t, "sub/.gitignore")
	repo := open(t, dir)
	ctx, cancel := context.WithTimeout(t.Context(), deadlineForTests)
	defer cancel()
	_, err := repo.Changes(ctx, "")
	assertTimeoutNames(t, err, pipe)
}

// MR-3: a git call asked about one path, which walks no tree, waits on a
// named pipe at a `.gitattributes` in a folder on the way to that path, the
// root's or a subfolder's; its timeout names that pipe, which the call's
// Inputs name: the starter looks only at what they name.
func TestATimeoutOfACallOnAPathNamesTheAttributesOnItsWay(t *testing.T) {
	for _, name := range []string{".gitattributes", "sub/.gitattributes"} {
		t.Run(name, func(t *testing.T) {
			dir, pipe := pipeRepo(t, name)
			repo := open(t, dir)
			ctx, cancel := context.WithTimeout(t.Context(), deadlineForTests)
			defer cancel()
			_, err := repo.ChangedLines(ctx, "HEAD", "sub/x.go")
			assertTimeoutNames(t, err, pipe)
		})
	}
}

// CR-1 (round 5): an ignored node_modules, which git does not walk, holds
// more entries than the probe looks at; a named-pipe `.gitignore` deeper
// in the tracked folders, which git does wait on, is still named on a
// timeout of git's walk, since the probe looks into node_modules last.
func TestATimeoutOfAWalkNamesAPipeBeyondAnIgnoredBulkFolder(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, ".gitignore", "/node_modules/\n")
	write(t, dir, "sub/x.go", "package sub\n")
	write(t, dir, "src/a/b/keep.txt", "kept\n")
	commitAll(t, dir, "base")
	for pkg := range 70 {
		for file := range 64 {
			write(t, dir, fmt.Sprintf("node_modules/pkg%d/index%d.js", pkg, file), "")
		}
	}
	write(t, dir, "sub/x.go", "package sub\n\nvar X = 2\n")
	pipe := filepath.Join(dir, "src", "a", "b", ".gitignore")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	repo := open(t, dir)
	ctx, cancel := context.WithTimeout(t.Context(), deadlineForTests)
	defer cancel()
	_, err := repo.Changes(ctx, "")
	assertTimeoutNames(t, err, pipe)
}

// CR-3 (round 4): git walks every folder that is not ignored, testdata,
// .github, _tools and an unignored node_modules included, which the go
// command and tsc skip; a timeout of git's walk names a named-pipe
// `.gitignore` in each.
func TestATimeoutOfAWalkNamesAPipeInAFolderOnlyGitWalks(t *testing.T) {
	for _, folder := range []string{"testdata", ".github", "_tools", "node_modules"} {
		t.Run(folder, func(t *testing.T) {
			dir := newRepo(t)
			write(t, dir, "sub/x.go", "package sub\n")
			write(t, dir, folder+"/keep.txt", "x\n")
			commitAll(t, dir, "base")
			write(t, dir, "sub/x.go", "package sub\n\nvar X = 1\n")
			pipe := filepath.Join(dir, folder, ".gitignore")
			if err := syscall.Mkfifo(pipe, 0o644); err != nil {
				t.Skipf("cannot create a named pipe here: %v", err)
			}
			repo := open(t, dir)
			ctx, cancel := context.WithTimeout(t.Context(), deadlineForTests)
			defer cancel()
			_, err := repo.Changes(ctx, "")
			assertTimeoutNames(t, err, pipe)
		})
	}
}

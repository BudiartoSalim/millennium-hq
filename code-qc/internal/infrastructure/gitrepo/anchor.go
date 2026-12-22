package gitrepo

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/strictfile"
)

// Git says where the repository is, but a repository's config can make it
// take the working tree from anywhere (core.worktree, also from
// config.worktree with extensions.worktreeConfig), and the environment can
// make it take the repository itself from elsewhere (GIT_DIR,
// GIT_WORK_TREE). Taken as it is, git's answer could point the gates at a
// clean copy of the tree, so a Stop passes while the real tree fails, or at
// /usr/bin, so every tool there is refused. So the engine first finds the
// repository from files, as git would without those settings (an anchor),
// and takes git's answer only when it is that one, by identity (SR-23).

// anchor is a repository as the engine finds it from files alone, before
// git runs: the folder holding the nearest `.git` entry at or above a
// directory, and the git directory and common directory that entry leads
// to.
type anchor struct {
	// root is the folder, with its links followed, or "" when no folder at
	// or above the directory has a `.git` entry, or that cannot be told,
	// as err says.
	root string
	// gitDir and commonDir are where root's `.git` leads, with links
	// followed, or "" when that cannot be told, as err says.
	gitDir, commonDir string
	err               error
	// ids tells which folder a path leads to.
	ids identities
}

// anchorAt is the repository whose `.git` entry is in folder.
func anchorAt(files *osFiles, folder string, ids identities) anchor {
	a := anchor{root: folder, ids: ids}
	a.gitDir, a.err = gitDirOf(files, folder)
	if a.err == nil {
		a.commonDir, a.err = commonDirIn(files, a.gitDir)
	}
	if a.err != nil {
		a.gitDir, a.commonDir = "", ""
	}
	return a
}

// located is where git says the repository is: its top level, git
// directory and common directory, absolute.
type located struct {
	top, gitDir, commonDir string
}

// adopt is the repository Open pins from what git found, found, asked in
// ran. Its root is always the anchor's folder, so no later git call runs,
// and no read goes, where git's answer points (SR-23d). When git's answer
// is the anchor's, its directories are git's; otherwise the repository is
// pinned to the anchor's own where they are known, and Supported reports
// the mismatch, which blocks only an opted-in repository (SR-23c). Without
// an anchor, the root is ran, where git ran.
func (a anchor) adopt(found located, ran string) *Repository {
	repo := &Repository{root: a.root, gitDir: found.gitDir, commonDir: found.commonDir}
	moved := a.mismatch(found)
	if moved == nil {
		return repo
	}
	repo.moved = moved
	if a.gitDir != "" {
		repo.gitDir, repo.commonDir = a.gitDir, a.commonDir
	}
	if a.root == "" {
		repo.root = ran
	}
	return repo
}

// gitVariables are the environment variables that make git take the
// repository from somewhere other than where it would find it.
var gitVariables = []string{"GIT_DIR", "GIT_WORK_TREE"}

// mismatch says how found is not the anchor's repository, or is nil when
// it is: its top level is the anchor's folder, and its git directory and
// common directory are those the folder's `.git` leads to, each by
// identity (SR-23, SR-23b). With GIT_DIR or GIT_WORK_TREE set, git takes
// the repository from them, which no file around the directory shows, so
// that is a mismatch whatever they name (U-26).
func (a anchor) mismatch(found located) error {
	m := &movedError{anchor: a, found: found, variables: setGitVariables()}
	switch {
	case len(m.variables) > 0:
		m.reason = movedByEnvironment
	case a.root == "":
		m.reason = movedWithoutAnchor
	case !a.ids.same(found.top, a.root):
		m.reason = movedWorkTree
	case a.gitDir == "":
		m.reason = movedUnknownGitDir
	case !a.ids.same(found.gitDir, a.gitDir) || !a.ids.same(found.commonDir, a.commonDir):
		m.reason = movedGitDir
	default:
		return nil
	}
	return m
}

// setGitVariables are those of gitVariables set, each as NAME="value",
// quoted.
func setGitVariables() []string {
	var set []string
	for _, name := range gitVariables {
		if value := os.Getenv(name); value != "" {
			set = append(set, name+"="+quote(value))
		}
	}
	return set
}

// failedByEnvironment is the error of git failing, with err, to find the
// repository with GIT_DIR or GIT_WORK_TREE set, in one whose working tree
// holds the committed config: U-26's message, whatever git said (QT-3),
// since that names neither the variable nor the way out (GIT_DIR naming a
// bare repository: "this operation must be run in a work tree"). It is nil
// when neither is set, git gave no answer of its own (a timeout keeps its
// message), or the repository is not opted in.
func (a anchor) failedByEnvironment(err error) error {
	variables := setGitVariables()
	if len(variables) == 0 || !errors.As(err, new(*exec.ExitError)) || a.root == "" || !holdsConfig(a.root) {
		return nil
	}
	return &movedError{anchor: a, variables: variables, reason: movedByEnvironment, cause: err}
}

// notARepository is the error of git saying dir, where it ran, is in no
// repository, with err. When the engine found a `.git` entry at or above
// dir, GIT_DIR, GIT_CEILING_DIRECTORIES or a mount boundary made git look
// elsewhere: a repository whose working tree holds the committed config
// is opted in, so that blocks; any other is outside every repository, as
// git says, and as before (SR-23h).
func (a anchor) notARepository(dir string, err error) error {
	if a.root == "" || !holdsConfig(a.root) {
		return fmt.Errorf("%s: %w", dir, ErrNotRepository)
	}
	return fmt.Errorf("git says %s is in no repository, but the engine found the `.git` of %s, whose working tree holds %s, so this repository is opted in and cannot be checked here: "+
		"GIT_DIR or GIT_CEILING_DIRECTORIES set in the environment the engine was started with, or a mount boundary between the two that git does not cross without GIT_DISCOVERY_ACROSS_FILESYSTEM, makes git look elsewhere; "+
		"start Claude Code or pi from a shell where neither GIT_DIR nor GIT_CEILING_DIRECTORIES is set (`env -u GIT_DIR -u GIT_CEILING_DIRECTORIES claude`), or with GIT_DISCOVERY_ACROSS_FILESYSTEM=1 across a mount: %w",
		domain.QuoteUntrusted(dir, maxPathShown), domain.QuoteUntrusted(a.root, maxPathShown), domain.ConfigPath, err)
}

// maxConfigRead bounds the read of the committed config's file that tells
// whether it is there: far past any real config.
const maxConfigRead = 1 << 20

// holdsConfig reports whether the working tree at root holds the committed
// config's file, read with the one opener (SR-20a), or that cannot be
// told: anything there but nothing counts.
func holdsConfig(root string) bool {
	_, err := strictfile.ReadRegular(filepath.Join(root, filepath.FromSlash(domain.ConfigPath)), maxConfigRead)
	return !absent(err)
}

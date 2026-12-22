package gitrepo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/toolpath"
)

// A hook checks the session's project wherever the agent works (SR-24,
// U-28): the repository CLAUDE_PROJECT_DIR lies in, every enclosing one
// that is opted in, and the working directory's repository as well when
// that is another one. Which repositories those are is told from files
// alone, before git runs, and by identity: no path text and no notion of a
// submodule decides it, since an agent can make a repository anywhere it
// writes and point its gitfile, `commondir` or git directory where it
// likes. A command (gate, audit, ...) acts on its own folder only; there
// CLAUDE_PROJECT_DIR only adds folders agents can write (SR-24e).

// Session is what the engine finds around a directory before git runs:
// the folders agents can write and, for a hook, the repositories it
// checks. Its repositories are opened one at a time, in one goroutine.
type Session struct {
	resolver *Resolver
	folders  *agentFolders
	// here is the repository around the directory, start, and project the
	// project's repositories: the nearest at or above the project's
	// folder, unless it is left out (see walkProject), then each enclosing
	// one (see enclosingRepositories). nearest says whether project begins
	// with the nearest, and source where the project's folder came from.
	// problem says why every hook blocks, or is nil.
	here    anchor
	start   string
	project []anchor
	nearest bool
	source  domain.ProjectFolderSource
	problem error
}

// sessionKind is what a Session is for.
type sessionKind int

const (
	// forHook finds the project's repositories and refuses a
	// CLAUDE_PROJECT_DIR that cannot be the project's (SR-24a).
	forHook sessionKind = iota
	// forCommand finds the folders agents can write only (SR-24e).
	forCommand
)

// FindSession finds what a hook run in dir, the event's working directory,
// checks (see Session).
func FindSession(dir string) (*Session, error) {
	return newSession(newOSFiles(), dir, forHook)
}

// newSession finds the folders agents can write around dir, the engine's
// own working directory and CLAUDE_PROJECT_DIR, and that folder itself
// (SR-1), and, for a hook, the project's repositories. One that is the
// root of a file system does not count (see toolpath.Tools.Refuse).
func newSession(files *osFiles, dir string, kind sessionKind) (*Session, error) {
	start, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("find the directory %s names: %w", dir, err)
	}
	s := &Session{resolver: &Resolver{files: files}, folders: newAgentFolders(files), start: filepath.Clean(start)}
	s.here = s.folders.addAround(start)
	if own, err := os.Getwd(); err == nil { // one that is gone holds no tool
		s.folders.addAround(own)
	}
	s.findProject(kind)
	return s, nil
}

// findProject finds the project's repositories from CLAUDE_PROJECT_DIR. An
// absolute value counts as a folder agents can write whatever else is
// wrong with it; for a hook, any value that cannot be the project's is
// the session's problem (SR-24a). Without the variable a hook takes its
// own cwd as the project's folder (U-34); a command takes nothing (SR-24e).
func (s *Session) findProject(kind sessionKind) {
	value := os.Getenv(projectDirVariable)
	if value == "" {
		if kind == forHook {
			s.walkProject(s.start, domain.FromHookCwd)
		}
		return
	}
	if kind == forHook {
		if _, err := checkProjectDir(value, hostSyntax, os.Stat); err != nil {
			s.problem = err
		}
	}
	if !filepath.IsAbs(value) {
		return
	}
	dir := filepath.Clean(value)
	s.folders.add(dir, "")
	if kind == forCommand {
		s.folders.addAround(dir)
		return
	}
	s.walkProject(dir, domain.FromProjectDir)
}

// walkProject finds the project's repositories from its folder, dir, as
// SR-24b says: the nearest at or above it, then each enclosing one, and a
// folder from dir up to the root that holds the config file but no `.git`
// is the session's problem, unless it has one already. The nearest is left
// out when its `.git` cannot be read and it holds no config file.
func (s *Session) walkProject(dir string, source domain.ProjectFolderSource) {
	s.source = source
	nearest := s.folders.addAround(dir)
	if nearest.root != "" && (nearest.err == nil || holdsConfig(nearest.root)) {
		s.project, s.nearest = append(s.project, nearest), true
	}
	if nearest.root != "" {
		s.project = append(s.project, s.folders.enclosingRepositories(nearest.root)...)
	}
	if s.problem == nil {
		s.problem = missingGitError(s.folders.files, dir, s.ProjectRoots(), source)
	}
}

// Problem says why every hook of the session blocks: CLAUDE_PROJECT_DIR
// cannot be the project's, or the project's `.git` is missing; nil when
// neither.
func (s *Session) Problem() error { return s.problem }

// ProjectRoots are the folders of the project's repositories: the nearest
// at or above CLAUDE_PROJECT_DIR first, then each enclosing one a hook
// checks as well, nearest first.
func (s *Session) ProjectRoots() []string {
	roots := make([]string, len(s.project))
	for i, at := range s.project {
		roots[i] = at.root
	}
	return roots
}

// ProjectRole is which of the project's repositories the one ProjectRoots
// lists at i is: the nearest at or above the project's folder, or one
// around it, told by what the walk found, not by where it is listed, since
// the nearest may be left out (SEC-2, round 5).
func (s *Session) ProjectRole(i int) domain.ProjectRole {
	if i == 0 && s.nearest {
		return domain.NearestRepository
	}
	return domain.EnclosingRepository
}

// ProjectSource is where the project's folder came from:
// CLAUDE_PROJECT_DIR or, without it, the hook's cwd.
func (s *Session) ProjectSource() domain.ProjectFolderSource { return s.source }

// OwnRepository reports whether the directory may lie in a repository that
// is none of the project's, so that a hook opens it as well (see
// OpenOwn): it has a `.git` entry at or above it that is not, by identity,
// the folder of one of the project's, or git may find one no file shows.
func (s *Session) OwnRepository() bool {
	if s.here.root == "" {
		return !outsideRepositories(s.folders.files, s.start)
	}
	for _, at := range s.project {
		if s.folders.ids.same(at.root, s.here.root) {
			return false
		}
	}
	return true
}

// OwnRoot is the folder of the nearest `.git` entry at or above the
// directory, as found from files, or "" when there is none.
func (s *Session) OwnRoot() string { return s.here.root }

// Outside reports whether the directory lies outside the checkout of the
// project's nearest repository, by identity: in another repository, a
// linked worktree of the project included, or in none (SR-24f).
func (s *Session) Outside() bool {
	return len(s.project) > 0 && (s.here.root == "" || !s.folders.ids.same(s.project[0].root, s.here.root))
}

// OpenProject opens the project's repository i, as ProjectRoots lists
// them, with git run in its folder.
func (s *Session) OpenProject(ctx context.Context, i int) (*Repository, error) {
	at := s.project[i]
	return s.open(ctx, at, at.root)
}

// OpenOwn opens the repository dir lies in, the directory or, when that
// no longer exists, one of its parents, with git run in dir.
func (s *Session) OpenOwn(ctx context.Context, dir string) (*Repository, error) {
	at := s.here
	if filepath.Clean(dir) != s.start {
		at = s.folders.addAround(dir)
	}
	return s.open(ctx, at, dir)
}

// open opens the repository at, the one the engine found, asking git in
// ran. The tools it trusts refuse every folder found so far; once git
// answers, the repository's worktrees are refused too. Without a git to
// trust, a ran with no `.git` entry at or above it is outside any
// repository, where the engine has nothing to say: a session started in
// the home folder, which may hold the only git, must not block there.
func (s *Session) open(ctx context.Context, at anchor, ran string) (*Repository, error) {
	tools := toolpath.New(s.resolver)
	tools.RefuseFolders(s.folders.paths...)
	if _, err := tools.Find("git"); err != nil {
		if outsideRepositories(s.folders.files, ran) {
			return nil, fmt.Errorf("%s: %w", ran, ErrNotRepository)
		}
		return nil, fmt.Errorf("git, which the engine needs to find the repository, cannot be run: %w", err)
	}
	repo, err := locateRepository(ctx, gitCall{tools: tools, dir: ran, reads: at.reads()}, at)
	if err != nil {
		return nil, err
	}
	// The root is the anchor's folder, counted already; git's own answer
	// is never added, so core.worktree naming /usr/bin refuses no tool
	// there (SR-23d).
	before := len(s.folders.paths)
	repo.worktrees = s.folders.addWorktrees(repo.commonDir)
	tools.RefuseFolders(s.folders.paths[before:]...)
	return repo, nil
}

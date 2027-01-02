// Package gitrepo reads change sets and history from git. The engine runs on
// repositories that agents modify, outside any sandbox, so its git calls are
// the boundary: a repository's config can name programs git runs for
// whoever calls it, and a gitfile or nested repository can point git at
// config the agent wrote. Every call runs without a shell, refuses
// revisions that look like options, disables core.fsmonitor, ignores
// replacements, refuses to discover a bare repository, and can use no
// transport, so it never fetches; every call after Open names the git
// directory, common directory, working tree and index Open found. Git
// itself is a trusted tool, so it is never one an agent could have
// planted (see toolpath). Only the two diffs
// against the working tree read files through filters, so only they list
// the config's filter drivers and neutralise them (see filters.go): every
// other call reads objects alone, and runs whatever the config's filters
// and git's version.
package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/boundedio"
	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/toolpath"
)

// specialFile matches entries that cannot hold source code. Claude Code's
// sandbox mounts character devices over protected paths, and git then lists
// them as untracked files.
const specialFile = fs.ModeDevice | fs.ModeCharDevice | fs.ModeNamedPipe | fs.ModeSocket

// Repository is a git working tree.
type Repository struct {
	root  string
	tools *toolpath.Tools
	// gitDir and commonDir are the git directory and the common directory
	// Open found, absolute. Every later call names them, and root, so a
	// gitfile or commondir file rewritten after Open cannot point git at
	// another repository's config.
	gitDir, commonDir string
	// worktrees is what Open read of the common directory's worktree
	// records, or nil (see OtherWorktrees).
	worktrees *worktreeListing
	// unsupported says why the git Open found cannot run the working-tree
	// diffs safely, or is nil, and moved how git takes the repository from
	// elsewhere than the engine found it, or is nil (see Supported).
	unsupported, moved error
	// listed makes filterEnv once, for both working-tree diffs (see
	// diffWorkingTree).
	listed    sync.Once
	filterEnv []string
	filterErr error
}

// ErrNotRepository means the directory is not inside a git working tree.
var ErrNotRepository = errors.New("not inside a git repository")

// ErrNoDirectory means the directory does not exist, such as a worktree
// removed while a session was still in it.
var ErrNoDirectory = errors.New("the directory does not exist")

// Open finds the repository containing dir and pins its git directory,
// common directory and working tree. It does so with any git: whether the
// repository is opted in is told from these and from calls that read
// objects alone, and a repository that is not opted in needs nothing more.
// A git too old for the working-tree diffs is asked without the options it
// lacks, and Supported reports it. The folders agents can write are worked
// out from files before git is first looked up (see newSession); git's
// answer adds none of its own (SR-23d): the root is the folder the engine
// found, and only the worktrees of the common directory it pinned are
// added, before any other tool is looked up. It is what a command opens:
// dir's own repository, whatever CLAUDE_PROJECT_DIR names (SR-24e); a hook
// opens those of its Session.
func Open(ctx context.Context, dir string) (*Repository, error) {
	s, err := newSession(newOSFiles(), dir, forCommand)
	if err != nil {
		return nil, err
	}
	return s.OpenOwn(ctx, dir)
}

// locateRepository asks git, run by in, where the repository is, and
// whether that git supports the working-tree diffs, and pins what git
// found as the repository at, the one the engine found, allows (see
// anchor.adopt).
func locateRepository(ctx context.Context, in gitCall, at anchor) (*Repository, error) {
	unsupported, err := gitSupport(ctx, in)
	if err != nil {
		return nil, err
	}
	locate := locateAbsolute
	if unsupported != nil {
		locate = locateFromTop
	}
	found, err := locate(ctx, in, at)
	if err != nil {
		return nil, err
	}
	repo := at.adopt(found, in.dir)
	repo.tools, repo.unsupported = in.tools, unsupported
	return repo, nil
}

// openError says why git could not find a repository in dir, near which
// the engine found at. Git saying it is in none is decided as
// anchor.notARepository says, and any other failure with GIT_DIR or
// GIT_WORK_TREE set in an opted-in repository as anchor.failedByEnvironment
// says. Only a dir that is not there at all, looked
// at without following a final symlink, is ErrNoDirectory: a file, a
// dangling symlink, or a directory git cannot enter or use stays an error
// of its own.
func (a anchor) openError(dir string, err error) error {
	var gitErr *gitError
	if errors.As(err, &gitErr) && strings.Contains(gitErr.stderr, "not a git repository") {
		return a.notARepository(dir, err)
	}
	if moved := a.failedByEnvironment(err); moved != nil {
		return moved
	}
	if _, statErr := os.Lstat(dir); errors.Is(statErr, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", dir, ErrNoDirectory)
	}
	return fmt.Errorf("find repository root: %w", err)
}

// Root is the absolute path of the working tree.
func (r *Repository) Root() string { return r.root }

// Tools finds the trusted tools for this repository: none that lies in, or
// is reached through, the session's folder or any of the repository's
// working trees.
func (r *Repository) Tools() *toolpath.Tools { return r.tools }

// Changes lists files that differ between base and the working tree, staged,
// unstaged and untracked alike, sorted by path, with the tree they were
// compared against. An empty base means HEAD, or the empty tree in a
// repository without commits. Changed gitlinks and untracked nested
// repositories are not files: they are listed apart, in LeftOut. The tracked
// files the index marks to hide from the diff are listed apart too, in
// Hidden (see hidden.go).
func (r *Repository) Changes(ctx context.Context, base string) (domain.ChangeSet, error) {
	tree, err := r.baseTree(ctx, base)
	if err != nil {
		return domain.ChangeSet{}, err
	}
	files, gitlinks, err := r.changedFiles(ctx, base, tree)
	if err != nil {
		return domain.ChangeSet{}, err
	}
	added, nested, err := r.untracked(ctx)
	if err != nil {
		return domain.ChangeSet{}, err
	}
	hidden, err := r.hiddenFiles(ctx)
	if err != nil {
		return domain.ChangeSet{}, err
	}
	files = append(files, added...)
	slices.SortFunc(files, func(a, b domain.ChangedFile) int { return strings.Compare(a.Path, b.Path) })
	return domain.ChangeSet{Base: tree, Files: files, LeftOut: sortedLeftOut(gitlinks, nested), Hidden: hidden}, nil
}

// changedFiles lists what the diff against tree reports, settled, with the
// changed gitlinks apart. The raw format gives each path's new mode, which
// tells a gitlink from a directory that only stands where a file was.
func (r *Repository) changedFiles(ctx context.Context, base, tree string) ([]domain.ChangedFile, []domain.LeftOut, error) {
	diff, err := r.diffWorkingTree(ctx, "diff", "--raw", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty", tree, "--")
	if err != nil {
		return nil, nil, fmt.Errorf("diff against %s: %w", describeBase(base), err)
	}
	entries, err := parseRaw(diff)
	if err != nil {
		return nil, nil, err
	}
	files, gitlinks, err := r.splitGitlinks(entries)
	if err != nil {
		return nil, nil, err
	}
	files, err = r.settle(files, listedByDiff)
	return files, gitlinks, err
}

// Tracked reports whether path exists in revision rev.
func (r *Repository) Tracked(ctx context.Context, rev, path string) (bool, error) {
	if err := checkRevision(rev); err != nil {
		return false, err
	}
	exists, err := r.hasCommit(ctx, rev)
	if err != nil || !exists {
		return false, err
	}
	out, err := r.git(ctx, maxListing, "ls-tree", "--name-only", "-z", rev, "--", path)
	if err != nil {
		return false, fmt.Errorf("look up %s in %s: %w", path, rev, err)
	}
	return len(out) > 0, nil
}

func (r *Repository) baseTree(ctx context.Context, base string) (string, error) {
	if base == "" {
		exists, err := r.hasCommit(ctx, "HEAD")
		if err != nil {
			return "", err
		}
		if !exists {
			return r.emptyTree(ctx)
		}
		base = "HEAD"
	}
	if err := checkRevision(base); err != nil {
		return "", err
	}
	out, err := r.git(ctx, maxLineOutput, "rev-parse", "--verify", "--quiet", base+"^{tree}")
	if err != nil {
		return "", fmt.Errorf("resolve base %q: %w", base, err)
	}
	return trimLine(out), nil
}

// emptyTree asks git for the empty tree's id, which differs between SHA-1
// and SHA-256 repositories.
func (r *Repository) emptyTree(ctx context.Context) (string, error) {
	out, err := r.git(ctx, maxLineOutput, "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return "", fmt.Errorf("compute empty tree: %w", err)
	}
	return trimLine(out), nil
}

func (r *Repository) hasCommit(ctx context.Context, rev string) (bool, error) {
	_, err := r.git(ctx, maxLineOutput, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("resolve %s: %w", rev, err)
	}
	return true, nil
}

// Supported reports why this repository cannot be checked safely here, or
// nil: git takes it from elsewhere than the engine found it (an error that
// wraps port.ErrMovedRepository), or a git older than 2.31 cannot keep the
// working-tree diffs from running the programs the config names for
// filters. Only an opted-in repository needs them, so only one is refused.
func (r *Repository) Supported() error {
	if r.moved != nil {
		return r.moved
	}
	return r.unsupported
}

// git runs a command that reads objects, refs, the index or the worktree
// records, and no file through a filter: it needs no filter listing, so a
// config the engine cannot neutralise, or a git too old to, does not stop
// it. Its output is refused past limit bytes (see gitCall.output).
func (r *Repository) git(ctx context.Context, limit int, args ...string) ([]byte, error) {
	return r.pinned().output(ctx, limit, args...)
}

// diffWorkingTree runs a diff against the working tree, which reads
// stat-dirty files through their filters: with every filter driver
// neutralised. The config is listed once, with the locations pinned, so the
// drivers listed are those of the config every later diff reads. A diff
// prints at most maxListing bytes.
func (r *Repository) diffWorkingTree(ctx context.Context, args ...string) ([]byte, error) {
	r.listed.Do(func() { r.filterEnv, r.filterErr = r.neutralised(ctx) })
	if r.filterErr != nil {
		return nil, r.filterErr
	}
	c := r.pinned()
	c.env = append(c.env, r.filterEnv...)
	return c.output(ctx, maxListing, args...)
}

// pinned is how every git call after Open runs: in root, naming the
// locations Open pinned, and the worktree's own index: a GIT_INDEX_FILE the
// environment inherited (a git hook sets one, SR-4) must not name an index
// the engine does not check. The engine's value comes last in the
// environment, and Go's os/exec removes duplicates from cmd.Env keeping the
// last value of each variable (go/src/os/exec/exec.go), so the engine's
// wins: git reads the first of true duplicates, so without that
// deduplication an inherited variable would win (AC-6).
func (r *Repository) pinned() gitCall {
	return gitCall{tools: r.tools, dir: r.root, env: []string{"GIT_DIR=" + r.gitDir, "GIT_COMMON_DIR=" + r.commonDir, "GIT_WORK_TREE=" + r.root, "GIT_INDEX_FILE=" + filepath.Join(r.gitDir, "index")},
		reads: gitReads{root: r.root, gitDir: r.gitDir, commonDir: r.commonDir}}
}

// neutralised lists the config's filter drivers and gives each empty
// commands, on a git that can take them.
func (r *Repository) neutralised(ctx context.Context) ([]string, error) {
	if r.unsupported != nil {
		return nil, r.unsupported
	}
	entries, err := listedConfig(r.pinned().output(ctx, maxConfigList, "config", "--null", "--get-regexp", filterPattern))
	if err != nil {
		return nil, err
	}
	drivers, err := filterDrivers(entries)
	if err != nil {
		return nil, err
	}
	return neutralisingEnv(os.Getenv("GIT_CONFIG_COUNT"), drivers)
}

// gitCall runs the git of tools in dir, with env added to the environment
// of a trusted tool, reading the repository reads names.
type gitCall struct {
	tools *toolpath.Tools
	dir   string
	env   []string
	reads gitReads
}

// Limits of what one git command may print. The repository decides how
// much that is, so every call names one: past it the call fails, saying
// which command printed how much, and nothing is parsed, since the first
// part of a listing can read as a different answer. Each is far past what
// any real repository makes git print. They are variables only so that
// tests can lower them.
var (
	// maxLineOutput bounds a command that prints a version, an object id
	// or a size, or a few paths: a path is at most a few KiB, and 32,767
	// UTF-16 units on Windows.
	maxLineOutput = 1 << 20
	// maxListing bounds a listing of the repository's paths (ls-files,
	// diff --raw, ls-tree) and a diff of one file. The largest repositories
	// known hold a few million files, and git lists each in under 200
	// bytes, even with SHA-256 object ids: a few hundred MiB. A diff of a
	// file stays under that unless the file is larger than any source file.
	maxListing = 1 << 30
)

// maxGitStderr bounds what of git's stderr an error message quotes; it is
// only shown, so the rest is dropped.
const maxGitStderr = 64 << 10

// output runs git with args and returns its stdout, refusing more than
// limit bytes: that is an error, not a buffer that grows, and the command
// stops when the pipe closes.
func (c gitCall) output(ctx context.Context, limit int, args ...string) ([]byte, error) {
	cmd, err := c.command(ctx, args)
	if err != nil {
		return nil, &gitError{args: args, err: err}
	}
	stdout := boundedio.New(limit, boundedio.Refuse)
	stderr := boundedio.New(maxGitStderr, boundedio.KeepHead)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err = cmd.Run()
	out, overflow := stdout.Bytes()
	if overflow != nil {
		return nil, fmt.Errorf("git %s %w, more than any real repository makes it print, so none of it is read", strings.Join(args, " "), overflow)
	}
	if err != nil {
		return nil, failedGit(args, stderr.String(), err)
	}
	return out, nil
}

// failedGit is the error of a git call that ended with err. What git wrote
// on stderr is kept only when git exited by itself: the starter decides
// first whether it reached its deadline, was stopped or was ended by a
// signal, and such a git gave no answer, so nothing it printed before may
// read as one, "not a git repository" included (SR-22b).
func failedGit(args []string, stderr string, err error) *gitError {
	failed := &gitError{args: args, err: err}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		failed.stderr = strings.TrimSpace(stderr)
	}
	return failed
}

// command is the git command line every call shares. safe.bareRepository
// counts only from the command line or the user's config, never the
// repository's. No call may use a transport: a partial clone fetches the
// objects it lacks, which runs the remote's programs (uploadpack,
// core.sshCommand, credential helpers), and whatever makes a remote a
// promisor, git's config decides. GIT_ALLOW_PROTOCOL, a colon-separated
// list, makes git behave as if protocol.allow were never and only the
// listed protocols always, overriding the config. It cannot be empty: git
// splits "" into the list of one empty name, which allows the remote
// helper named "" (remote.<r>.vcs empty, or a "::x" URL), run as
// `git remote-`, which a repository alias "remote-" answers. Nor can it be
// a word such as "none": remote.<r>.vcs names any helper, and
// alias.remote-<word> answers it. It is "%", which names no helper git
// ships, and which before git 2.54 no alias can be named: git refuses the
// key alias.remote-%. Git 2.54 added subsection aliases, [alias "remote-%"]
// command = ..., which can, so every call also sets
// alias.remote-%.command to empty: command-line config wins over the
// repository's, reaches the git processes git starts (such as `git
// remote-%`) through GIT_CONFIG_PARAMETERS, and git refuses to run an
// empty alias. Older gits ignore the setting. GIT_NO_LAZY_FETCH, from git
// 2.45, stops the fetch before it starts; below, the allowlist and the
// alias override are the only barrier. GIT_NO_REPLACE_OBJECTS=1 stops git
// following replacements, which rewrite what a base, tree or blob resolves
// to and `git replace`, which the guard allows, can plant (SR-1); see
// protectingOptions for the -c that covers git 2.31. Go's os/exec removes
// duplicates from cmd.Env keeping the last value of each variable, so env
// overrides what the engine inherited; git reads the first of true
// duplicates, so the deduplication is what makes the override hold.
func (c gitCall) command(ctx context.Context, args []string) (*starter.Cmd, error) {
	cmd, err := c.tools.Program(ctx, "", "git", append(append(slices.Clone(protectingOptions), "-C", c.dir), args...)...)
	if err != nil {
		return nil, err
	}
	cmd.Env = append(append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_ALLOW_PROTOCOL=%", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1"), c.env...)
	cmd.Inputs = c.reads.inputs(c.dir, args)
	return cmd, nil
}

// protectingOptions go before every call's subcommand (see command).
// core.useReplaceRefs=false is there as well as GIT_NO_REPLACE_OBJECTS=1 in
// the environment: git 2.31 reads the config setting after the variable,
// and a repository's config can set it true (E-12), so only the command
// line beats it; on later gits either alone is enough, and both are set so
// a replacement, which rewrites what base, tree or blob a read returns
// (SR-1), is never followed on any git the engine runs.
var protectingOptions = []string{"-c", "core.fsmonitor=false", "-c", "safe.bareRepository=explicit", "-c", "alias.remote-%.command=", "-c", "core.useReplaceRefs=false"}

// checkRevision refuses values git would parse as options, so a base passed
// on the command line cannot smuggle in flags such as --output.
func checkRevision(rev string) error {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return fmt.Errorf("revision %q is not allowed: it must not be empty or start with '-'", rev)
	}
	return nil
}

func describeBase(base string) string {
	if base == "" {
		return "HEAD"
	}
	return base
}

func trimLine(out []byte) string { return strings.TrimRight(string(out), "\r\n") }

type gitError struct {
	args   []string
	stderr string
	err    error
}

func (e *gitError) Error() string {
	msg := fmt.Sprintf("git %s: %v", strings.Join(e.args, " "), e.err)
	if e.stderr != "" {
		msg += ": " + e.stderr
	}
	return msg
}

func (e *gitError) Unwrap() error { return e.err }

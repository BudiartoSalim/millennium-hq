// Package gitrepo reads change sets and history from git. The engine runs on
// repositories that agents modify, outside any sandbox, so its git calls are
// the boundary: a repository's config can name programs git runs for
// whoever calls it, and a gitfile or nested repository can point git at
// config the agent wrote. Every call runs without a shell, refuses
// revisions that look like options, disables core.fsmonitor, refuses to
// discover a bare repository, and never fetches; every call after Open
// names the git directory, common directory and working tree Open found,
// and neutralises every filter driver the config defines (see filters.go).
package gitrepo

import (
	"bytes"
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
)

// specialFile matches entries that cannot hold source code. Claude Code's
// sandbox mounts character devices over protected paths, and git then lists
// them as untracked files.
const specialFile = fs.ModeDevice | fs.ModeCharDevice | fs.ModeNamedPipe | fs.ModeSocket

// Repository is a git working tree.
type Repository struct {
	root string
	// gitDir and commonDir are the git directory and the common directory
	// Open found, absolute. Every later call names them, and root, so a
	// gitfile or commondir file rewritten after Open cannot point git at
	// another repository's config.
	gitDir, commonDir string
	// version is the git Open checked.
	version gitVersion
	// prepared makes env once, for every call after Open (see call).
	prepared sync.Once
	env      []string
	envErr   error
}

// ErrNotRepository means the directory is not inside a git working tree.
var ErrNotRepository = errors.New("not inside a git repository")

// ErrNoDirectory means the directory does not exist, such as a worktree
// removed while a session was still in it.
var ErrNoDirectory = errors.New("the directory does not exist")

// Open finds the repository containing dir: one rev-parse pins its git
// directory, common directory and working tree. A git too old for the
// engine's protections is refused, but only once dir is known to be in a
// repository: elsewhere the engine has nothing to check.
func Open(ctx context.Context, dir string) (*Repository, error) {
	out, err := gitCall{dir: dir}.output(ctx, "rev-parse", "--absolute-git-dir", "--path-format=absolute", "--git-common-dir", "--show-toplevel")
	if err != nil {
		return nil, openError(dir, err)
	}
	version, err := installedGit(ctx, dir)
	if err != nil {
		return nil, err
	}
	return pinnedRepository(out, version)
}

// pinnedRepository reads the rev-parse of Open: the git directory, the
// common directory and the top level, an absolute path a line. A path
// holding a newline makes more lines, and is refused.
func pinnedRepository(out []byte, version gitVersion) (*Repository, error) {
	lines := strings.Split(trimLine(out), "\n")
	if len(lines) != 3 || slices.ContainsFunc(lines, func(p string) bool { return !filepath.IsAbs(p) }) {
		return nil, fmt.Errorf("find repository root: git rev-parse printed %q, not the git directory, common directory and top level as an absolute path a line", out)
	}
	return &Repository{gitDir: lines[0], commonDir: lines[1], root: lines[2], version: version}, nil
}

// openError says why git could not find a repository in dir. Only a dir
// that is not there at all, looked at without following a final symlink,
// is ErrNoDirectory: a file, a dangling symlink, or a directory git cannot
// enter or use stays an error of its own.
func openError(dir string, err error) error {
	var gitErr *gitError
	if errors.As(err, &gitErr) && strings.Contains(gitErr.stderr, "not a git repository") {
		return fmt.Errorf("%s: %w", dir, ErrNotRepository)
	}
	if _, statErr := os.Lstat(dir); errors.Is(statErr, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", dir, ErrNoDirectory)
	}
	return fmt.Errorf("find repository root: %w", err)
}

// Root is the absolute path of the working tree.
func (r *Repository) Root() string { return r.root }

// Changes lists files that differ between base and the working tree, staged,
// unstaged and untracked alike, sorted by path, with the tree they were
// compared against. An empty base means HEAD, or the empty tree in a
// repository without commits.
func (r *Repository) Changes(ctx context.Context, base string) (domain.ChangeSet, error) {
	tree, err := r.baseTree(ctx, base)
	if err != nil {
		return domain.ChangeSet{}, err
	}
	files, err := r.changedFiles(ctx, base, tree)
	if err != nil {
		return domain.ChangeSet{}, err
	}
	return domain.ChangeSet{Base: tree, Files: files}, nil
}

func (r *Repository) changedFiles(ctx context.Context, base, tree string) ([]domain.ChangedFile, error) {
	diff, err := r.git(ctx, "diff", "--name-status", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty", tree, "--")
	if err != nil {
		return nil, fmt.Errorf("diff against %s: %w", describeBase(base), err)
	}
	files, err := parseNameStatus(diff)
	if err != nil {
		return nil, err
	}
	if files, err = r.settle(files, listedByDiff); err != nil {
		return nil, err
	}
	added, err := r.untracked(ctx)
	if err != nil {
		return nil, err
	}
	files = append(files, added...)
	slices.SortFunc(files, func(a, b domain.ChangedFile) int { return strings.Compare(a.Path, b.Path) })
	return files, nil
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
	out, err := r.git(ctx, "ls-tree", "--name-only", "-z", rev, "--", path)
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
	out, err := r.git(ctx, "rev-parse", "--verify", "--quiet", base+"^{tree}")
	if err != nil {
		return "", fmt.Errorf("resolve base %q: %w", base, err)
	}
	return trimLine(out), nil
}

// emptyTree asks git for the empty tree's id, which differs between SHA-1
// and SHA-256 repositories.
func (r *Repository) emptyTree(ctx context.Context) (string, error) {
	out, err := r.git(ctx, "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return "", fmt.Errorf("compute empty tree: %w", err)
	}
	return trimLine(out), nil
}

func (r *Repository) hasCommit(ctx context.Context, rev string) (bool, error) {
	_, err := r.git(ctx, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("resolve %s: %w", rev, err)
	}
	return true, nil
}

func (r *Repository) git(ctx context.Context, args ...string) ([]byte, error) {
	c, err := r.call(ctx)
	if err != nil {
		return nil, err
	}
	return c.output(ctx, args...)
}

// gitLimited is git for a command whose output the repository controls the
// size of.
func (r *Repository) gitLimited(ctx context.Context, limit int, args ...string) ([]byte, error) {
	c, err := r.call(ctx)
	if err != nil {
		return nil, err
	}
	return c.limited(ctx, limit, args...)
}

// call is how every git call after Open runs: in root, with the locations
// Open pinned and every filter driver neutralised. The config is listed
// once, with the locations pinned, so the drivers listed are those of the
// config every later call reads.
func (r *Repository) call(ctx context.Context) (gitCall, error) {
	r.prepared.Do(func() { r.env, r.envErr = r.callEnv(ctx) })
	if r.envErr != nil {
		return gitCall{}, r.envErr
	}
	return gitCall{dir: r.root, env: r.env}, nil
}

func (r *Repository) callEnv(ctx context.Context) ([]string, error) {
	pinned := []string{"GIT_DIR=" + r.gitDir, "GIT_COMMON_DIR=" + r.commonDir, "GIT_WORK_TREE=" + r.root}
	entries, err := listedConfig(gitCall{dir: r.root, env: pinned}.limited(ctx, maxConfigList, "config", "--null", "--get-regexp", configPattern))
	if err != nil {
		return nil, err
	}
	if err := checkLazyFetch(r.version, partialClone(entries)); err != nil {
		return nil, err
	}
	drivers, err := filterDrivers(entries)
	if err != nil {
		return nil, err
	}
	neutralised, err := neutralisingEnv(os.Getenv("GIT_CONFIG_COUNT"), drivers)
	if err != nil {
		return nil, err
	}
	return append(pinned, neutralised...), nil
}

// gitCall runs git in dir, with env added to the engine's own environment.
type gitCall struct {
	dir string
	env []string
}

func (c gitCall) output(ctx context.Context, args ...string) ([]byte, error) {
	cmd := c.command(ctx, args)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, &gitError{args: args, stderr: strings.TrimSpace(stderr.String()), err: err}
	}
	return out, nil
}

// limited is output for a command whose output the repository controls the
// size of: more than limit bytes is an error, not a buffer that grows.
func (c gitCall) limited(ctx context.Context, limit int, args ...string) ([]byte, error) {
	cmd := c.command(ctx, args)
	stdout := &limitedBuffer{limit: limit}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	err := cmd.Run()
	if stdout.exceeded {
		return nil, fmt.Errorf("git %s printed more than %d bytes", strings.Join(args, " "), limit)
	}
	if err != nil {
		return nil, &gitError{args: args, stderr: strings.TrimSpace(stderr.String()), err: err}
	}
	return stdout.buf.Bytes(), nil
}

// command is the git command line every call shares. safe.bareRepository
// counts only from the command line or the user's config, never the
// repository's; GIT_NO_LAZY_FETCH keeps a partial clone from fetching, and
// so from running the remote's programs. The environment's last value of a
// variable wins, so env overrides what the engine inherited.
func (c gitCall) command(ctx context.Context, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false", "-c", "safe.bareRepository=explicit", "-C", c.dir}, args...)...)
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1"), c.env...)
	return cmd
}

// limitedBuffer keeps up to limit bytes and fails the write that would pass
// it, which closes the pipe, so the command stops instead of filling memory.
type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		b.exceeded = true
		return 0, errors.New("output limit exceeded")
	}
	return b.buf.Write(p)
}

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

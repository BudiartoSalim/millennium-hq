package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// maxWorktreeList bounds `git worktree list` output: a few hundred bytes a
// worktree, so thousands of them.
const maxWorktreeList = 1 << 20

// maxWorktreeRecords bounds the entries read under <git-common-dir>/worktrees:
// far more linked worktrees than any repository keeps, and few enough that
// reading each record stays quick for a hook.
const maxWorktreeRecords = 10_000

// OtherWorktrees lists the roots of the repository's other working trees:
// the main checkout and every linked worktree, Root excepted, including
// ones whose directory is gone but that git still lists. Git keeps a
// record of each linked worktree under <git-common-dir>/worktrees; without
// that directory there is none. With it, the records are read the way git
// reads them for `git worktree list` (see linkedWorktrees), with no git
// process: starting one costs a tenth of a second or more on some file
// systems, on every guarded write. They are the records Open read, which
// it reads before its first git call anyway (see agentFolders), so a hook
// reads each once. Only a common directory not named `.git`, whose main
// checkout git names otherwise, is listed by git.
func (r *Repository) OtherWorktrees(ctx context.Context) ([]string, error) {
	listing := r.worktrees
	if listing == nil {
		var err error
		if listing, err = readListing(newOSFiles(), r.commonDir, nil); err != nil {
			return nil, err
		}
	}
	if listing.err != nil || !listing.exists {
		return nil, listing.err
	}
	var roots []string
	var err error
	if listing.named {
		roots, err = linkedWorktrees(listing.main, listing.readings)
	} else {
		roots, err = r.listWorktrees(ctx, listing.recordsDir, listing.records)
	}
	if err != nil {
		return nil, err
	}
	own := filepath.Clean(r.root)
	return slices.DeleteFunc(roots, func(root string) bool { return root == own }), nil
}

// worktreeListing is one reading of a repository's worktree records.
type worktreeListing struct {
	// main is the main checkout, when the common directory is named
	// `.git` (see mainWorktree), and mainCounts whether it counts as a
	// folder agents can write (see mainCounts).
	main              string
	named, mainCounts bool
	// records are the entries of recordsDir, when it exists, and
	// readings what each holds; err says why they could not be listed.
	recordsDir string
	records    []fs.DirEntry
	exists     bool
	err        error
	readings   []recordReading
}

// readListing reads the worktree records of the repository whose common
// git directory is common, and tells which worktrees count as folders
// agents can write, with known the folders that count already. Its error
// is that of a common directory that cannot be resolved; one of records
// that cannot be listed is the listing's err, and one of a record that
// cannot be read that of its reading.
func readListing(files fileSystem, common string, known []string) (*worktreeListing, error) {
	main, named, err := mainWorktree(files, common)
	if err != nil {
		return nil, err
	}
	l := &worktreeListing{main: main, named: named, recordsDir: filepath.Join(common, "worktrees")}
	l.mainCounts = named && mainCounts(files, filepath.Join(main, ".git"))
	l.records, l.exists, l.err = worktreeRecords(l.recordsDir)
	if l.err == nil {
		l.readings = readRecords(files, l.recordsDir, l.records, counted(files, known, l.countedMain()))
	}
	return l, nil
}

// countedMain is the main checkout when it counts, otherwise "".
func (l *worktreeListing) countedMain() string {
	if l.mainCounts {
		return l.main
	}
	return ""
}

// worktreeRecords lists the entries of git's worktree records directory,
// and whether it exists: when it does not, the repository has no linked
// worktree. Anything else that is not a directory there is an error, and
// so are more than maxWorktreeRecords entries. Lstat decides, not
// ReadDir: on Windows, reading a file as a directory reports the path as
// not found, which would pass for "no worktrees".
func worktreeRecords(dir string) ([]fs.DirEntry, bool, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err == nil && !info.IsDir() {
		err = fmt.Errorf("%s is not a directory", dir)
	}
	if err != nil {
		return nil, true, fmt.Errorf("read the repository's worktree records: %w", err)
	}
	records, err := readDirBounded(dir, maxWorktreeRecords)
	if err != nil {
		return nil, true, fmt.Errorf("read the repository's worktree records: %w", err)
	}
	return records, true, nil
}

// readDirBounded is the entries of dir, at most limit of them: more is an
// error, found without reading them all.
func readDirBounded(dir string, limit int) ([]fs.DirEntry, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("list %s: %w", dir, err)
	}
	if len(entries) > limit {
		return nil, fmt.Errorf("%s holds more than %d entries, more worktree records than the engine reads; remove the worktrees you no longer need (`git worktree remove`, then `git worktree prune`)", dir, limit)
	}
	return entries, nil
}

// listWorktrees asks git for the worktrees, for a common directory not
// named `.git`: git reads its main checkout from where that directory
// lies and from its config, which the engine does not read. The records are
// counted first: that refuses a named pipe, which git would wait on.
func (r *Repository) listWorktrees(ctx context.Context, recordsDir string, records []fs.DirEntry) ([]string, error) {
	recorded, err := listedRecords(recordsDir, records)
	if err != nil {
		return nil, err
	}
	out, err := r.git(ctx, maxWorktreeList, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("list the repository's worktrees: %w", err)
	}
	return parseWorktrees(out, recorded+1)
}

// listedRecords counts the worktree records in dir that git lists: those
// with a gitdir file git reads at least one byte of, which names the
// worktree; git skips every other entry, one whose gitdir it cannot read
// included. Counting those too would leave room in the listing for a
// record forged by a worktree path with a newline. A gitdir the engine
// refuses to read, such as a link or a named pipe, is an error, as it is
// where the engine reads the records itself (see readGitdir).
func listedRecords(dir string, entries []fs.DirEntry) (int, error) {
	listed := 0
	for _, entry := range entries {
		content, err := readGitdir(filepath.Join(dir, entry.Name(), "gitdir"))
		if err != nil {
			return 0, err
		}
		if len(content) > 0 {
			listed++
		}
	}
	return listed, nil
}

// worktreeLine is what may follow a line of a `git worktree list
// --porcelain` record: the line kinds, by the kind before them, in the
// order git prints them. "" is the empty line that ends a record.
var worktreeLine = map[string][]string{
	"":         {"worktree"},
	"worktree": {"HEAD", "bare"},
	"HEAD":     {"branch", "detached", "locked", "prunable", ""},
	"bare":     {"locked", "prunable", ""},
	"branch":   {"locked", "prunable", ""},
	"detached": {"locked", "prunable", ""},
	"locked":   {"prunable", ""},
	"prunable": {""},
}

// parseWorktrees reads `git worktree list --porcelain`: per worktree a
// "worktree <path>" line, attribute lines, and an empty line. Only the
// paths matter, and each must be absolute. A path may hold a newline, which
// this format (-z needs git 2.36) prints as is, so the output must be
// unambiguous or it is refused: every line the kind git prints where it
// stands, and no more worktrees than recorded, the most git lists. A path
// made to read as extra lines either breaks that order, or adds a record
// and so a worktree too many; it never passes for other worktrees.
func parseWorktrees(out []byte, recorded int) ([]string, error) {
	text, ok := strings.CutSuffix(string(out), "\n")
	if !ok {
		return nil, fmt.Errorf("git listed no worktree, not even the one at hand, or cut its list short, in %d bytes of output", len(out))
	}
	var roots []string
	previous := ""
	for _, line := range strings.Split(text, "\n") {
		kind, value, _ := strings.Cut(line, " ")
		if !slices.Contains(worktreeLine[previous], kind) {
			return nil, fmt.Errorf("cannot read git's list of worktrees unambiguously (a worktree path may hold a newline): %q does not belong after a %q line", line, previous)
		}
		previous = kind
		if kind != "worktree" {
			continue
		}
		root, err := worktreeRoot(value)
		if err != nil {
			return nil, err
		}
		roots = append(roots, root)
	}
	return checkedRoots(roots, previous, recorded)
}

// worktreeRoot is a worktree path as git lists it, which must be absolute.
func worktreeRoot(listed string) (string, error) {
	root := filepath.Clean(filepath.FromSlash(listed))
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("git listed a worktree that is not an absolute path: %q", listed)
	}
	return root, nil
}

// checkedRoots are the roots of a whole listing: one that ended its last
// record, with no more worktrees than git records.
func checkedRoots(roots []string, last string, recorded int) ([]string, error) {
	if last != "" {
		return nil, fmt.Errorf("git's list of worktrees ends inside a record, after a %q line", last)
	}
	if len(roots) > recorded {
		return nil, fmt.Errorf("cannot read git's list of worktrees unambiguously (a worktree path may hold a newline): it names %d worktrees, and git records %d", len(roots), recorded)
	}
	return roots, nil
}

package gitrepo

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// locateAbsolute asks a git of 2.31 or later for the git directory, the
// common directory and the top level, absolute, in one rev-parse.
func locateAbsolute(ctx context.Context, dir string) (*Repository, error) {
	out, err := gitCall{dir: dir}.output(ctx, maxLineOutput, "rev-parse", "--absolute-git-dir", "--path-format=absolute", "--git-common-dir", "--show-toplevel")
	if err != nil {
		return nil, openError(dir, err)
	}
	return pinnedRepository(out)
}

// pinnedRepository reads the rev-parse of locateAbsolute: the git
// directory, the common directory and the top level, an absolute path a
// line. A path holding a newline makes more lines, and is refused.
func pinnedRepository(out []byte) (*Repository, error) {
	lines := strings.Split(trimLine(out), "\n")
	if len(lines) != 3 || slices.ContainsFunc(lines, func(p string) bool { return !filepath.IsAbs(p) }) {
		return nil, fmt.Errorf("find repository root: git rev-parse printed %q, not the git directory, common directory and top level as an absolute path a line", out)
	}
	return &Repository{gitDir: lines[0], commonDir: lines[1], root: lines[2]}, nil
}

// locateFromTop finds the same with a git older than 2.31, which knows no
// --path-format and may echo it back as a path: the top level, which every
// git prints absolute, then, asked there, the git directory and the common
// directory, which git prints absolute or relative to where it runs. Git
// before 2.13 printed the common directory relative to the top level
// wherever it ran, so asking there reads the same on every git.
func locateFromTop(ctx context.Context, dir string) (*Repository, error) {
	out, err := gitCall{dir: dir}.output(ctx, maxLineOutput, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, openError(dir, err)
	}
	top := trimLine(out)
	if !filepath.IsAbs(top) || strings.Contains(top, "\n") {
		return nil, fmt.Errorf("find repository root: git rev-parse printed %q, not the top level as an absolute path", out)
	}
	out, err = gitCall{dir: top}.output(ctx, maxLineOutput, "rev-parse", "--git-dir", "--git-common-dir")
	if err != nil {
		return nil, fmt.Errorf("find the git directory of %s: %w", top, err)
	}
	return pinnedFromTop(top, out)
}

// pinnedFromTop reads the second rev-parse of locateFromTop, run in top:
// the git directory and the common directory, a line each, absolute or
// relative to top. A line that is empty or starts with "-", as a git
// echoes an option it does not know, is refused.
func pinnedFromTop(top string, out []byte) (*Repository, error) {
	lines := strings.Split(trimLine(out), "\n")
	if len(lines) != 2 || slices.ContainsFunc(lines, func(p string) bool { return p == "" || strings.HasPrefix(p, "-") }) {
		return nil, fmt.Errorf("find the git directory of %s: git rev-parse printed %q, not the git directory and common directory a line", top, out)
	}
	for i, p := range lines {
		if !filepath.IsAbs(p) {
			lines[i] = filepath.Join(top, p)
		}
	}
	return &Repository{root: top, gitDir: lines[0], commonDir: lines[1]}, nil
}

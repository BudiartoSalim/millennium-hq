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
func locateAbsolute(ctx context.Context, in gitCall, at anchor) (located, error) {
	out, err := in.output(ctx, maxLineOutput, "rev-parse", "--absolute-git-dir", "--path-format=absolute", "--git-common-dir", "--show-toplevel")
	if err != nil {
		return located{}, at.openError(in.dir, err)
	}
	return pinnedRepository(out)
}

// pinnedRepository reads the rev-parse of locateAbsolute: the git
// directory, the common directory and the top level, an absolute path a
// line, each in the OS's form (see printedPaths). A path holding a newline
// makes more lines, and is refused.
func pinnedRepository(out []byte) (located, error) {
	lines := printedPaths(out)
	if len(lines) != 3 || slices.ContainsFunc(lines, func(p string) bool { return !filepath.IsAbs(p) }) {
		return located{}, fmt.Errorf("find repository root: git rev-parse printed %q, not the git directory, common directory and top level as an absolute path a line", out)
	}
	return located{gitDir: lines[0], commonDir: lines[1], top: lines[2]}, nil
}

// locateFromTop finds the same with a git older than 2.31, which knows no
// --path-format and may echo it back as a path: the top level, which every
// git prints absolute, then the git directory and the common directory,
// which git prints absolute or relative to where it runs. The second call
// runs in the anchor's folder, never where the first answer points, with
// that folder as the working tree, so its top level is where it runs (see
// secondCall). Git before 2.13 printed the common directory relative to
// the top level wherever it ran, so asking there reads the same on every
// git.
func locateFromTop(ctx context.Context, in gitCall, at anchor) (located, error) {
	out, err := in.output(ctx, maxLineOutput, "rev-parse", "--show-toplevel")
	if err != nil {
		return located{}, at.openError(in.dir, err)
	}
	top := filepath.FromSlash(trimLine(out))
	if !filepath.IsAbs(top) || strings.Contains(top, "\n") {
		return located{}, fmt.Errorf("find repository root: git rev-parse printed %q, not the top level as an absolute path", out)
	}
	second := at.secondCall(in)
	out, err = second.output(ctx, maxLineOutput, "rev-parse", "--git-dir", "--git-common-dir")
	if err != nil {
		return located{}, fmt.Errorf("find the git directory of %s: %w", second.dir, err)
	}
	found, err := pinnedFromTop(second.dir, out)
	found.top = top
	return found, err
}

// secondCall is how locateFromTop's second call runs: in the anchor's
// folder, which is git's top level when git's answer is the anchor's, with
// it as the working tree; without an anchor, where the first ran.
func (a anchor) secondCall(first gitCall) gitCall {
	if a.root == "" {
		return first
	}
	return gitCall{tools: first.tools, dir: a.root, env: []string{"GIT_WORK_TREE=" + a.root}}
}

// pinnedFromTop reads the second rev-parse of locateFromTop, run in dir:
// the git directory and the common directory, a line each, absolute or
// relative to dir, in the OS's form (see printedPaths). A line that is
// empty or starts with "-", as a git echoes an option it does not know, is
// refused.
func pinnedFromTop(dir string, out []byte) (located, error) {
	lines := printedPaths(out)
	if len(lines) != 2 || slices.ContainsFunc(lines, func(p string) bool { return p == "" || strings.HasPrefix(p, "-") }) {
		return located{}, fmt.Errorf("find the git directory of %s: git rev-parse printed %q, not the git directory and common directory a line", dir, out)
	}
	for i, p := range lines {
		if !filepath.IsAbs(p) {
			lines[i] = filepath.Join(dir, p)
		}
	}
	return located{gitDir: lines[0], commonDir: lines[1]}, nil
}

// printedPaths are the lines of out, paths git printed, each in the OS's
// form. Git for Windows prints `C:/x/y`, which names the folder `C:\x\y`
// does but compares unequal to it and reads otherwise in a message, so
// every path git prints enters the engine with the OS's separator.
func printedPaths(out []byte) []string {
	lines := strings.Split(trimLine(out), "\n")
	for i, line := range lines {
		lines[i] = filepath.FromSlash(line)
	}
	return lines
}

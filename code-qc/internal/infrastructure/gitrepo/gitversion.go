package gitrepo

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// gitVersion is a git release, major and minor: the patch level changes no
// protection the engine relies on.
type gitVersion struct{ major, minor int }

// minimumGit is the oldest git that can run the working-tree diffs: 2.31
// reads config from GIT_CONFIG_COUNT, the channel that neutralises filter
// drivers (see neutralisingEnv), and prints absolute paths for
// --path-format.
var minimumGit = gitVersion{2, 31}

func (v gitVersion) atLeast(o gitVersion) bool {
	return v.major > o.major || v.major == o.major && v.minor >= o.minor
}

func (v gitVersion) String() string { return fmt.Sprintf("%d.%d", v.major, v.minor) }

// gitSupport asks git for its version and says why it cannot run the
// working-tree diffs safely, or nil when it can. It never fails Open: any
// git can tell whether a repository is opted in, and only an opted-in
// repository needs the diffs.
func gitSupport(ctx context.Context, dir string) error {
	out, err := gitCall{dir: dir}.output(ctx, maxLineOutput, "version")
	if err != nil {
		return fmt.Errorf("ask git for its version: %w", err)
	}
	v, err := parseGitVersion(trimLine(out))
	if err != nil {
		return err
	}
	return checkGitVersion(v)
}

// parseGitVersion reads `git version` output: "git version 2.53.0", with
// whatever a build appends after the numbers ("2.47.1.windows.2",
// "2.39.5 (Apple Git-154)").
func parseGitVersion(out string) (gitVersion, error) {
	rest, ok := strings.CutPrefix(out, "git version ")
	majorText, rest, okMajor := strings.Cut(rest, ".")
	minorText, _, _ := strings.Cut(rest, ".")
	minorText, _, _ = strings.Cut(minorText, " ")
	major, errMajor := strconv.Atoi(majorText)
	minor, errMinor := strconv.Atoi(minorText)
	if !ok || !okMajor || errMajor != nil || errMinor != nil || major < 0 || minor < 0 {
		return gitVersion{}, fmt.Errorf("cannot read git's version from %q", out)
	}
	return gitVersion{major, minor}, nil
}

// checkGitVersion refuses a git too old for the engine's protections.
func checkGitVersion(v gitVersion) error {
	if !v.atLeast(minimumGit) {
		return fmt.Errorf("git %s is too old: millennium-code-qc needs git %s or later to keep a repository's config from running programs; update git", v, minimumGit)
	}
	return nil
}

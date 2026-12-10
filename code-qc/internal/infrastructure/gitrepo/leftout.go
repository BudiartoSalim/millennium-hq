package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

// splitGitlinks takes the gitlinks out of listed entries: a path git gives
// the gitlink mode that is a directory on disk, a submodule's checkout,
// whose files are another repository's. Anything else stays to be checked:
// a former gitlink that is now a file is that file, and a gitlink mode on
// a path that is not a directory is settled like any changed path.
func (r *Repository) splitGitlinks(entries []listedEntry) ([]domain.ChangedFile, []domain.LeftOut, error) {
	files := make([]domain.ChangedFile, 0, len(entries))
	var gitlinks []domain.LeftOut
	for _, e := range entries {
		gitlink, err := r.gitlinkDirectory(e)
		if err != nil {
			return nil, nil, err
		}
		if gitlink {
			gitlinks = append(gitlinks, domain.LeftOut{Path: e.file.Path, Reason: domain.LeftOutGitlink})
			continue
		}
		files = append(files, e.file)
	}
	return files, gitlinks, nil
}

// gitlinkDirectory reports whether e has the gitlink mode and is a
// directory, looked at without following a link. A path that is gone is
// not: settling it says why it blocks.
func (r *Repository) gitlinkDirectory(e listedEntry) (bool, error) {
	if e.mode != gitlinkMode || e.file.Kind == domain.ChangeDeleted {
		return false, nil
	}
	info, err := os.Lstat(r.abs(e.file.Path))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect gitlink %q: %w", e.file.Path, err)
	}
	return info.IsDir(), nil
}

// listOthers runs `git ls-files --others --exclude-standard`. Git lists an
// untracked directory that holds a repository of its own as the directory
// with a trailing slash, and none of its files: each such entry must be a
// nested repository (see nestedRepository), or the listing blocks.
func (r *Repository) listOthers(ctx context.Context) ([]string, []domain.LeftOut, error) {
	fields, err := r.listFields(ctx, "--others", "--exclude-standard")
	if err != nil {
		return nil, nil, err
	}
	var paths []string
	var nested []domain.LeftOut
	for _, field := range fields {
		if dir, ok := strings.CutSuffix(field, "/"); ok {
			if err := r.nestedRepository(dir); err != nil {
				return nil, nil, err
			}
			nested = append(nested, domain.LeftOut{Path: dir, Reason: domain.LeftOutNestedRepository})
			continue
		}
		p, err := checkedPath(field)
		if err != nil {
			return nil, nil, err
		}
		paths = append(paths, p)
	}
	return paths, nested, nil
}

// nestedRepository checks that dir, which git lists as an untracked
// directory holding a repository, is one: a directory whose .git is a
// directory or a regular file, both looked at without following a link.
// Neither is opened, and no git runs in it, so nothing the nested
// repository holds is read or run. Anything else blocks: a link, or a .git
// that is a link or a named pipe, is not what git judged, and could lead
// anywhere.
func (r *Repository) nestedRepository(dir string) error {
	if _, err := checkedPath(dir); err != nil {
		return err
	}
	info, err := os.Lstat(r.abs(dir))
	if err != nil {
		return fmt.Errorf("inspect nested repository %q: %w: %s", dir, err, ignoreNested(dir))
	}
	if !info.IsDir() {
		return fmt.Errorf("git lists %q as a nested repository, but it is %s, not a directory: remove it, or add it to .gitignore", dir, describeType(info.Mode()))
	}
	gitPath := path.Join(dir, ".git")
	info, err = os.Lstat(r.abs(gitPath))
	if err != nil {
		return fmt.Errorf("inspect nested repository %q: %w: %s", dir, err, ignoreNested(dir))
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return fmt.Errorf("%q is %s, where a nested repository has a directory or a gitfile: %s", gitPath, describeType(info.Mode()), ignoreNested(dir))
	}
	return nil
}

// ignoreNested is the way out of a nested repository at dir that cannot
// be left out: the .gitignore line is the one the use case suggests, so
// both escape the name alike.
func ignoreNested(dir string) string {
	return "remove it" + usecase.IgnoreWayOut(dir)
}

// describeType names what a path that should be a directory or a regular
// file is instead.
func describeType(mode fs.FileMode) string {
	switch {
	case mode&fs.ModeSymlink != 0:
		return "a symbolic link"
	case mode&fs.ModeNamedPipe != 0:
		return "a named pipe"
	case mode.IsRegular():
		return "a regular file"
	}
	return "a special file"
}

// sortedLeftOut joins left-out entries, sorted by path, each once: an
// unmerged gitlink is listed once per stage.
func sortedLeftOut(lists ...[]domain.LeftOut) []domain.LeftOut {
	all := slices.Concat(lists...)
	slices.SortFunc(all, func(a, b domain.LeftOut) int { return strings.Compare(a.Path, b.Path) })
	return slices.Compact(all)
}

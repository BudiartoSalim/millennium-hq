package goanalyzer

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/strictfile"
)

// maxGoSourceBytes bounds the read of one Go file for its line directives:
// far above any hand-written file, and above most generated ones.
const maxGoSourceBytes = 64 << 20

// maxGoDirEntries bounds the listing of a directory of Go sources: far more
// files than any package holds, and few enough to list for a hook.
const maxGoDirEntries = 100_000

// Sources reads the Go sources of a repository's working tree.
type Sources struct {
	root  string
	limit int64
}

// NewSources returns the Go sources of the repository at root.
func NewSources(root string) *Sources { return &Sources{root: root, limit: maxGoSourceBytes} }

// GoForeignCoverage finds the code of the Go sources in the
// repository-relative directory dir that cover credits to another file.
// After a //line directive, cover credits the code to the base name the
// directive gives, in the directory of the file that holds it, so code is
// only ever credited within its own directory. Every source go build may
// read counts, test files and files a build constraint leaves out
// included, since an excluded file may lend coverage too. What go build
// never reads lends nothing: a name starting with _ or ., and a directory,
// through a symlink too.
func (s *Sources) GoForeignCoverage(dir string) ([]domain.ForeignCoverage, error) {
	if dir != "." && !domain.IsRepoRelative(dir) {
		return nil, fmt.Errorf("%q is not a repository-relative directory", dir)
	}
	entries, err := strictfile.ReadDir(s.abs(dir), maxGoDirEntries)
	if err != nil {
		return nil, fmt.Errorf("list the Go files of %s: %w", dir, err)
	}
	var foreign []domain.ForeignCoverage
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		file := path.Join(dir, name)
		content, err := readGoSource(s.abs(file), s.limit)
		if err != nil {
			return nil, fmt.Errorf("read the line directives of %s: %w", file, err)
		}
		foreign = append(foreign, lentBy(dir, file, content)...)
	}
	return foreign, nil
}

// lentBy lists the code of file, in dir, that cover credits to another
// file.
func lentBy(dir, file string, content []byte) []domain.ForeignCoverage {
	var foreign []domain.ForeignCoverage
	for _, directive := range LineDirectives(content) {
		if directive.File == "" {
			continue
		}
		if credited := path.Join(dir, filepath.Base(directive.File)); credited != file {
			foreign = append(foreign, domain.ForeignCoverage{File: file, Directive: directive, Credited: credited})
		}
	}
	return foreign
}

func (s *Sources) abs(p string) string { return filepath.Join(s.root, filepath.FromSlash(p)) }

// readGoSource reads a Go file as go build does, through a symlink too,
// through strictfile, which never waits on a pipe (SR-20a). A directory is
// no source, so it gives nothing; anything else but a regular file, and
// anything over limit bytes, is an error, found before any of it is read.
func readGoSource(name string, limit int64) ([]byte, error) {
	data, err := strictfile.ReadFollowed(name, limit)
	if errors.Is(err, strictfile.ErrDirectory) {
		return nil, nil
	}
	if refused := new(*strictfile.RefusedError); errors.As(err, refused) {
		return nil, fmt.Errorf("%w, so whether its line directives lend coverage to the files beside it cannot be checked; remove or split it, or give it a name go build ignores (one starting with _)", err)
	}
	return data, err
}

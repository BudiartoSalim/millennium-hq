package usecase

import (
	"errors"
	"fmt"
	"strings"

	"millennium-code-qc/internal/domain"
)

// ErrNestedRepository means a nested repository or a gitlink lies where a
// component's files are: inside its root, at it, or holding it.
var ErrNestedRepository = errors.New("another repository where a component's files are")

// checkLeftOut refuses the left-out entries a component overlaps: untracked
// nested repositories and gitlinks alike. Git lists none of their files,
// so the gates would check none, while the component's builds and test
// runs read them; a `git add` that turns a nested repository into a
// gitlink changes nothing of that. Entries outside every component may be
// left out; the report names them.
func checkLeftOut(cfg domain.Config, leftOut []domain.LeftOut) error {
	var problems []string
	for _, entry := range leftOut {
		if component, ok := cfg.OverlappingComponent(entry.Path); ok {
			problems = append(problems, overlapProblem(entry, component))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s; git lists none of their files, so the gates would check none of them while the component's builds and tests read them",
		ErrNestedRepository, strings.Join(problems, "; "))
}

// overlapProblem names entry, which component overlaps, with the way out
// for its kind.
func overlapProblem(entry domain.LeftOut, component domain.Component) string {
	where := fmt.Sprintf("%q (component %q)", entry.Path, component.Name())
	switch entry.Reason {
	case domain.LeftOutNestedRepository:
		return fmt.Sprintf("%s, a nested repository: move it out of the component's directory, or add it to .gitignore as %q", where, entry.Path+"/")
	case domain.LeftOutGitlink:
		return where + ", a gitlink (a submodule's commit): move the submodule out of the component's directory (`git mv`), or remove it (`git rm`)"
	}
	return fmt.Sprintf("%s, left out as %q: move it out of the component's directory", where, entry.Reason)
}

// leftOutWithin keeps the entries that concern an audit of dir: those
// inside it, and one that holds it, whose files git does not list either.
// An empty dir keeps all.
func leftOutWithin(leftOut []domain.LeftOut, dir string) []domain.LeftOut {
	var kept []domain.LeftOut
	for _, entry := range leftOut {
		if domain.Within(entry.Path, dir) || domain.Within(dir, entry.Path) {
			kept = append(kept, entry)
		}
	}
	return kept
}

package usecase

import (
	"errors"
	"fmt"
	"strings"

	"millennium-code-qc/internal/domain"
)

// ErrNestedRepository means an untracked nested repository lies where a
// component's files are: inside its root, at it, or holding it.
var ErrNestedRepository = errors.New("nested repository where a component's files are")

// checkLeftOut refuses the nested repositories a component overlaps. Git
// lists none of their files, so the gates would check none, while the
// component's builds and test runs read them. Other nested repositories
// and every gitlink may be left out; the report names them.
func checkLeftOut(cfg domain.Config, leftOut []domain.LeftOut) error {
	var problems []string
	for _, entry := range leftOut {
		if entry.Reason != domain.LeftOutNestedRepository {
			continue
		}
		if component, ok := cfg.OverlappingComponent(entry.Path); ok {
			problems = append(problems, fmt.Sprintf("%q (component %q)", entry.Path, component.Name()))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s; git lists none of a nested repository's files, so the gates would check none of them while the component's builds and tests read them: move each out of the component's directory, or add it to .gitignore",
		ErrNestedRepository, strings.Join(problems, ", "))
}

// leftOutWithin keeps the entries inside dir; an empty dir keeps all.
func leftOutWithin(leftOut []domain.LeftOut, dir string) []domain.LeftOut {
	var kept []domain.LeftOut
	for _, entry := range leftOut {
		if domain.Within(entry.Path, dir) {
			kept = append(kept, entry)
		}
	}
	return kept
}

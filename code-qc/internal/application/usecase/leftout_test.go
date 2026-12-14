package usecase

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// componentsConfig is a config of components at web (TypeScript) and
// services/*/api (Go).
func componentsConfig(t *testing.T) domain.Config {
	t.Helper()
	cfg, err := domain.NewConfig(domain.ConfigInput{Version: ptr(1), Components: []domain.ComponentInput{
		{Paths: []string{"web"}, Languages: []string{"typescript"}},
		{Paths: []string{"services/*/api"}, Languages: []string{"go"}},
	}})
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	return cfg
}

func nested(paths ...string) []domain.LeftOut {
	var leftOut []domain.LeftOut
	for _, p := range paths {
		leftOut = append(leftOut, domain.LeftOut{Path: p, Reason: domain.LeftOutNestedRepository})
	}
	return leftOut
}

func gitlink(p string) domain.LeftOut {
	return domain.LeftOut{Path: p, Reason: domain.LeftOutGitlink}
}

// AC-10, AC-11: a nested repository and a gitlink outside every component
// are left out: the gates run on the files and the report names each.
func TestRunGatesNamesWhatItLeavesOut(t *testing.T) {
	leftOut := append(nested("tools/upstream"), gitlink("third/sub"))
	repo := &fakeRepo{changes: []domain.ChangedFile{{Path: "README.md", Kind: domain.ChangeModified}}, leftOut: leftOut}
	gate := &fakeGate{name: "g"}
	uc := NewRunGates(NewLoadConfig(fakeSource{cfg: componentsConfig(t)}, repo), repo, []port.Gate{gate})

	report, err := uc.Execute(t.Context(), RunGatesInput{})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !report.Passed() || !slices.Equal(report.LeftOut, leftOut) || len(gate.got.Changes.Files) != 1 {
		t.Fatalf("report = %+v, gate input %+v; want a pass naming %+v", report, gate.got, leftOut)
	}
}

// overlapCases are where a left-out entry overlaps a component of
// componentsConfig: inside it, at its root, holding it, inside a Go module
// or TypeScript project the gates build (each inside a component's root).
var overlapCases = []struct{ name, dir, component string }{
	{"inside a component", "web/vendor/lib", "web"},
	{"at a component's root", "web", "web"},
	{"holding a component", "services", "services/*/api"},
	{"inside a Go module", "services/game/api/internal/fork", "services/*/api"},
	{"inside a TypeScript project", "web/app/src/fork", "web"},
}

// SR-20: a nested repository where a component's files are blocks with
// the fix, for a gate run and an audit; no gate runs.
func TestNestedRepositoriesWhereComponentsAreBlock(t *testing.T) {
	for _, tt := range overlapCases {
		t.Run(tt.name, func(t *testing.T) {
			want := `another repository where a component's files are: "` + tt.dir + `" (component "` + tt.component +
				`"), a nested repository: move it out of the component's directory, or add it to .gitignore at the repository's root as the line ` +
				"`/" + tt.dir + "/`"
			assertBlocksBoth(t, append(nested("tools/upstream", tt.dir), gitlink("zz")), want)
		})
	}
}

// SEC-2: a gitlink where a component's files are blocks as a nested
// repository there does, so a `git add` of the nested repository cannot
// turn the block into a pass; the fix moves or removes the submodule.
func TestGitlinksWhereComponentsAreBlock(t *testing.T) {
	for _, tt := range overlapCases {
		t.Run(tt.name, func(t *testing.T) {
			want := `another repository where a component's files are: "` + tt.dir + `" (component "` + tt.component +
				"\"), a gitlink (a submodule's commit): move the submodule out of the component's directory (`git mv`), or remove it (`git rm`)"
			assertBlocksBoth(t, append(nested("tools/upstream"), gitlink(tt.dir), gitlink("zz")), want)
		})
	}
}

// A left-out entry of a reason the use case does not know blocks where a
// component's files are, as the others do, naming the reason.
func TestUnknownLeftOutWhereComponentsAreBlocks(t *testing.T) {
	leftOut := []domain.LeftOut{{Path: "web/x", Reason: "other"}}
	assertBlocksBoth(t, leftOut, `"web/x" (component "web"), left out as "other": move it out of the component's directory`)
}

// Every entry that overlaps a component is named, each with its fix.
func TestEveryOverlappingEntryIsNamed(t *testing.T) {
	assertBlocksBoth(t, append(nested("web/a"), gitlink("web/b")),
		`"web/a" (component "web"), a nested repository: move it out of the component's directory, or add it to .gitignore at the repository's root as the line `+
			"`/web/a/`"+`; "web/b" (component "web"), a gitlink`)
}

// QT-5: the suggested .gitignore line escapes the name, so following it
// ignores that directory; a name no line can carry safely gets the way out
// of moving it only, and the next entry's text follows at once.
func TestNestedRepositoryWayOutEscapesTheName(t *testing.T) {
	assertBlocksBoth(t, nested("web/[x]"),
		`"web/[x]" (component "web"), a nested repository: move it out of the component's directory, or add it to .gitignore at the repository's root as the line `+
			"`/web/\\[x\\]/`;")
	assertBlocksBoth(t, append(nested("web/a\nb"), gitlink("web/c")),
		`"web/a\nb" (component "web"), a nested repository: move it out of the component's directory; "web/c"`)
}

// assertBlocksBoth fails unless a gate run and an audit with leftOut
// block with ErrRepositoryInComponent, mentioning want and no entry outside
// the components, before any gate runs.
func assertBlocksBoth(t *testing.T, leftOut []domain.LeftOut, want string) {
	t.Helper()
	repo := &fakeRepo{leftOut: leftOut, files: []string{"web/a.ts"}}
	gate := &fakeGate{name: "g"}
	load := NewLoadConfig(fakeSource{cfg: componentsConfig(t)}, repo)

	_, err := NewRunGates(load, repo, []port.Gate{gate}).Execute(t.Context(), RunGatesInput{})
	assertOverlapBlocks(t, err, want)
	_, err = NewRunAudit(load, repo, []port.Gate{gate}).Execute(t.Context(), AuditInput{})
	assertOverlapBlocks(t, err, want)
	if gate.got.Config.Components != nil {
		t.Fatal("a gate ran although a left-out entry blocks")
	}
}

func assertOverlapBlocks(t *testing.T, err error, want string) {
	t.Helper()
	if !errors.Is(err, ErrRepositoryInComponent) || !strings.Contains(err.Error(), want) ||
		strings.Contains(err.Error(), "tools/upstream") || strings.Contains(err.Error(), `"zz"`) {
		t.Fatalf("err = %v\nwant ErrRepositoryInComponent naming only %s", err, want)
	}
}

// An audit of part of the repository names, and is blocked by, only the
// entries inside that part.
func TestAuditLeavesOutWithinItsPath(t *testing.T) {
	repo := &fakeRepo{leftOut: nested("tools/upstream", "web/fork"), files: []string{"tools/a.sh", "web/a.ts"}}
	gate := &fakeGate{name: "g"}
	uc := NewRunAudit(NewLoadConfig(fakeSource{cfg: componentsConfig(t)}, repo), repo, []port.Gate{gate})

	report, err := uc.Execute(t.Context(), AuditInput{Path: "tools"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !slices.Equal(report.LeftOut, nested("tools/upstream")) || report.ChangedFiles != 1 {
		t.Fatalf("report = %+v, want tools/a.sh audited and tools/upstream named", report)
	}
	if _, err := uc.Execute(t.Context(), AuditInput{}); !errors.Is(err, ErrRepositoryInComponent) {
		t.Fatalf("whole audit: err = %v, want ErrRepositoryInComponent for web/fork", err)
	}
}

// CR-1: an audit of a path inside a nested repository or a gitlink sees
// the entry that holds it, as the whole audit does: inside a component it
// blocks, and outside every component the report names it, so the audit
// never passes silently having checked nothing.
func TestAuditOfAPathInsideALeftOutEntry(t *testing.T) {
	for _, entry := range []domain.LeftOut{nested("web")[0], gitlink("web")} {
		repo := &fakeRepo{leftOut: []domain.LeftOut{entry}, files: []string{"tools/a.sh"}}
		gate := &fakeGate{name: "g"}
		uc := NewRunAudit(NewLoadConfig(fakeSource{cfg: componentsConfig(t)}, repo), repo, []port.Gate{gate})
		if _, err := uc.Execute(t.Context(), AuditInput{Path: "web/app"}); !errors.Is(err, ErrRepositoryInComponent) {
			t.Fatalf("audit of web/app inside %s web: err = %v; want ErrRepositoryInComponent", entry.Reason, err)
		}
	}
	for _, entry := range []domain.LeftOut{nested("third")[0], gitlink("third")} {
		repo := &fakeRepo{leftOut: []domain.LeftOut{entry, gitlink("thirdparty")}, files: []string{"tools/a.sh"}}
		uc := NewRunAudit(NewLoadConfig(fakeSource{cfg: componentsConfig(t)}, repo), repo, []port.Gate{&fakeGate{name: "g"}})
		report, err := uc.Execute(t.Context(), AuditInput{Path: "third/lib"})
		if err != nil || !slices.Equal(report.LeftOut, []domain.LeftOut{entry}) || report.ChangedFiles != 0 {
			t.Fatalf("audit of third/lib inside %s third = %+v, %v; want it named, alone", entry.Reason, report, err)
		}
	}
}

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

// AC-10: a nested repository outside every component, and every gitlink,
// is left out: the gates run on the files and the report names each.
func TestRunGatesNamesWhatItLeavesOut(t *testing.T) {
	leftOut := append(nested("tools/upstream"), domain.LeftOut{Path: "web/sub", Reason: domain.LeftOutGitlink})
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

// SR-20: a nested repository inside a component, at its root, holding it,
// or inside a Go module or TypeScript project the gates build (each inside
// a component's root) blocks with the fix, for a gate run and an audit; no
// gate runs.
func TestNestedRepositoriesWhereComponentsAreBlock(t *testing.T) {
	tests := []struct{ name, dir, component string }{
		{"inside a component", "web/vendor/lib", "web"},
		{"at a component's root", "web", "web"},
		{"holding a component", "services", "services/*/api"},
		{"inside a Go module", "services/game/api/internal/fork", "services/*/api"},
		{"inside a TypeScript project", "web/app/src/fork", "web"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := `nested repository where a component's files are: "` + tt.dir + `" (component "` + tt.component + `")`
			leftOut := append(nested("tools/upstream", tt.dir), domain.LeftOut{Path: "zz", Reason: domain.LeftOutGitlink})
			repo := &fakeRepo{leftOut: leftOut, files: []string{"web/a.ts"}}
			gate := &fakeGate{name: "g"}
			load := NewLoadConfig(fakeSource{cfg: componentsConfig(t)}, repo)

			_, err := NewRunGates(load, repo, []port.Gate{gate}).Execute(t.Context(), RunGatesInput{})
			assertNestedBlocks(t, err, want)
			_, err = NewRunAudit(load, repo, []port.Gate{gate}).Execute(t.Context(), AuditInput{})
			assertNestedBlocks(t, err, want)
			if gate.got.Config.Components != nil {
				t.Fatal("a gate ran although a nested repository blocks")
			}
		})
	}
}

func assertNestedBlocks(t *testing.T, err error, want string) {
	t.Helper()
	if !errors.Is(err, ErrNestedRepository) || !strings.Contains(err.Error(), want) ||
		!strings.Contains(err.Error(), "move each out of the component's directory, or add it to .gitignore") || strings.Contains(err.Error(), "tools/upstream") {
		t.Fatalf("err = %v, want ErrNestedRepository naming only %s and the fix", err, want)
	}
}

// An audit of part of the repository names, and is blocked by, only the
// nested repositories inside that part.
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
	if _, err := uc.Execute(t.Context(), AuditInput{}); !errors.Is(err, ErrNestedRepository) {
		t.Fatalf("whole audit: err = %v, want ErrNestedRepository for web/fork", err)
	}
}

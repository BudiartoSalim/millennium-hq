package gate

import (
	"errors"
	"strings"
	"testing"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// fakeLocator finds every tool but the missing ones, by first name.
type fakeLocator struct {
	missing map[string]string
}

func (f fakeLocator) Locate(tool domain.ToolRequirement) error {
	if reason, ok := f.missing[tool.Names[0]]; ok {
		return errors.New(reason)
	}
	return nil
}

func TestToolchainPassesWhenEveryToolIsPresent(t *testing.T) {
	g := NewToolchain(fakeLocator{})
	in := port.GateInput{Config: domain.Config{Languages: domain.Languages()}}
	findings, err := g.Run(t.Context(), in)
	if err != nil || len(findings) != 0 {
		t.Fatalf("got findings %+v, err %v; want none", findings, err)
	}
}

// toolchainMissing are the tools fakeLocator cannot find in the tests
// below, with why.
var toolchainMissing = map[string]string{
	"gofmt":   "executable file not found in $PATH",
	"python3": "python3 is at /repo/.venv/bin/python3, which the engine does not run; install Python 3.10 or newer outside the repository",
	"mypy":    "executable file not found in $PATH",
}

// A missing mypy is reported in the full tier only, which alone runs it;
// the fast tier still reports the trusted tools (AC-11).
func TestToolchainReportsAMissingMypyInTheFullTierOnly(t *testing.T) {
	g := NewToolchain(fakeLocator{missing: toolchainMissing})
	for _, tier := range []domain.Tier{domain.TierFast, ""} {
		findings, err := g.Run(t.Context(), port.GateInput{Tier: tier, Config: domain.Config{
			Languages:       []domain.Language{domain.LanguagePython},
			PythonTypeCheck: domain.PythonTypeCheckMypy,
		}})
		if err != nil || len(findings) != 1 || !strings.HasPrefix(findings[0].Message, "python3, python or py is required") {
			t.Fatalf("tier %q: findings %+v, %v; want only the missing Python", tier, findings, err)
		}
	}
}

func TestToolchainBlocksOnEachMissingTool(t *testing.T) {
	missing := toolchainMissing
	g := NewToolchain(fakeLocator{missing: missing})
	in := port.GateInput{Tier: domain.TierFull, Config: domain.Config{
		Languages:       []domain.Language{domain.LanguageGo, domain.LanguagePython},
		PythonTypeCheck: domain.PythonTypeCheckMypy,
	}}
	findings, err := g.Run(t.Context(), in)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(findings) != 3 {
		t.Fatalf("want 3 findings, got %+v", findings)
	}
	for i, want := range []struct{ first, described string }{{"gofmt", "gofmt"}, {"python3", "python3, python or py"}, {"mypy", "mypy"}} {
		f := findings[i]
		if f.Gate != "toolchain" || f.Rule != "tool-missing" || !strings.HasPrefix(f.Message, want.described+" is required") || !strings.HasSuffix(f.Message, missing[want.first]) {
			t.Errorf("finding %d = %+v, want toolchain/tool-missing naming %s and why it cannot be run", i, f, want.described)
		}
	}
}

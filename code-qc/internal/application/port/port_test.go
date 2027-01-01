package port

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
)

func known(t *testing.T) domain.RuntimeCode {
	t.Helper()
	runtime, err := domain.NewRuntimeCode([]int{1}, strings.Repeat("a", 64), 1)
	if err != nil {
		t.Fatal(err)
	}
	return runtime
}

// plainOnly reports runtime code from a plain analysis, which it cannot be
// asked for: that is not established, so it must not count.
type plainOnly struct {
	runtime domain.RuntimeCode
	err     error
}

func (p plainOnly) Analyze(_ context.Context, path string, _ []byte) (domain.FileFacts, error) {
	return domain.FileFacts{Path: path, Runtime: p.runtime}, p.err
}

type withRuntime struct{ plainOnly }

func (w withRuntime) AnalyzeRuntime(_ context.Context, path string, _ []byte) (domain.FileFacts, error) {
	return domain.FileFacts{Path: path + " (runtime)", Runtime: w.runtime}, w.err
}

// The shape of ForeignCoverageSource, as the tests gate's fakes and
// goanalyzer.Sources implement it: the code a directory's Go sources lend,
// or why that is unknown, per directory. The port has no logic of its own
// to run; this fails to compile when its shape changes.
var _ ForeignCoverageSource = lenderFunc(nil)

type lenderFunc func(dir string) ([]domain.ForeignCoverage, error)

func (f lenderFunc) GoForeignCoverage(dir string) ([]domain.ForeignCoverage, error) { return f(dir) }

// The shape of ToolLocator, as the toolchain gate's fake and toolpath.Tools
// implement it: it is asked for the whole requirement, since whose code a
// tool runs decides where it may come from. The port has no logic of its
// own to run; this fails to compile when its shape changes.
var _ ToolLocator = locatorFunc(nil)

type locatorFunc func(domain.ToolRequirement) error

func (f locatorFunc) Locate(tool domain.ToolRequirement) error { return f(tool) }

// The shape of MeasurementStore, as the measurements store and the use cases'
// fakes implement it: append one record, best effort, since no verdict
// depends on it (SR-2); and read the last days days, degrading instead of
// failing, since a corrupt store must never crash `stats` (SR-3). The port
// has no logic of its own to run; this fails to compile when its shape
// changes.
var _ MeasurementStore = measurementStore{}

type measurementStore struct{}

func (measurementStore) Append(domain.Measurement) error       { return nil }
func (measurementStore) Records(int, func(domain.Measurement)) {}

// The shape of GoEnvironment, as the gates' fakes and goenv.Environment
// implement it: the GOFLAGS the go command would run with, where it keeps
// its caches and what the trusted go is, the GOENV file's settings beside
// their defaults and its GOTOOLCHAIN, where GOMODCACHE was set, whether a
// path lies outside every agent folder, and a probe of whether a directory
// can be written. The port has no logic of its own to run; this fails to
// compile when its shape changes.
var _ GoEnvironment = goEnvironment{}

type goEnvironment struct{}

func (goEnvironment) GoSettings(context.Context) (domain.GoSettings, error) {
	return domain.GoSettings{}, nil
}

func (goEnvironment) GoEnvFile(context.Context, []string) ([]domain.GoEnvSetting, error) {
	return nil, nil
}

func (goEnvironment) ProbeWritable(string) error { return nil }

func (goEnvironment) GoEnvFileToolchain(context.Context, string) (string, error) { return "", nil }

func (goEnvironment) GoModCacheOrigin(context.Context) (domain.GoModCacheOrigin, error) {
	return "", nil
}

func (goEnvironment) CheckOutsideAgentFolders(string) error { return nil }

// The shape of Repository, as the use cases' fakes and gitrepo.Repository
// implement it: the change set, the files, whether a revision tracks a
// path, and why the repository cannot be checked safely here (SR-27). The
// port has no logic of its own to run; this fails to compile when its shape
// changes.
var _ Repository = repository{}

type repository struct{}

func (repository) Changes(context.Context, string) (domain.ChangeSet, error) {
	return domain.ChangeSet{}, nil
}

func (repository) Files(context.Context) (domain.WorkingFiles, error) {
	return domain.WorkingFiles{}, nil
}

func (repository) Tracked(context.Context, string, string) (bool, error) { return false, nil }

func (repository) Supported() error { return nil }

func TestAnalyzeRuntime(t *testing.T) {
	failure := errors.New("syntax error")
	tests := []struct {
		name      string
		analyzer  Analyzer
		wantPath  string
		wantKnown bool
		wantErr   error
	}{
		{"runtime analyzer", withRuntime{plainOnly{runtime: known(t)}}, "a.ts (runtime)", true, nil},
		{"runtime analyzer that fails", withRuntime{plainOnly{err: failure}}, "a.ts (runtime)", false, failure},
		{"plain analyzer", plainOnly{runtime: known(t)}, "a.ts", false, nil},
		{"plain analyzer that fails", plainOnly{runtime: known(t), err: failure}, "a.ts", false, failure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			facts, err := AnalyzeRuntime(t.Context(), tt.analyzer, "a.ts", []byte("x"))
			if facts.Path != tt.wantPath || facts.Runtime.Known() != tt.wantKnown || !errors.Is(err, tt.wantErr) {
				t.Fatalf("AnalyzeRuntime = %+v, %v; want path %q, known runtime %v, error %v", facts, err, tt.wantPath, tt.wantKnown, tt.wantErr)
			}
		})
	}
}

// The use cases tell a repository taken from elsewhere from a missing
// config by these sentinels, so neither may match the other, wrapped or
// not.
func TestSentinelsAreDistinct(t *testing.T) {
	moved := fmt.Errorf("git takes it from core.worktree: %w", ErrMovedRepository)
	if errors.Is(moved, ErrConfigNotFound) || !errors.Is(moved, ErrMovedRepository) {
		t.Fatalf("a moved repository: errors.Is says %v for ErrConfigNotFound, %v for ErrMovedRepository", errors.Is(moved, ErrConfigNotFound), errors.Is(moved, ErrMovedRepository))
	}
	if errors.Is(fmt.Errorf("load: %w", ErrConfigNotFound), ErrMovedRepository) {
		t.Fatal("a missing config counts as a moved repository")
	}
}

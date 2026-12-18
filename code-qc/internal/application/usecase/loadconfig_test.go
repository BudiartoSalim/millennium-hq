package usecase

import (
	"errors"
	"fmt"
	"testing"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// Supported: the use cases' fake repository can be checked; one that
// cannot is an unsupportedRepo.
func (f *fakeRepo) Supported() error { return nil }

// unsupportedRepo is a fake repository that cannot be checked safely here,
// such as one on a git too old for the engine's protections.
type unsupportedRepo struct {
	*fakeRepo
	err error
}

func (u unsupportedRepo) Supported() error { return u.err }

// loadCase is one repository the config is loaded for.
type loadCase struct {
	name        string
	source      fakeSource
	local       fakeSource
	repo        port.Repository
	wantEnabled bool
	wantErr     error
}

// movedCases are repositories git takes from elsewhere (SR-23c): opted in
// by the config committed at HEAD, or the local one, they are refused,
// whatever the working tree holds; otherwise they are not opted in, even
// with a config in the working tree, which is not the one git would check.
func movedCases(valid domain.Config, loadErr error) []loadCase {
	moved := fmt.Errorf("git takes the working tree from core.worktree: %w", port.ErrMovedRepository)
	notFound := fakeSource{err: port.ErrConfigNotFound}
	return []loadCase{
		{"moved, committed", notFound, notFound, unsupportedRepo{&fakeRepo{tracked: true}, moved}, false, port.ErrMovedRepository},
		{"moved, committed and in the working tree", fakeSource{cfg: valid}, notFound, unsupportedRepo{&fakeRepo{tracked: true}, moved}, false, port.ErrMovedRepository},
		{"moved, opted in locally", notFound, fakeSource{cfg: valid}, unsupportedRepo{&fakeRepo{}, moved}, false, port.ErrMovedRepository},
		{"moved, not opted in", fakeSource{cfg: valid}, notFound, unsupportedRepo{&fakeRepo{}, moved}, false, nil},
		{"moved, committed config unknown", notFound, notFound, unsupportedRepo{&fakeRepo{trackedErr: loadErr}, moved}, false, loadErr},
		{"moved, local config broken", notFound, fakeSource{err: loadErr}, unsupportedRepo{&fakeRepo{}, moved}, false, loadErr},
	}
}

func TestLoadConfig(t *testing.T) {
	valid := domain.Config{Languages: []domain.Language{domain.LanguageGo}}
	loadErr := errors.New("disk on fire")
	tooOld := errors.New("git 2.30 is too old")
	tests := []loadCase{
		{"config present", fakeSource{cfg: valid}, fakeSource{err: port.ErrConfigNotFound}, &fakeRepo{}, true, nil},
		{"never configured", fakeSource{err: port.ErrConfigNotFound}, fakeSource{err: port.ErrConfigNotFound}, &fakeRepo{tracked: false}, false, nil},
		{"removed from working tree", fakeSource{err: port.ErrConfigNotFound}, fakeSource{err: port.ErrConfigNotFound}, &fakeRepo{tracked: true}, false, ErrConfigRemoved},
		{"load fails", fakeSource{err: loadErr}, fakeSource{err: port.ErrConfigNotFound}, &fakeRepo{}, false, loadErr},
		{"tracked check fails", fakeSource{err: port.ErrConfigNotFound}, fakeSource{err: port.ErrConfigNotFound}, &fakeRepo{trackedErr: loadErr}, false, loadErr},
		// SR-27 and SR-30: only an opted-in repository needs the protections
		// a repository that cannot be checked here lacks.
		{"opted in where it cannot be checked", fakeSource{cfg: valid}, fakeSource{err: port.ErrConfigNotFound}, unsupportedRepo{&fakeRepo{}, tooOld}, false, tooOld},
		{"opted in locally where it cannot be checked", fakeSource{err: port.ErrConfigNotFound}, fakeSource{cfg: valid}, unsupportedRepo{&fakeRepo{}, tooOld}, false, tooOld},
		{"opted in locally", fakeSource{err: port.ErrConfigNotFound}, fakeSource{cfg: valid}, &fakeRepo{}, true, nil},
		{"never configured where it cannot be checked", fakeSource{err: port.ErrConfigNotFound}, fakeSource{err: port.ErrConfigNotFound}, unsupportedRepo{&fakeRepo{}, tooOld}, false, nil},
		{"removed where it cannot be checked", fakeSource{err: port.ErrConfigNotFound}, fakeSource{err: port.ErrConfigNotFound}, unsupportedRepo{&fakeRepo{tracked: true}, tooOld}, false, ErrConfigRemoved},
	}
	tests = append(tests, movedCases(valid, loadErr)...)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, enabled, err := NewLoadConfig(tt.source, tt.repo).WithLocal(tt.local).Execute(t.Context())
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if enabled != tt.wantEnabled {
				t.Fatalf("enabled = %v, want %v", enabled, tt.wantEnabled)
			}
			if enabled && !cfg.Has(domain.LanguageGo) {
				t.Fatalf("config not returned: %+v", cfg)
			}
		})
	}
}

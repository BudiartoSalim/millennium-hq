package usecase

import (
	"errors"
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

func TestLoadConfig(t *testing.T) {
	valid := domain.Config{Languages: []domain.Language{domain.LanguageGo}}
	loadErr := errors.New("disk on fire")
	tooOld := errors.New("git 2.30 is too old")
	tests := []struct {
		name        string
		source      fakeSource
		local       fakeSource
		repo        port.Repository
		wantEnabled bool
		wantErr     error
	}{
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

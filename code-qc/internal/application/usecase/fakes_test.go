package usecase

import (
	"context"
	"time"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

type fakeSource struct {
	cfg domain.Config
	err error
}

func (f fakeSource) Load() (domain.Config, error) { return f.cfg, f.err }

type fakeRepo struct {
	changes    []domain.ChangedFile
	changesErr error
	files      []string
	filesErr   error
	// leftOut is what both Changes and Files list apart.
	leftOut    []domain.LeftOut
	tracked    bool
	trackedErr error
	gotBase    string
}

func (f *fakeRepo) Changes(_ context.Context, base string) (domain.ChangeSet, error) {
	f.gotBase = base
	return domain.ChangeSet{Base: "base-tree", Files: f.changes, LeftOut: f.leftOut}, f.changesErr
}

func (f *fakeRepo) Files(context.Context) (domain.WorkingFiles, error) {
	return domain.WorkingFiles{Paths: f.files, LeftOut: f.leftOut}, f.filesErr
}

func (f *fakeRepo) Tracked(context.Context, string, string) (bool, error) {
	return f.tracked, f.trackedErr
}

type fakeGate struct {
	name     string
	findings []domain.Finding
	err      error
	panicked bool
	// sleep is how long Run takes before answering, for the timing tests.
	sleep time.Duration
	got   port.GateInput
}

func (f *fakeGate) Name() string { return f.name }

func (f *fakeGate) Rules() []port.Rule {
	return []port.Rule{{Name: "r", Disableable: true}, {Name: "broken", Disableable: false}}
}

func (f *fakeGate) Run(_ context.Context, in port.GateInput) ([]domain.Finding, error) {
	f.got = in
	if f.sleep > 0 {
		time.Sleep(f.sleep)
	}
	if f.panicked {
		panic("boom")
	}
	return f.findings, f.err
}

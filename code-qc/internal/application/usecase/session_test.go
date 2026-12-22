package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// fakeHooks is one repository a hook checks, as opened.
type fakeHooks struct {
	root      string
	decision  domain.GuardDecision
	guardErr  error
	report    domain.Report
	stopErr   error
	cfg       domain.Config
	enabled   bool
	configErr error
	committed bool
	commitErr error
	// openErr is what opening it fails with; stops counts its runs, and
	// closed how often it was released.
	openErr       error
	stops, closed int
}

func (f *fakeHooks) Root() string { return f.root }
func (f *fakeHooks) Guard(context.Context) (domain.GuardDecision, error) {
	return f.decision, f.guardErr
}
func (f *fakeHooks) Stop(context.Context) (domain.Report, error) {
	f.stops++
	return f.report, f.stopErr
}
func (f *fakeHooks) Config(context.Context) (domain.Config, bool, error) {
	return f.cfg, f.enabled, f.configErr
}
func (f *fakeHooks) CommittedConfig(context.Context) (bool, error) { return f.committed, f.commitErr }
func (f *fakeHooks) Close()                                        { f.closed++ }

// repository is f as a HookRepository.
func (f *fakeHooks) repository() HookRepository {
	return HookRepository{Root: f.root, Open: func(context.Context) (RepositoryHooks, error) {
		if f.openErr != nil {
			return nil, f.openErr
		}
		return f, nil
	}}
}

// own is f as the working directory's own repository.
func (f *fakeHooks) own() *HookRepository {
	r := f.repository()
	return &r
}

var (
	sessionPassing = domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "g"}}}
	sessionFailing = domain.Report{Enabled: true, Results: []domain.GateResult{{Gate: "g", Findings: []domain.Finding{{Gate: "g", Rule: "r"}}}}}
	nothingThere   = fmt.Errorf("git: %w", ErrNothingToCheck)
)

// SR-24, SR-24b: a Stop runs the gates of each of the project's
// repositories, enclosing ones included, and of the working directory's
// own; it keeps the runs of repositories that are opted in or could not be
// checked, and names each when there are several. Each repository opened
// is released.
func TestCheckSessionStopsInEveryRepository(t *testing.T) {
	project := &fakeHooks{root: "/p/svc", report: sessionPassing}
	enclosing := &fakeHooks{root: "/p", report: sessionPassing}
	quiet := &fakeHooks{root: "/q"}
	own := &fakeHooks{root: "/p/svc/n", report: sessionFailing}
	check := NewCheckSession(SessionRepositories{Project: []HookRepository{project.repository(), enclosing.repository(), quiet.repository()}, Own: own.own()})
	runs := check.Stop(t.Context(), MainStop)
	var names []string
	for _, run := range runs {
		names = append(names, run.Repository)
	}
	want := []string{domain.RepositoryAt("/p/svc"), domain.RepositoryAt("/p"), domain.RepositoryAt("/p/svc/n")}
	if !slices.Equal(names, want) {
		t.Fatalf("runs named %q, want %q", names, want)
	}
	for _, f := range []*fakeHooks{project, enclosing, quiet, own} {
		if f.stops != 1 || f.closed != 1 {
			t.Errorf("%s: %d runs, released %d times; want once each", f.root, f.stops, f.closed)
		}
	}
}

// SR-24f: a failing run of the project's nearest repository, while the
// agent works outside its checkout, or of an enclosing one, is named as
// the session's and followed by the note; a passing one is named plainly,
// and so is any run while the agent works inside the project.
func TestCheckSessionNamesTheSessionsRepositories(t *testing.T) {
	tests := []struct {
		name     string
		project  domain.Report
		outside  bool
		wantName string
		wantNote string
	}{
		{"failing, outside", sessionFailing, true, domain.SessionProject("/p"), domain.SessionProjectNote},
		{"passing, outside", sessionPassing, true, domain.RepositoryAt("/p"), ""},
		{"failing, inside", sessionFailing, false, domain.RepositoryAt("/p"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			project := &fakeHooks{root: "/p", report: tt.project}
			own := &fakeHooks{root: "/q", report: sessionPassing}
			runs := NewCheckSession(SessionRepositories{Project: []HookRepository{project.repository()}, Own: own.own(), Outside: tt.outside}).Stop(t.Context(), MainStop)
			if len(runs) != 2 || runs[0].Repository != tt.wantName || runs[0].Note != tt.wantNote || runs[1].Note != "" {
				t.Fatalf("runs %+v; want the project named %q with note %q", runs, tt.wantName, tt.wantNote)
			}
		})
	}
	failing := &fakeHooks{root: "/mono", report: sessionFailing}
	runs := NewCheckSession(SessionRepositories{Project: []HookRepository{(&fakeHooks{root: "/mono/svc"}).repository(), failing.repository()}}).Stop(t.Context(), MainStop)
	if len(runs) != 1 || runs[0].Repository != domain.EnclosingProject("/mono") || runs[0].Note != domain.SessionProjectNote {
		t.Fatalf("runs %+v; want the enclosing repository named with the note", runs)
	}
}

// SR-24: a repository that cannot be opened is a run that could not
// decide; one that is not a repository after all, or not opted in, is no
// run; a single run is not named.
func TestCheckSessionStopProblems(t *testing.T) {
	tests := []struct {
		name      string
		project   *fakeHooks
		own       *fakeHooks
		wantRuns  int
		wantError string
	}{
		{"the project cannot be opened", &fakeHooks{openErr: errors.New("git timed out")}, nil, 1, "git timed out"},
		{"the project's gates cannot run", &fakeHooks{stopErr: errors.New("config broken")}, nil, 1, "config broken"},
		{"the own one cannot be opened", &fakeHooks{}, &fakeHooks{root: "/q", openErr: errors.New("git timed out")}, 1, "git timed out"},
		{"the own one is no repository", &fakeHooks{}, &fakeHooks{openErr: nothingThere}, 0, ""},
		{"the project is no repository", &fakeHooks{openErr: nothingThere}, nil, 0, ""},
	}
	// With several runs, an own repository no file shows is named so.
	unnamed := &fakeHooks{openErr: errors.New("git timed out")}
	runs := NewCheckSession(sessionOf([]*fakeHooks{{report: sessionPassing}}, unnamed, false)).Stop(t.Context(), MainStop)
	if len(runs) != 2 || runs[1].Repository != "the working directory's own repository" {
		t.Fatalf("runs %+v; want the own repository named as the working directory's", runs)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repos := SessionRepositories{Project: []HookRepository{tt.project.repository()}}
			if tt.own != nil {
				repos.Own = tt.own.own()
			}
			runs := NewCheckSession(repos).Stop(t.Context(), MainStop)
			if len(runs) != tt.wantRuns || tt.wantRuns == 1 && (runs[0].Repository != "" || !strings.Contains(fmt.Sprint(runs[0].Problem), tt.wantError)) {
				t.Fatalf("runs %+v; want %d, failing with %q", runs, tt.wantRuns, tt.wantError)
			}
		})
	}
}

// SR-24c (U-30): only a SubagentStop checks a linked worktree in place of
// the project's nearest repository, and only one whose record points back
// and that is opted in by a committed config; enclosing repositories are
// still checked.
func TestCheckSessionSwapsOnlyForASubagentInItsWorktree(t *testing.T) {
	tests := []struct {
		name      string
		kind      StopKind
		swappable bool
		own       *fakeHooks
		want      bool
	}{
		{"a subagent in its worktree", SubagentStop, true, &fakeHooks{committed: true}, true},
		{"the main agent", MainStop, true, &fakeHooks{committed: true}, false},
		{"a record that does not point back", SubagentStop, false, &fakeHooks{committed: true}, false},
		{"not opted in at its HEAD", SubagentStop, true, &fakeHooks{}, false},
		{"its opt-in cannot be told", SubagentStop, true, &fakeHooks{committed: true, commitErr: errors.New("git timed out")}, false},
		{"no repository there after all", SubagentStop, true, &fakeHooks{committed: true, openErr: nothingThere}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			project := &fakeHooks{root: "/p", report: sessionFailing}
			enclosing := &fakeHooks{root: "/", report: sessionPassing}
			tt.own.root, tt.own.report = "/p/.claude/worktrees/x", sessionPassing
			repos := SessionRepositories{Project: []HookRepository{project.repository(), enclosing.repository()}, Own: tt.own.own(), Swappable: tt.swappable, Outside: true}
			NewCheckSession(repos).Stop(t.Context(), tt.kind)
			if swapped := project.stops == 0; swapped != tt.want || enclosing.stops != 1 {
				t.Fatalf("project run %d times, enclosing %d; want swapped: %v", project.stops, enclosing.stops, tt.want)
			}
		})
	}
}

// SR-24, SR-24d, SR-24f: a tool call is denied by any repository's guard;
// the project's deny or failure, while the agent works outside it or from
// an enclosing repository, names that repository, and its failure says
// only the user can fix it. The own repository's guard is asked last, and
// never in the project's place.
func TestCheckSessionGuard(t *testing.T) {
	deny := domain.GuardDecision{Deny: true, Reason: "protected"}
	tests := []struct {
		name       string
		project    []*fakeHooks
		own        *fakeHooks
		outside    bool
		wantReason string
		wantErr    []string
	}{
		{"everyone allows", []*fakeHooks{{}}, &fakeHooks{}, true, "", nil},
		{"the project denies, inside", []*fakeHooks{{root: "/p", decision: deny}}, &fakeHooks{}, false, "protected", nil},
		{"the project denies, outside", []*fakeHooks{{root: "/p", decision: deny}}, &fakeHooks{}, true,
			"millennium-code-qc: " + domain.SessionProjectGuard(domain.SessionProject("/p")) + ": protected", nil},
		{"an enclosing one denies", []*fakeHooks{{root: "/p"}, {root: "/mono", decision: deny}}, nil, false,
			"millennium-code-qc: " + domain.SessionProjectGuard(domain.EnclosingProject("/mono")) + ": protected", nil},
		{"the own one denies", []*fakeHooks{{}}, &fakeHooks{decision: deny}, true, "protected", nil},
		{"the project fails, inside", []*fakeHooks{{guardErr: errors.New("record unreadable")}}, &fakeHooks{}, false, "", []string{"record unreadable", domain.UserOnlyFix}},
		{"the project fails, outside", []*fakeHooks{{root: "/p", openErr: errors.New("record unreadable")}}, &fakeHooks{}, true, "",
			[]string{domain.SessionProject("/p"), "record unreadable", domain.UserOnlyFix}},
		{"the own one fails", []*fakeHooks{{}}, &fakeHooks{openErr: errors.New("git timed out")}, true, "", []string{"the working directory's own repository: git timed out"}},
		{"only the own one, failing", nil, &fakeHooks{openErr: errors.New("git timed out")}, false, "", []string{"git timed out"}},
		{"no repository after all", []*fakeHooks{{openErr: nothingThere}}, &fakeHooks{openErr: nothingThere}, true, "", nil},
		{"the project allows, no own repository", []*fakeHooks{{}}, nil, false, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decision, err := NewCheckSession(sessionOf(tt.project, tt.own, tt.outside)).Guard(t.Context())
			if decision.Reason != tt.wantReason || (err != nil) != (tt.wantErr != nil) {
				t.Fatalf("decision %+v, err %v; want reason %q, error %v", decision, err, tt.wantReason, tt.wantErr)
			}
			assertErrSays(t, err, tt.wantErr)
		})
	}
}

// assertErrSays fails unless err says each of wants.
func assertErrSays(t *testing.T, err error, wants []string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err %q does not say %q", err, want)
		}
	}
}

// sessionOf is the session of the project's repositories and the own one,
// nil when there is none.
func sessionOf(project []*fakeHooks, own *fakeHooks, outside bool) SessionRepositories {
	repos := SessionRepositories{Outside: outside}
	for _, f := range project {
		repos.Project = append(repos.Project, f.repository())
	}
	if own != nil {
		repos.Own = own.own()
	}
	return repos
}

// A briefing comes from the own repository when it is opted in, else from
// the project's first that is; one that cannot be opened blocks it, one
// whose config cannot be read briefs nothing.
func TestCheckSessionBriefing(t *testing.T) {
	own := domain.Config{PythonTypeCheck: domain.PythonTypeCheckMypy}
	tests := []struct {
		name    string
		project []*fakeHooks
		own     *fakeHooks
		want    bool
		mypy    bool
		wantErr bool
	}{
		{"the own one opted in", []*fakeHooks{{enabled: true}}, &fakeHooks{cfg: own, enabled: true}, true, true, false},
		{"the project's", []*fakeHooks{{enabled: true}}, &fakeHooks{}, true, false, false},
		{"an enclosing one's", []*fakeHooks{{}, {enabled: true}}, nil, true, false, false},
		{"none opted in", []*fakeHooks{{}}, &fakeHooks{openErr: nothingThere}, false, false, false},
		{"a config that cannot be read", []*fakeHooks{{enabled: true, configErr: errors.New("bad json")}}, nil, false, false, false},
		{"the own one cannot be opened", []*fakeHooks{{enabled: true}}, &fakeHooks{openErr: errors.New("git timed out")}, false, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, ok, err := NewCheckSession(sessionOf(tt.project, tt.own, false)).Briefing(t.Context())
			if ok != tt.want || (cfg.PythonTypeCheck == domain.PythonTypeCheckMypy) != tt.mypy || (err != nil) != tt.wantErr {
				t.Fatalf("briefing %+v, %v, %v; want %v (mypy %v, error %v)", cfg, ok, err, tt.want, tt.mypy, tt.wantErr)
			}
		})
	}
	if !NewCheckSession(SessionRepositories{}).Empty() || NewCheckSession(SessionRepositories{Own: (&fakeHooks{}).own()}).Empty() {
		t.Fatal("a session is empty only with no repository at all")
	}
}

// SR-24c: a repository is opted in at its HEAD only when its config can be
// read and is committed there.
func TestLoadConfigCommitted(t *testing.T) {
	tests := []struct {
		name   string
		source fakeSource
		repo   *fakeRepo
		want   bool
		err    bool
	}{
		{"committed", fakeSource{}, &fakeRepo{tracked: true}, true, false},
		{"written, not committed", fakeSource{}, &fakeRepo{}, false, false},
		{"no config", fakeSource{err: port.ErrConfigNotFound}, &fakeRepo{tracked: true}, false, false},
		{"git fails", fakeSource{}, &fakeRepo{trackedErr: errors.New("git timed out")}, false, true},
	}
	for _, tt := range tests {
		got, err := NewLoadConfig(tt.source, tt.repo).Committed(t.Context())
		if got != tt.want || (err != nil) != tt.err {
			t.Errorf("%s: %v, %v; want %v (error %v)", tt.name, got, err, tt.want, tt.err)
		}
	}
}

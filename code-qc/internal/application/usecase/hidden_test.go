package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/domain"
)

// hiddenRepo is a port.Repository that reports the given hidden files and
// records whether Changes ran: a repository that is not opted in must not
// reach it, so neither the marks nor the replacements git reads for them
// can refuse one (SR-7).
type hiddenRepo struct {
	hidden []domain.HiddenFile
	called bool
}

func (f *hiddenRepo) Changes(_ context.Context, _ string) (domain.ChangeSet, error) {
	f.called = true
	return domain.ChangeSet{Base: "base-tree", Hidden: f.hidden}, nil
}

func (f *hiddenRepo) Files(context.Context) (domain.WorkingFiles, error) {
	return domain.WorkingFiles{}, nil
}

func (f *hiddenRepo) Tracked(context.Context, string, string) (bool, error) {
	return false, nil
}

func (f *hiddenRepo) Supported() error { return nil }

// hostileNames are file names that could run from a message: a command
// substitution, a backtick and a newline.
var hostileNames = []string{"$(x).sh", "back`tick.sh", "new\nline.sh"}

// elevenHiddenNames are the names of the eleven marked files: the three
// hostile names and eight ordinary ones. elevenHidden builds from them and
// TestHiddenMessageCommandsNameNoFile checks the message against them, so
// the tests cannot check different names from the ones the files carry
// (MR-6).
func elevenHiddenNames() []string {
	names := append([]string{}, hostileNames...)
	for i := 0; i < 8; i++ {
		names = append(names, fmt.Sprintf("f%d.go", i))
	}
	return names
}

// elevenHidden is eleven marked files: the three hostile names and eight
// ordinary ones, the marks alternating.
func elevenHidden() []domain.HiddenFile {
	var hidden []domain.HiddenFile
	for i, name := range elevenHiddenNames() {
		mark := domain.HiddenAssumeUnchanged
		if i%2 == 1 {
			mark = domain.HiddenSkipWorktree
		}
		hidden = append(hidden, domain.HiddenFile{Path: name, Mark: mark})
	}
	return hidden
}

// SR-5: the message names at most ten files and counts the rest, so
// thousands of marks cannot flood it (T10).
func TestHiddenMessageNamesAtMostTenAndCountsTheRest(t *testing.T) {
	msg := hiddenProblemMessage(t, elevenHidden())
	if got := strings.Count(msg, "\n  \""); got != maxNamedHidden {
		t.Errorf("the message names %d files, want %d", got, maxNamedHidden)
	}
	if !strings.Contains(msg, "and 1 more") {
		t.Errorf("the message does not count the marks past %d: %s", maxNamedHidden, msg)
	}
}

// SR-5: the message says the mark may be the user's own — ask before
// clearing it, and do not commit that file (T8) — and shows fixed commands
// naming <file>, never a real name, so one holding a command substitution
// cannot run from a command to paste (T7).
func TestHiddenMessageCommandsNameNoFile(t *testing.T) {
	names := elevenHiddenNames()
	msg := hiddenProblemMessage(t, elevenHidden())
	if !strings.Contains(msg, "ask before clearing it") || !strings.Contains(msg, "do not commit that file") {
		t.Errorf("the message does not say the mark may be the user's own: %s", msg)
	}
	if !strings.Contains(msg, "git update-index --no-assume-unchanged <file>") || !strings.Contains(msg, "git update-index --no-skip-worktree <file>") {
		t.Errorf("the message lacks a fixed clear command: %s", msg)
	}
	for _, line := range strings.Split(msg, "\n") {
		if !strings.Contains(line, "git update-index") {
			continue
		}
		if !strings.Contains(line, "<file>") {
			t.Errorf("a command line does not name <file>: %q", line)
		}
		for _, name := range names {
			if strings.Contains(line, name) {
				t.Errorf("a file name entered the command line: %q", line)
			}
		}
	}
}

// SR-5: every name is quoted, so one holding a command substitution, a
// backtick or a newline cannot forge a message line.
func TestHiddenMessageQuotesNames(t *testing.T) {
	msg := hiddenProblemMessage(t, elevenHidden())
	if !strings.Contains(msg, `"$(x).sh"`) || !strings.Contains(msg, "\"back`tick.sh\"") {
		t.Errorf("the message does not quote the names: %s", msg)
	}
	if strings.Contains(msg, "new\nline.sh") {
		t.Errorf("a name holding a raw newline entered the message: %s", msg)
	}
	if !strings.Contains(msg, `"new\nline.sh"`) {
		t.Errorf("the name holding a newline is not quoted escaped: %s", msg)
	}
}

func hiddenProblemMessage(t *testing.T, hidden []domain.HiddenFile) string {
	t.Helper()
	err := hiddenProblem(hidden)
	if err == nil {
		t.Fatal("hiddenProblem accepted marked files")
	}
	if !errors.Is(err, ErrHiddenFile) {
		t.Errorf("err = %v, want it to wrap ErrHiddenFile", err)
	}
	return err.Error()
}

// SEC-1: a file carrying both marks is guided correctly: the message names
// both clear commands and says a file carrying two needs both, since
// clearing one may leave the other blocking.
func TestHiddenMessageGuidesADoublyMarkedFile(t *testing.T) {
	msg := hiddenProblemMessage(t, []domain.HiddenFile{{Path: "both.txt", Mark: domain.HiddenSkipWorktreeAssumeUnchanged}})
	if !strings.Contains(msg, "git update-index --no-assume-unchanged <file>") || !strings.Contains(msg, "git update-index --no-skip-worktree <file>") {
		t.Errorf("the message does not name both clear commands: %s", msg)
	}
	if !strings.Contains(msg, "and both when a file carries two") {
		t.Errorf("the message does not say a doubly-marked file needs both cleared: %s", msg)
	}
	if !strings.Contains(msg, "skip-worktree+assume-unchanged") {
		t.Errorf("the message does not name the doubly-marked file's mark: %s", msg)
	}
}

// AC-4: a marked file the config excludes does not block the gates; scope,
// which checks every changed path, refuses it even so.
func TestHiddenExclusionDiffersBetweenGateAndScope(t *testing.T) {
	cfg, err := domain.NewConfig(domain.ConfigInput{Version: ptr(1), Languages: []string{"go"}, Exclude: []string{"secret/**"}})
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	hidden := []domain.HiddenFile{
		{Path: "secret/.env", Mark: domain.HiddenSkipWorktree},
		{Path: "main.go", Mark: domain.HiddenAssumeUnchanged},
	}

	if err := checkHidden(cfg, hidden); err == nil || !strings.Contains(err.Error(), "main.go") || strings.Contains(err.Error(), "secret/.env") {
		t.Fatalf("checkHidden = %v; want it to name main.go alone", err)
	}
	if err := hiddenProblem(hidden); err == nil || !strings.Contains(err.Error(), "secret/.env") || !strings.Contains(err.Error(), "main.go") {
		t.Fatalf("hiddenProblem = %v; want it to name both", err)
	}
}

// AC-2 and AC-3: a marked file blocks the run with an error naming the
// file, before any gate runs: it is not a finding, so no config switches
// the check off.
func TestRunGatesRefusesHiddenFiles(t *testing.T) {
	repo := &hiddenRepo{hidden: []domain.HiddenFile{{Path: "main.go", Mark: domain.HiddenAssumeUnchanged}}}
	gate := &fakeGate{name: "g"}
	uc := NewRunGates(NewLoadConfig(enabledSource(), repo), repo, []port.Gate{gate})

	_, err := uc.Execute(t.Context(), RunGatesInput{})
	if !errors.Is(err, ErrHiddenFile) {
		t.Fatalf("err = %v, want ErrHiddenFile", err)
	}
	if !strings.Contains(err.Error(), "main.go") {
		t.Errorf("err = %v; want it to name the file", err)
	}
	if gate.got.Config.Languages != nil {
		t.Error("the gates ran although a marked file blocks the run")
	}
}

// AC-4: the gates pass a run whose only marked files the config excludes.
func TestRunGatesPassesHiddenFilesTheConfigExcludes(t *testing.T) {
	cfg, err := domain.NewConfig(domain.ConfigInput{Version: ptr(1), Languages: []string{"go"}, Exclude: []string{"secret/**"}})
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	repo := &hiddenRepo{hidden: []domain.HiddenFile{{Path: "secret/.env", Mark: domain.HiddenSkipWorktree}}}
	uc := NewRunGates(NewLoadConfig(fakeSource{cfg: cfg}, repo), repo, []port.Gate{&fakeGate{name: "g"}})

	report, err := uc.Execute(t.Context(), RunGatesInput{})
	if err != nil || !report.Passed() {
		t.Fatalf("Execute = %+v, %v; want a pass", report, err)
	}
}

// SR-7: a repository that is not opted in is never refused for marks or
// replacements: the run passes and Changes never runs, so no mark is read
// and no replacement can be followed.
func TestRunGatesNeverRefusesARepositoryThatIsNotOptedIn(t *testing.T) {
	repo := &hiddenRepo{hidden: []domain.HiddenFile{{Path: "main.go", Mark: domain.HiddenAssumeUnchanged}}}
	notFound := fakeSource{err: port.ErrConfigNotFound}
	uc := NewRunGates(NewLoadConfig(notFound, repo), repo, []port.Gate{&fakeGate{name: "g"}})

	report, err := uc.Execute(t.Context(), RunGatesInput{Config: ConfigOptional})
	if err != nil || report.Enabled {
		t.Fatalf("Execute = %+v, %v; want a pass of a repository that is not opted in", report, err)
	}
	if repo.called {
		t.Error("Changes ran for a repository that is not opted in")
	}
	if _, err := uc.Execute(t.Context(), RunGatesInput{Config: ConfigRequired}); !errors.Is(err, ErrConfigRequired) {
		t.Fatalf("err = %v, want ErrConfigRequired", err)
	}
	if repo.called {
		t.Error("Changes ran for a repository that is not opted in")
	}
}

// AC-4: scope refuses a marked file even when the config excludes it.
func TestCheckScopeRefusesHiddenFilesTheConfigExcludes(t *testing.T) {
	cfg, err := domain.NewConfig(domain.ConfigInput{Version: ptr(1), Languages: []string{"go"}, Exclude: []string{"secret/**"}})
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	repo := &hiddenRepo{hidden: []domain.HiddenFile{{Path: "secret/.env", Mark: domain.HiddenSkipWorktree}}}
	uc := NewCheckScope(NewLoadConfig(fakeSource{cfg: cfg}, repo), repo)

	_, err = uc.Execute(t.Context(), ScopeInput{Base: "main", Allow: []string{"**"}})
	if !errors.Is(err, ErrHiddenFile) || !strings.Contains(err.Error(), "secret/.env") {
		t.Fatalf("err = %v; want ErrHiddenFile naming the excluded file", err)
	}
}

// SR-7: a repository that is not opted in is never refused for marks:
// scope asks for its config first and never reaches Changes.
func TestCheckScopeNeverRefusesARepositoryThatIsNotOptedIn(t *testing.T) {
	repo := &hiddenRepo{hidden: []domain.HiddenFile{{Path: "main.go", Mark: domain.HiddenAssumeUnchanged}}}
	uc := NewCheckScope(NewLoadConfig(fakeSource{err: port.ErrConfigNotFound}, repo), repo)

	if _, err := uc.Execute(t.Context(), ScopeInput{Allow: []string{"**"}}); !errors.Is(err, ErrConfigRequired) {
		t.Fatalf("err = %v, want ErrConfigRequired", err)
	}
	if repo.called {
		t.Error("Changes ran for a repository that is not opted in")
	}
}

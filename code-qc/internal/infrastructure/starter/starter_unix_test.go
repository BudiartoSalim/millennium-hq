//go:build unix

package starter

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"millennium-code-qc/internal/domain"
)

// A program and the child it started both die at the deadline: Run
// returns within the deadline and the wait delay, and no process of the
// group is left (SR-22c).
func TestDeadlineKillsTheWholeGroup(t *testing.T) {
	cmd := Command(t.Context(), "/bin/sh", "-c", "sleep 600 & exec sleep 600")
	cmd.Limit = shortLimit
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	start := time.Now()
	err := cmd.Run()
	if cmd.Process != nil {
		defer func() {
			if t.Failed() {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
		}()
	}
	if !errors.As(err, new(*TimeoutError)) {
		t.Fatalf("Run = %v, want a timeout", err)
	}
	if elapsed := time.Since(start); elapsed > shortLimit+WaitDelay {
		t.Fatalf("Run took %s, more than the deadline and the wait delay", elapsed)
	}
	assertGroupGone(t, cmd.Process.Pid)
}

// A program that exits leaves nothing of its group running: the child it
// left behind has no part in its answer.
func TestExitKillsWhatTheProgramLeftBehind(t *testing.T) {
	cmd := Command(t.Context(), "/bin/sh", "-c", "sleep 600 & exit 0")
	if err := cmd.Run(); err != nil {
		t.Fatalf("Run = %v", err)
	}
	assertGroupGone(t, cmd.Process.Pid)
}

// assertGroupGone fails the test unless the process group pgid is empty
// within a few seconds, the time its killed members take to be reaped.
func assertGroupGone(t *testing.T, pgid int) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if err := syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	t.Fatalf("process group %d is still there", pgid)
}

// A program a signal ended gave no answer, whatever its status says
// (SR-22b): it is no *exec.ExitError a caller could read.
func TestSignalIsNoExitStatus(t *testing.T) {
	err := Command(t.Context(), "/bin/sh", "-c", "kill -9 $$").Run()
	var signalled *SignalError
	if !errors.As(err, &signalled) || !strings.Contains(err.Error(), "signal: killed") {
		t.Fatalf("Run = %v, want ended by a signal", err)
	}
	if errors.As(err, new(*exec.ExitError)) {
		t.Fatal("a signal's end carries an exit status")
	}
}

// A timeout names a named pipe at .git/HEAD, where git waits, when the
// caller names that file among the program's inputs, as git's caller does
// (SR-22g).
func TestTimeoutNamesANamedPipeAtHEAD(t *testing.T) {
	root := t.TempDir()
	head := filepath.Join(root, ".git", "HEAD")
	if err := os.Mkdir(filepath.Dir(head), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(head, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := Command(t.Context(), "/bin/sh", "-c", "sleep 600")
	cmd.Limit = shortLimit
	cmd.Inputs = Inputs{Root: root, Paths: []string{".git/HEAD"}}
	err := cmd.Run()
	if want := domain.QuoteUntrusted(head, 200) + " is a named pipe"; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Run = %v, want it to say %s", err, want)
	}
}

// A program that is no git, such as bash -n, run in a repository: its
// timeout names a named pipe among its arguments, and not one among git's
// files, which it does not read (MR-3).
func TestTimeoutNamesOnlyWhatTheProgramReads(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, fifo := range []string{".git/HEAD", ".gitignore", "a.sh"} {
		if err := syscall.Mkfifo(filepath.Join(root, fifo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := Command(t.Context(), "/bin/sh", "-c", "sleep 600", filepath.Join(root, "a.sh"))
	cmd.Dir = root
	cmd.Limit = shortLimit
	cmd.Inputs = Inputs{Root: root}
	err := cmd.Run()
	var timeout *TimeoutError
	if !errors.As(err, &timeout) || !equalSpecials(timeout.Special, []domain.SpecialFile{{Path: filepath.Join(root, "a.sh"), Kind: domain.SpecialNamedPipe}}) {
		t.Fatalf("Run = %v, want a timeout naming %s alone", err, filepath.Join(root, "a.sh"))
	}
}

// What KillAll killed names the special files where each program reads,
// as its timeout would, so that a watchdog's answer names them (SR-22a,
// SR-22g).
func TestKillAllNamesWhereEachProgramReads(t *testing.T) {
	withFreshRegistry(t)
	root := t.TempDir()
	pipe := filepath.Join(root, "a.txt")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := Command(t.Context(), "/bin/sh", "-c", "sleep 600")
	cmd.Inputs = Inputs{Root: root, Paths: []string{"a.txt"}}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	killed := KillAll()
	_ = cmd.Wait()
	if len(killed) != 1 || !equalSpecials(killed[0].Special, []domain.SpecialFile{{Path: pipe, Kind: domain.SpecialNamedPipe}}) {
		t.Fatalf("KillAll killed %+v, want the program with %s", killed, pipe)
	}
}

// The probe finds named pipes among the files given, absolute or relative
// to the root, each once, with Lstat alone: it neither waits on a pipe nor
// follows a link to one. It looks at nothing it was not given: git's
// files, and the ignore files on the way to a path, are for git's caller
// to name (MR-3).
func TestSpecialFiles(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{".git/info", "a/b", "c"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fifos := []string{".git/HEAD", ".git/config", ".git/info/exclude", ".gitignore", "a/.gitattributes", "a/b/x.go", "c/.gitignore", "c/y.go", "d.go"}
	for _, fifo := range fifos {
		if err := syscall.Mkfifo(filepath.Join(root, fifo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "d.go"), filepath.Join(root, "a", "link.go")); err != nil {
		t.Fatal(err)
	}
	given := []string{filepath.Join(root, "a", "b", "x.go"), "c", "c/y.go", "a/link.go", filepath.Join(root, "c", "y.go")}
	got := SpecialFiles(Inputs{Root: root, Paths: given})
	want := []domain.SpecialFile{
		{Path: filepath.Join(root, "a", "b", "x.go"), Kind: domain.SpecialNamedPipe},
		{Path: filepath.Join(root, "c", "y.go"), Kind: domain.SpecialNamedPipe},
	}
	if !equalSpecials(got, want) {
		t.Fatalf("SpecialFiles =\n%v\nwant\n%v", got, want)
	}
	if got := SpecialFiles(Inputs{Root: root}); len(got) != 0 {
		t.Fatalf("given only a root, the probe found %v", got)
	}
}

// A socket given to a program is found too.
func TestSpecialFilesFindsASocket(t *testing.T) {
	root := t.TempDir()
	socket, err := net.Listen("unix", filepath.Join(root, "s"))
	if errors.Is(err, syscall.EPERM) {
		t.Skip("this sandbox allows no Unix socket:", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	want := []domain.SpecialFile{{Path: filepath.Join(root, "s"), Kind: domain.SpecialSocket}}
	if got := SpecialFiles(Inputs{Paths: []string{filepath.Join(root, "s")}}); !equalSpecials(got, want) {
		t.Fatalf("SpecialFiles = %v, want %v", got, want)
	}
}

func equalSpecials(a, b []domain.SpecialFile) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The probe looks through the trees a program loads whole, breadth first,
// for special files among their entries, the folders below them included,
// but those the tools skip, and never through a link to a folder; it
// looks at a bounded number of entries (SR-22g).
func TestSpecialFilesLooksThroughTrees(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	for _, dir := range []string{"m/pkg/deep", "m/.hidden", "m/_skip", "m/testdata", "m/node_modules"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fifos := []string{"m/b.go", "m/pkg/deep/c.go", "m/.hidden/x", "m/_skip/x", "m/testdata/x", "m/node_modules/x"}
	for _, fifo := range fifos {
		if err := syscall.Mkfifo(filepath.Join(root, fifo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(outside, "o.go"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "m", "link")); err != nil {
		t.Fatal(err)
	}
	want := []domain.SpecialFile{{Path: filepath.Join(root, "m", "b.go"), Kind: domain.SpecialNamedPipe},
		{Path: filepath.Join(root, "m", "pkg", "deep", "c.go"), Kind: domain.SpecialNamedPipe}}
	if got := SpecialFiles(Inputs{Root: root, Trees: []string{"m"}}); !equalSpecials(got, want) {
		t.Fatalf("SpecialFiles = %v\nwant %v", got, want)
	}
	if got := treeSpecials(root, []string{"m"}, SkipUnloaded, 0); len(got) != 0 {
		t.Fatalf("with no looks left the probe found %v", got)
	}
}

// CR-3: a probe under git's rule passes over `.git` alone: the folders the
// go command and tsc skip, which git walks, are looked through, and a
// `.git` is not.
func TestSpecialFilesUnderGitsRuleSkipsOnlyGit(t *testing.T) {
	root := t.TempDir()
	var want []domain.SpecialFile
	for _, dir := range []string{"testdata", ".github", "_tools", "node_modules", ".git"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		fifo := filepath.Join(root, dir, "x")
		if err := syscall.Mkfifo(fifo, 0o644); err != nil {
			t.Fatal(err)
		}
		if dir != ".git" {
			want = append(want, domain.SpecialFile{Path: fifo, Kind: domain.SpecialNamedPipe})
		}
	}
	got := SpecialFiles(Inputs{Root: root, Trees: []string{"."}, Skip: SkipGitDir})
	slices.SortFunc(got, func(a, b domain.SpecialFile) int { return strings.Compare(a.Path, b.Path) })
	slices.SortFunc(want, func(a, b domain.SpecialFile) int { return strings.Compare(a.Path, b.Path) })
	if !equalSpecials(got, want) {
		t.Fatalf("SpecialFiles = %v\nwant %v", got, want)
	}
}

// sortedSpecials is files sorted by path, to compare where a listing's
// order does not matter.
func sortedSpecials(files []domain.SpecialFile) []domain.SpecialFile {
	sorted := slices.Clone(files)
	slices.SortFunc(sorted, func(a, b domain.SpecialFile) int { return strings.Compare(a.Path, b.Path) })
	return sorted
}

// pipeInEach makes each of folders in root, with a named pipe x in it.
func pipeInEach(t *testing.T, root string, folders []string) {
	t.Helper()
	for _, dir := range folders {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(filepath.Join(root, dir, "x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// CR-3 (round 5): the rules of the tools that load whole packages or
// projects each pass over the folders that tool does not load, and only
// those: tsc and mypy load folders starting with "_", and testdata, which
// the go command skips (git's rule has its own test above).
func TestEachToolsRuleSkipsOnlyWhatItDoesNotLoad(t *testing.T) {
	folders := []string{"src", "_internal", "testdata", ".hidden", "node_modules", "bower_components", "__pycache__", "site-packages"}
	tests := []struct {
		name   string
		rule   TreeSkip
		looked []string
	}{
		{"go", SkipUnloaded, []string{"src", "bower_components", "site-packages"}},
		{"tsc", SkipTypeScript, []string{"src", "_internal", "testdata", "__pycache__", "site-packages"}},
		{"mypy", SkipMypy, []string{"src", "_internal", "testdata", "bower_components"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			pipeInEach(t, root, folders)
			var want []domain.SpecialFile
			for _, dir := range tt.looked {
				want = append(want, domain.SpecialFile{Path: filepath.Join(root, dir, "x"), Kind: domain.SpecialNamedPipe})
			}
			got := SpecialFiles(Inputs{Root: root, Trees: []string{"."}, Skip: tt.rule})
			if !equalSpecials(sortedSpecials(got), sortedSpecials(want)) {
				t.Fatalf("SpecialFiles = %v\nwant %v", got, want)
			}
		})
	}
}

// CR-1 (round 5): under git's rule a node_modules folder, which git
// mostly ignores and which may hold more entries than the probe looks at,
// is looked into only after every other folder, so it cannot use up the
// looks before a named pipe deeper in the folders git walks.
func TestABulkNodeModulesCannotHideAPipeFromGitsProbe(t *testing.T) {
	root := t.TempDir()
	for i := range 80 {
		dir := filepath.Join(root, "node_modules", fmt.Sprintf("p%02d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for j := range 60 {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%02d.js", j)), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	deep := filepath.Join(root, "src", "a", "b")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(deep, ".gitignore")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatal(err)
	}
	want := []domain.SpecialFile{{Path: pipe, Kind: domain.SpecialNamedPipe}}
	if got := SpecialFiles(Inputs{Root: root, Trees: []string{"."}, Skip: SkipGitDir}); !equalSpecials(got, want) {
		t.Fatalf("SpecialFiles = %v\nwant %v", got, want)
	}
}

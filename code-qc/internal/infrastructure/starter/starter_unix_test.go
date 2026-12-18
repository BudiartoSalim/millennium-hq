//go:build unix

package starter

import (
	"bytes"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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

// A timeout names a named pipe at .git/HEAD, where git waits (SR-22g).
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
	cmd.Inputs = Inputs{Root: root}
	err := cmd.Run()
	if want := domain.QuoteUntrusted(head, 200) + " is a named pipe"; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Run = %v, want it to say %s", err, want)
	}
}

// What KillAll killed names the special files where each program reads,
// as its timeout would, so that a watchdog's answer names them (SR-22a,
// SR-22g).
func TestKillAllNamesWhereEachProgramReads(t *testing.T) {
	withFreshRegistry(t)
	root := t.TempDir()
	pipe := filepath.Join(root, ".gitignore")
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

// The probe finds named pipes and sockets among git's files, the files
// given, and the ignore files on their way, with Lstat alone: it neither
// waits on a pipe nor follows a link to one.
func TestSpecialFiles(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{".git/info", "a/b", "c"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, fifo := range []string{".git/info/exclude", "a/.gitattributes", "a/b/x.go", "c/.gitignore", "d.go"} {
		if err := syscall.Mkfifo(filepath.Join(root, fifo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "d.go"), filepath.Join(root, "a", ".gitignore")); err != nil {
		t.Fatal(err)
	}
	got := SpecialFiles(Inputs{Root: root, Paths: []string{filepath.Join(root, "a", "b", "x.go"), "c"}})
	want := []domain.SpecialFile{
		{Path: filepath.Join(root, ".git", "info", "exclude"), Kind: domain.SpecialNamedPipe},
		{Path: filepath.Join(root, "a", "b", "x.go"), Kind: domain.SpecialNamedPipe},
		{Path: filepath.Join(root, "a", ".gitattributes"), Kind: domain.SpecialNamedPipe},
		{Path: filepath.Join(root, "c", ".gitignore"), Kind: domain.SpecialNamedPipe},
	}
	if !equalSpecials(got, want) {
		t.Fatalf("SpecialFiles =\n%v\nwant\n%v", got, want)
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
	if got := treeSpecials(root, []string{"m"}, 0); len(got) != 0 {
		t.Fatalf("with no looks left the probe found %v", got)
	}
}

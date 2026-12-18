package starter

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// On Linux a program dies with the engine: an engine that is killed
// leaves none running (SR-22c's parent-death signal).
func TestProgramDiesWithTheEngine(t *testing.T) {
	pids := filepath.Join(t.TempDir(), "pid")
	engine := exec.Command(os.Args[0])
	engine.Env = append(os.Environ(), childMode+"=orphan", pidFile+"="+pids)
	if out, err := engine.CombinedOutput(); err != nil {
		t.Fatalf("the engine standing in failed: %v %s", err, out)
	}
	data, err := os.ReadFile(pids)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("the program %d outlived the engine that started it", pid)
}

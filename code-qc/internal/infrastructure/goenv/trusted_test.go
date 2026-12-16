package goenv

import (
	"path/filepath"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// A go planted in the repository and first on PATH does not answer for the
// go command, nor for either go env when GOFLAGS is set: the next go does
// (AC-7).
func TestGoSettingsNeverRunsAPlantedGo(t *testing.T) {
	root := t.TempDir()
	planted := toolpathtest.Plant(t, filepath.Join(root, ".venv", "bin"), "go")
	t.Setenv("GOENV", "off")
	t.Setenv("GOFLAGS", "-trimpath")
	settings, err := New(root, toolpathtest.Trusted(root)).GoSettings(t.Context())
	if err != nil || settings.Caches.Build == "" {
		t.Errorf("GoSettings = %+v, %v; want the next go's answer", settings, err)
	}
	planted.AssertNotRun(t)
}

// With only a planted go, go env does not run, and the error says where
// that go is (AC-8).
func TestGoSettingsExplainsTheOnlyGoItMayNotRun(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, ".venv", "bin")
	planted := toolpathtest.Plant(t, bin, "go")
	t.Setenv("PATH", bin)
	_, err := New(root, toolpathtest.Trusted(root)).GoSettings(t.Context())
	if err == nil || !strings.Contains(err.Error(), planted.Path()) || !strings.Contains(err.Error(), "install go outside the repository") {
		t.Errorf("err = %v; want it to say where the planted go is", err)
	}
	planted.AssertNotRun(t)
}

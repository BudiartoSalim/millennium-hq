package statestore

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"millennium-code-qc/internal/domain"
)

// withUserCacheDir points os.UserCacheDir at a test-owned directory, on
// every OS, or leaves it with nothing to go on when available is false;
// it sends the temporary directory to a test-owned one too, and returns
// both: the user cache directory ("" when none) and the temporary one.
func withUserCacheDir(t *testing.T, available bool) (cache, tmp string) {
	t.Helper()
	tmp = t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, tmp)
	}
	home := ""
	if available {
		home = t.TempDir()
	}
	for _, name := range []string{"XDG_CACHE_HOME", "HOME", "LocalAppData", "home"} {
		t.Setenv(name, home)
	}
	if !available {
		return "", tmp
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return cache, tmp
}

// The state folder, the measurement records and the report bases take the
// most private place there is, in one order: MILLENNIUM_STATE_DIR for the
// state alone, then the plugin's data directory, then the user cache
// directory, then the temporary directory, whose state and measurements
// folders are the fallbacks the stores check before they trust them.
func TestPrivateLocations(t *testing.T) {
	tests := []struct {
		name              string
		stateDir, data    string
		cacheAvailable    bool
		state             func(cache, tmp string) string
		place             domain.StateFolderPlace
		measurements      func(cache, tmp string) string
		measurementsPlace domain.StateFolderPlace
		reportBases       func(cache, tmp string) []string
	}{
		{"every place", "/state", "/data", true,
			func(string, string) string { return "/state" }, domain.StateFolderChosen,
			func(string, string) string { return filepath.Join("/data", "measurements") }, domain.StateFolderChosen,
			func(cache, tmp string) []string {
				return []string{filepath.Join("/data", "runs"), filepath.Join(cache, "millennium", "runs"), tmp}
			}},
		{"the plugin's data directory", "", "/data", true,
			func(string, string) string { return filepath.Join("/data", "state") }, domain.StateFolderChosen,
			func(string, string) string { return filepath.Join("/data", "measurements") }, domain.StateFolderChosen,
			func(cache, tmp string) []string {
				return []string{filepath.Join("/data", "runs"), filepath.Join(cache, "millennium", "runs"), tmp}
			}},
		{"the user cache directory", "", "", true,
			func(cache, _ string) string { return filepath.Join(cache, "millennium", "state") }, domain.StateFolderChosen,
			func(cache, _ string) string { return filepath.Join(cache, "millennium", "measurements") }, domain.StateFolderChosen,
			func(cache, tmp string) []string { return []string{filepath.Join(cache, "millennium", "runs"), tmp} }},
		{"the plugin's data directory, no user cache directory", "", "/data", false,
			func(string, string) string { return filepath.Join("/data", "state") }, domain.StateFolderChosen,
			func(string, string) string { return filepath.Join("/data", "measurements") }, domain.StateFolderChosen,
			func(_, tmp string) []string { return []string{filepath.Join("/data", "runs"), tmp} }},
		{"MILLENNIUM_STATE_DIR alone", "/state", "", false,
			func(string, string) string { return "/state" }, domain.StateFolderChosen,
			func(_, tmp string) string { return filepath.Join(tmp, "millennium-measurements") }, domain.StateFolderSharedTemp,
			func(_, tmp string) []string { return []string{tmp} }},
		{"none", "", "", false,
			func(_, tmp string) string { return filepath.Join(tmp, "millennium-state") }, domain.StateFolderSharedTemp,
			func(_, tmp string) string { return filepath.Join(tmp, "millennium-measurements") }, domain.StateFolderSharedTemp,
			func(_, tmp string) []string { return []string{tmp} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MILLENNIUM_STATE_DIR", tt.stateDir)
			t.Setenv("CLAUDE_PLUGIN_DATA", tt.data)
			cache, tmp := withUserCacheDir(t, tt.cacheAvailable)
			got := PrivateLocations()
			if want := tt.state(cache, tmp); got.State != want || got.Place != tt.place {
				t.Errorf("state folder = %q, %s; want %q, %s", got.State, got.Place, want, tt.place)
			}
			if want := tt.measurements(cache, tmp); got.Measurements != want || got.MeasurementsPlace != tt.measurementsPlace {
				t.Errorf("measurements folder = %q, %s; want %q, %s", got.Measurements, got.MeasurementsPlace, want, tt.measurementsPlace)
			}
			if want := tt.reportBases(cache, tmp); !slices.Equal(got.ReportBases, want) {
				t.Errorf("report bases = %q, want %q", got.ReportBases, want)
			}
		})
	}
}

package statestore

import (
	"os"
	"path/filepath"

	"millennium-code-qc/internal/domain"
)

// Locations are where the engine keeps the files agents must not write:
// the hooks' state folder, the measurement records and the bases of each
// test run's reports. All take the most private place available, in one
// order: the plugin's data directory (CLAUDE_PLUGIN_DATA), which Claude
// Code gives its hooks and sandboxed agents cannot write, then the user
// cache directory, which a sandbox makes read-only too, then the temporary
// directory, which agents share. domain.UntrustedStateFolder names the
// same order.
type Locations struct {
	// State is the state folder: MILLENNIUM_STATE_DIR when set, else
	// "state" in the first private base, else the fallback in the
	// temporary directory.
	State string
	// Place says whether State is the fallback, which the store checks
	// before it trusts it (domain.StateFolderSharedTemp).
	Place domain.StateFolderPlace
	// Measurements is where the engine appends its measurement records:
	// "measurements" in the first private base, else the fallback in the
	// temporary directory, which the store checks before it trusts it.
	// MILLENNIUM_STATE_DIR does not move it: it names the state folder
	// alone.
	Measurements string
	// MeasurementsPlace says whether Measurements is the fallback, which is
	// checked before it is used (domain.StateFolderSharedTemp).
	MeasurementsPlace domain.StateFolderPlace
	// ReportBases are where test reports go, most private first, the
	// temporary directory last; the runner takes the first it can create a
	// directory in.
	ReportBases []string
}

// PrivateLocations reads the locations from the environment.
func PrivateLocations() Locations {
	bases := privateBases()
	state, place := stateFolder(bases)
	measurements, measurementsPlace := measurementsFolder(bases)
	return Locations{State: state, Place: place, Measurements: measurements, MeasurementsPlace: measurementsPlace, ReportBases: reportBases(bases)}
}

// stateFolder is MILLENNIUM_STATE_DIR when set, else "state" in the first
// of bases, both chosen; else the fallback in the temporary directory.
func stateFolder(bases []string) (string, domain.StateFolderPlace) {
	if dir := os.Getenv("MILLENNIUM_STATE_DIR"); dir != "" {
		return dir, domain.StateFolderChosen
	}
	if len(bases) > 0 {
		return filepath.Join(bases[0], "state"), domain.StateFolderChosen
	}
	return filepath.Join(os.TempDir(), "millennium-state"), domain.StateFolderSharedTemp
}

// measurementsFolder is "measurements" in the first of bases, chosen; else the
// fallback in the temporary directory.
func measurementsFolder(bases []string) (string, domain.StateFolderPlace) {
	if len(bases) > 0 {
		return filepath.Join(bases[0], "measurements"), domain.StateFolderChosen
	}
	return filepath.Join(os.TempDir(), "millennium-measurements"), domain.StateFolderSharedTemp
}

// reportBases is "runs" in each of bases, then the temporary directory.
func reportBases(bases []string) []string {
	var dirs []string
	for _, base := range bases {
		dirs = append(dirs, filepath.Join(base, "runs"))
	}
	return append(dirs, os.TempDir())
}

// privateBases are the directories agents cannot write that exist here,
// most private first: the plugin's data directory, then millennium's in
// the user cache directory.
func privateBases() []string {
	var bases []string
	if dir := os.Getenv("CLAUDE_PLUGIN_DATA"); dir != "" {
		bases = append(bases, dir)
	}
	if dir, err := os.UserCacheDir(); err == nil {
		bases = append(bases, filepath.Join(dir, "millennium"))
	}
	return bases
}

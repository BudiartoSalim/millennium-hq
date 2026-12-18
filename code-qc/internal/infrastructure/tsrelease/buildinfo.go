package tsrelease

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// buildInfoDir is the folder of a private place that holds tsc's build-info
// files, each in a folder of its project's own.
const buildInfoDir = "tsbuildinfo"

// buildInfoName is the file tsc keeps its build information in.
const buildInfoName = "tsbuildinfo"

// projectFolder is the name of a project's build-info folder: the first 16
// bytes of the SHA-256 of the project's folder, in hex.
var projectFolder = regexp.MustCompile(`^[0-9a-f]{32}$`)

// staleAfter is how long a project's build-info folder lasts unchanged.
// Worktrees come and go, so a folder tsc has not written for this long is
// removed when the folder of a project checked for the first time is made.
const staleAfter = 30 * 24 * time.Hour

// BuildInfoFile is the file tsc keeps its build information in for the
// project in project, an absolute folder: in the private place of the copy,
// in a folder of the project's own, readable by its owner only, made when
// it is missing and reused by every run after, so that only tsc writes
// there from then on. Making one removes the folders of other projects
// that tsc has not written for 30 days, so the place holds one folder per
// project checked lately.
func (c *Compiler) BuildInfoFile(project string) (string, error) {
	base := filepath.Join(filepath.Dir(c.dir), buildInfoDir)
	sum := sha256.Sum256([]byte(project))
	dir := filepath.Join(base, hex.EncodeToString(sum[:16]))
	made, err := ensureFolder(base, dir)
	if err == nil && made {
		err = pruneStale(base, time.Now())
	}
	if err != nil {
		return "", fmt.Errorf("keep tsc's build-info file: %w", err)
	}
	return filepath.Join(dir, buildInfoName), nil
}

// ensureFolder makes dir, in base, both readable by their owner only,
// unless dir is a folder already; made reports whether it made dir.
func ensureFolder(base, dir string) (made bool, err error) {
	if err := os.MkdirAll(base, 0o700); err != nil {
		return false, err
	}
	err = os.Mkdir(dir, 0o700)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return false, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%s is not a folder", dir)
	}
	return false, nil
}

// pruneStale removes the project folders in base whose newest entry, the
// folder itself included, is older than staleAfter at now. One that
// another run of the engine removed first is gone, as it should be.
func pruneStale(base string, now time.Time) error {
	entries, err := os.ReadDir(base)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if !e.IsDir() || !projectFolder.MatchString(e.Name()) {
			continue
		}
		dir := filepath.Join(base, e.Name())
		newest, err := lastChange(dir)
		if err == nil && now.Sub(newest) > staleAfter {
			err = os.RemoveAll(dir)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// lastChange is when dir, or an entry in it, last changed.
func lastChange(dir string) (time.Time, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return time.Time{}, err
	}
	newest := info.ModTime()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return time.Time{}, err
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			return time.Time{}, err
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	return newest, nil
}

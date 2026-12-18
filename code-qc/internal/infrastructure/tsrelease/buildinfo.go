package tsrelease

import (
	"fmt"
	"os"
	"path/filepath"
)

// buildInfoDir is the folder of a private place that holds the folders of
// tsc's build-info files, one for each run of tsc.
const buildInfoDir = "tsbuildinfo"

// buildInfoName is the file tsc writes its build information to.
const buildInfoName = "tsbuildinfo"

// BuildInfoFile is a build-info file for one run of tsc, in a new folder of
// its own in the private place of the copy, readable by its owner only, so
// that tsc reads nothing an earlier run left: a check that rested on an
// earlier run's file could miss an error, as one does with
// assumeChangesOnlyAffectDirectDependencies. tsc runs with a build-info
// file all the same, because a composite project refuses to run without
// one, and turning composite off would change what tsc reports. remove
// removes the folder and what tsc wrote in it; call it once tsc is done.
func (c *Compiler) BuildInfoFile() (file string, remove func() error, err error) {
	base := filepath.Join(filepath.Dir(c.dir), buildInfoDir)
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", nil, fmt.Errorf("keep tsc's build-info file: %w", err)
	}
	dir, err := os.MkdirTemp(base, "run-")
	if err != nil {
		return "", nil, fmt.Errorf("keep tsc's build-info file: %w", err)
	}
	remove = func() error {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("remove tsc's build-info file: %w", err)
		}
		return nil
	}
	return filepath.Join(dir, buildInfoName), remove, nil
}

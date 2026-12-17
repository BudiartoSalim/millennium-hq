package tsrelease

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"millennium-code-qc/internal/infrastructure/toolpath"
)

// libDir is the one folder of a copy, as in the package: tsc finds the
// declarations of the standard library beside itself.
const libDir = "lib"

// privatePlaces are the folders a copy, and the scripts node runs (see
// placeScript), may be kept in, most private first: TypeScript in the
// plugin's data directory (CLAUDE_PLUGIN_DATA), which Claude Code gives its
// hooks and sandboxed agents cannot write, then in millennium's user cache
// directory. One that is not absolute, or lies in or is reached through a
// folder agents can write, as tools decides, is left out.
func privatePlaces(tools *toolpath.Tools) []string {
	var places []string
	if dir := os.Getenv("CLAUDE_PLUGIN_DATA"); dir != "" {
		places = append(places, filepath.Join(dir, "typescript"))
	}
	if dir, err := os.UserCacheDir(); err == nil {
		places = append(places, filepath.Join(dir, "millennium", "typescript"))
	}
	return slices.DeleteFunc(places, func(place string) bool {
		return !filepath.IsAbs(place) || tools.Check(place) != nil
	})
}

// checkCopy returns an error unless dir holds exactly release's files: a
// lib folder with each listed file, a regular file of the listed size and
// SHA-256, and nothing else.
func checkCopy(dir string, release Release) error {
	if err := onlyEntries(dir, []string{libDir}); err != nil {
		return err
	}
	lib := filepath.Join(dir, libDir)
	names := make([]string, len(release.Files))
	for i, f := range release.Files {
		names[i] = filepath.Base(f.Name)
	}
	if err := onlyEntries(lib, names); err != nil {
		return err
	}
	for _, f := range release.Files {
		if _, err := readListed(filepath.Join(lib, filepath.Base(f.Name)), f); err != nil {
			return fmt.Errorf("%s in the copy: %w", f.Name, err)
		}
	}
	return nil
}

// onlyEntries returns an error unless dir, a folder and not a link, holds
// exactly the entries names.
func onlyEntries(dir string, names []string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != len(names) {
		return fmt.Errorf("%s holds %d entries, not the %d listed", dir, len(entries), len(names))
	}
	for _, e := range entries {
		if !slices.Contains(names, e.Name()) {
			return fmt.Errorf("%s holds %s, which is not listed", dir, e.Name())
		}
	}
	return nil
}

// buildCopy makes the copy of release in dir from files, the release's
// bytes by name, built in a new folder beside dir and renamed to it. A copy
// already at dir is replaced.
func buildCopy(dir string, release Release, files map[string][]byte) error {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(parent, "."+filepath.Base(dir)+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	if err := writeFiles(staging, release, files); err != nil {
		return err
	}
	return install(staging, dir)
}

// writeFiles writes release's files into dir, a new folder, from files.
func writeFiles(dir string, release Release, files map[string][]byte) error {
	lib := filepath.Join(dir, libDir)
	if err := os.Mkdir(lib, 0o700); err != nil {
		return err
	}
	for _, f := range release.Files {
		data := files[f.Name]
		if int64(len(data)) != f.Size || sha256.Sum256(data) != f.SHA256 {
			return fmt.Errorf("the bytes of %s are not the release's (an engine bug)", f.Name)
		}
		if err := writeNew(filepath.Join(lib, filepath.Base(f.Name)), data); err != nil {
			return err
		}
	}
	return nil
}

// writeNew writes data to path, which must not exist, readable by its
// owner only.
func writeNew(path string, data []byte) error {
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := out.Write(data); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// install renames staging to dir. One already at dir is first moved aside,
// then removed. When another run of the engine installs its copy at the
// same time, either may win; each checks what it then runs.
func install(staging, dir string) error {
	err := os.Rename(staging, dir)
	if err == nil {
		return nil
	}
	if _, statErr := os.Lstat(dir); statErr != nil {
		return err
	}
	aside := staging + "-old"
	if err := os.Rename(dir, aside); err != nil {
		return fmt.Errorf("move the old copy aside: %w", err)
	}
	defer os.RemoveAll(aside)
	if err := os.Rename(staging, dir); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}

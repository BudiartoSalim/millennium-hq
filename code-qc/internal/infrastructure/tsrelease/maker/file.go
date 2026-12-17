package maker

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"millennium-code-qc/internal/infrastructure/tsrelease"
)

// ReadList is the list in path, none when there is no such file.
func ReadList(path string) ([]tsrelease.Release, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return tsrelease.ParseList(data)
}

// WriteList replaces the list in path with releases, never leaving it half
// written.
func WriteList(path string, releases []tsrelease.Release) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".typescript-releases-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(tsrelease.FormatList(releases)); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

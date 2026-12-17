package tsrelease

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"millennium-code-qc/internal/infrastructure/toolpath"
)

// runner comes after the guard on node's command line and runs a script
// from the file the engine wrote it to, after checking its bytes: the
// analyzer is too long for a Windows command line (see scripts/run.js).
//
//go:embed scripts/run.js
var runner string

// scriptsDir is the folder of a private place that holds the scripts node
// runs, each named by its SHA-256.
const scriptsDir = "scripts"

// scriptFile is a script where node reads it: the file, the script's size
// and SHA-256 (as a File named as the file is, which readListed checks),
// and the fresh temporary folder the file is in, "" for one kept in a
// private place.
type scriptFile struct {
	path      string
	listed    File
	temporary string
}

// placeScript puts script where node may read it: in the first private
// place where its file holds it, or can be made to, else in a fresh
// temporary folder, which node removes once it has read the script.
func placeScript(tools *toolpath.Tools, script []byte) (scriptFile, error) {
	sum := sha256.Sum256(script)
	listed := File{Name: hex.EncodeToString(sum[:]) + ".js", Size: int64(len(script)), SHA256: sum}
	var problems []string
	for _, place := range privatePlaces(tools) {
		path := filepath.Join(place, scriptsDir, listed.Name)
		err := keepScript(path, listed, script)
		if err == nil {
			return scriptFile{path: path, listed: listed}, nil
		}
		problems = append(problems, err.Error())
	}
	dir, err := temporaryScript(tools, listed, script)
	if err != nil {
		problems = append(problems, err.Error())
		return scriptFile{}, fmt.Errorf("the engine could not keep its script for node: %s", strings.Join(problems, "; "))
	}
	return scriptFile{path: filepath.Join(dir, listed.Name), listed: listed, temporary: dir}, nil
}

// keepScript makes the file at path hold script, listed: one that is
// missing or holds anything else is written anew. What is written is not
// read again here: node checks the bytes it reads.
func keepScript(path string, listed File, script []byte) error {
	if _, err := readListed(path, listed); err == nil {
		return nil
	}
	return replaceFile(path, script)
}

// replaceFile writes data to a new file beside path, readable by its owner
// only, and renames it to path, so that no node reads half a script. When
// another run of the engine writes the same file at the same time, either
// may win; both write the same bytes.
func replaceFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	out, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-")
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	err = errors.Join(err, out.Close())
	if err == nil {
		err = os.Rename(out.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(out.Name()))
	}
	return nil
}

// temporaryScript writes script into a fresh temporary folder, readable by
// its owner only, and returns the folder.
func temporaryScript(tools *toolpath.Tools, listed File, script []byte) (string, error) {
	if err := tools.Check(os.TempDir()); err != nil {
		return "", fmt.Errorf("the temporary directory: %w", err)
	}
	dir, err := os.MkdirTemp("", "millennium-script-")
	if err != nil {
		return "", err
	}
	if err := writeNew(filepath.Join(dir, listed.Name), script); err != nil {
		return "", errors.Join(err, os.RemoveAll(dir))
	}
	return dir, nil
}

// args are the runner's arguments, which come first after --.
func (f scriptFile) args() []string {
	return []string{f.path, hex.EncodeToString(f.listed.SHA256[:]), f.temporary}
}

// remove removes the temporary folder of a script that node will not run.
func (f scriptFile) remove() error {
	if f.temporary == "" {
		return nil
	}
	return os.RemoveAll(f.temporary)
}

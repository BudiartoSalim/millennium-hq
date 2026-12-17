package tsrelease

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"millennium-code-qc/internal/infrastructure/strictfile"
)

// maxManifest bounds package.json, which is read for its version only.
const maxManifest = 1 << 20

// maxShown is how much of a claimed version a message shows.
const maxShown = 40

// pkg is a project's node_modules/typescript, as found by name: path is
// absolute, display the path relative to the repository's root.
type pkg struct {
	path, display string
}

// fix is what every finding about a package says to do.
const fix = "install the project's dependencies (npm ci)"

// locate finds node_modules/typescript in the folders from dir up to root,
// by name, where its package.json exists. A node_modules inside the
// repository that links elsewhere (pnpm's layout) counts, since where it
// stands is judged before any link is followed. It never looks above the
// repository, where anyone could have put a typescript.
func locate(root, dir string) (pkg, error) {
	var searched []string
	for current := dir; ; current = filepath.Dir(current) {
		rel, err := filepath.Rel(root, current)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			break
		}
		candidate := filepath.Join(current, "node_modules", "typescript")
		searched = append(searched, strconv.Quote(candidate))
		if _, err := os.Lstat(filepath.Join(candidate, "package.json")); err == nil {
			display, _ := filepath.Rel(root, candidate)
			return pkg{path: candidate, display: filepath.ToSlash(display)}, nil
		}
		if rel == "." {
			break
		}
	}
	return pkg{}, fmt.Errorf("it is in none of %s, and millennium looks for it only inside the repository; %s", strings.Join(searched, ", "), fix)
}

// version reads the version package.json claims, as data: no code of the
// package runs to find it.
func (p pkg) version() (string, error) {
	data, err := strictfile.ReadRegular(filepath.Join(p.path, "package.json"), maxManifest)
	if err != nil {
		return "", fmt.Errorf("%s/package.json cannot be read: %v; %s", p.display, err, fix)
	}
	var manifest struct {
		Version json.RawMessage `json:"version"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", fmt.Errorf("%s/package.json is not JSON: %v; %s", p.display, err, fix)
	}
	var version string
	if !bytes.HasPrefix(manifest.Version, []byte(`"`)) || json.Unmarshal(manifest.Version, &version) != nil {
		return "", fmt.Errorf("%s/package.json states no version as text; %s", p.display, fix)
	}
	return version, nil
}

// laterMajor is a version of TypeScript 7 or later, whose compiler API is
// not the classic one.
var laterMajor = regexp.MustCompile(`^0*([7-9]|[1-9][0-9]+)\.`)

// release is the listed release p claims to be. A version that is not
// listed, TypeScript 7 among them, is an error that says so.
func (p pkg) release(version string) (Release, error) {
	release, ok, err := Lookup(version)
	if err != nil || ok {
		return release, err
	}
	if laterMajor.MatchString(version) {
		return Release{}, fmt.Errorf("typescript %s in %s has no classic compiler API (TypeScript 7 replaced it); millennium's TypeScript checks need TypeScript 6 or older",
			shown(version), p.display)
	}
	newest, err := Newest()
	if err != nil {
		return Release{}, err
	}
	return Release{}, fmt.Errorf("%s claims TypeScript %s, which is not a release millennium runs: it runs only the stable releases from 4.0 to %s, as published, "+
		"never a pre-release, a patched compiler or a release newer than the engine; install a listed release (%s)", p.display, shown(version), newest, fix)
}

// read reads the files release lists from p, each opened without following
// a link or waiting on a pipe, refused unless its size is the listed one,
// and hashed. It returns their bytes, by name, which are the release's.
func (p pkg) read(release Release) (map[string][]byte, error) {
	files := make(map[string][]byte, len(release.Files))
	for _, f := range release.Files {
		data, err := readListed(filepath.Join(p.path, filepath.FromSlash(f.Name)), f)
		if err != nil {
			return nil, fmt.Errorf("%s claims TypeScript %s, but its %s is not that release's: %v; reinstall the package (%s)",
				p.display, shown(release.Version), f.Name, err, fix)
		}
		files[f.Name] = data
	}
	return files, nil
}

// readListed reads the file at path, which must be f: a regular file, not a
// link, of f's size and SHA-256.
func readListed(path string, f File) ([]byte, error) {
	data, err := strictfile.ReadRegular(path, f.Size)
	var refused *strictfile.RefusedError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errors.New("it is missing")
	case errors.As(err, &refused) && strings.HasPrefix(refused.Problem, "is larger"):
		return nil, errors.New("its size differs")
	case errors.As(err, &refused):
		if kind, ok := strings.CutPrefix(refused.Problem, "must be a regular file, found "); ok {
			return nil, fmt.Errorf("it is %s, not a regular file", kind)
		}
		return nil, errors.New("it " + refused.Problem)
	case err != nil:
		return nil, err
	case int64(len(data)) != f.Size:
		return nil, errors.New("its size differs")
	}
	if sha256.Sum256(data) != f.SHA256 {
		return nil, errors.New("its content differs")
	}
	return data, nil
}

// shown is a claimed version as a message shows it: quoted, with every
// byte that is not printable ASCII escaped, and shortened.
func shown(version string) string {
	if utf8.RuneCountInString(version) <= maxShown {
		return strconv.QuoteToASCII(version)
	}
	cut := []rune(version)[:maxShown]
	return strconv.QuoteToASCII(string(cut)) + "..."
}

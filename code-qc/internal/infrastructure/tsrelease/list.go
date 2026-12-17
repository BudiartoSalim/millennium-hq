package tsrelease

import (
	"bytes"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// releasesJSON is the list of genuine releases, made from the npm registry
// by scripts/typescript-releases.sh (see docs/releasing.md).
//
//go:embed releases.json
var releasesJSON []byte

// File is one file of a release that the engine reads or runs: its path in
// the package, slash-separated, its size and its SHA-256.
type File struct {
	Name   string
	Size   int64
	SHA256 [32]byte
}

// Release is a genuine TypeScript release: its version and the files of it
// the engine reads or runs, sorted by name.
type Release struct {
	Version string
	Files   []File
}

// The files a release lists: the compiler API, tsc, the compiler tsc.js
// loads where it ships one, and the declarations of the standard library.
const (
	apiFile     = "lib/typescript.js"
	tscFile     = "lib/tsc.js"
	realTscFile = "lib/_tsc.js"
)

// Listed reports whether a file of a package, by its slash-separated path,
// is one a release lists: lib/typescript.js, lib/tsc.js, lib/_tsc.js and
// the lib/lib*.d.ts declarations.
func Listed(name string) bool {
	switch name {
	case apiFile, tscFile, realTscFile:
		return true
	}
	dir, base := path.Split(name)
	return dir == "lib/" && strings.HasPrefix(base, "lib") && strings.HasSuffix(base, ".d.ts")
}

// stableVersion is a release version the list may hold: three numbers
// without leading zeros, no pre-release or build part.
var stableVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// StableVersion reports whether version is a stable release's version and
// returns its numbers.
func StableVersion(version string) (major, minor, patch int, ok bool) {
	m := stableVersion.FindStringSubmatch(version)
	if m == nil {
		return 0, 0, 0, false
	}
	numbers := make([]int, 3)
	for i, s := range m[1:] {
		n, err := strconv.Atoi(s)
		if err != nil {
			return 0, 0, 0, false
		}
		numbers[i] = n
	}
	return numbers[0], numbers[1], numbers[2], true
}

// CompareVersions orders two stable versions by their numbers.
func CompareVersions(a, b string) int {
	aMajor, aMinor, aPatch, _ := StableVersion(a)
	bMajor, bMinor, bPatch, _ := StableVersion(b)
	if c := aMajor - bMajor; c != 0 {
		return c
	}
	if c := aMinor - bMinor; c != 0 {
		return c
	}
	return aPatch - bPatch
}

// listDTO is the list's format: a JSON object whose releases are sorted by
// version, each file an array of its name, size and SHA-256 in hex.
type listDTO struct {
	Releases []releaseDTO `json:"releases"`
}

type releaseDTO struct {
	Version string            `json:"version"`
	Files   []json.RawMessage `json:"files"`
}

// ParseList reads a list. Anything but a well-formed one is an error: a
// version that is not stable or comes twice or out of order, a file that is
// not one a release lists, a missing compiler or declaration, a size or
// hash that cannot be one.
func ParseList(data []byte) ([]Release, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var list listDTO
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("parse the list of TypeScript releases: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse the list of TypeScript releases: data after the object")
	}
	releases := make([]Release, 0, len(list.Releases))
	for i, dto := range list.Releases {
		release, err := dto.toRelease()
		if err != nil {
			return nil, fmt.Errorf("the list of TypeScript releases, release %d: %w", i, err)
		}
		if i > 0 && CompareVersions(releases[i-1].Version, release.Version) >= 0 {
			return nil, fmt.Errorf("the list of TypeScript releases: %s comes after %s", release.Version, releases[i-1].Version)
		}
		releases = append(releases, release)
	}
	return releases, nil
}

func (dto releaseDTO) toRelease() (Release, error) {
	if _, _, _, ok := StableVersion(dto.Version); !ok {
		return Release{}, fmt.Errorf("%q is not a stable version", dto.Version)
	}
	release := Release{Version: dto.Version}
	for _, raw := range dto.Files {
		file, err := parseFile(raw)
		if err != nil {
			return Release{}, fmt.Errorf("%s: %w", dto.Version, err)
		}
		if n := len(release.Files); n > 0 && release.Files[n-1].Name >= file.Name {
			return Release{}, fmt.Errorf("%s: %s comes after %s", dto.Version, file.Name, release.Files[n-1].Name)
		}
		release.Files = append(release.Files, file)
	}
	return release, release.complete()
}

func parseFile(raw json.RawMessage) (File, error) {
	var fields []json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 3 {
		return File{}, fmt.Errorf("a file is not [name, size, sha256]: %s", raw)
	}
	var file File
	var sum string
	if json.Unmarshal(fields[0], &file.Name) != nil || json.Unmarshal(fields[1], &file.Size) != nil || json.Unmarshal(fields[2], &sum) != nil {
		return File{}, fmt.Errorf("a file is not [name, size, sha256]: %s", raw)
	}
	if !Listed(file.Name) {
		return File{}, fmt.Errorf("%q is not a file a release lists", file.Name)
	}
	if file.Size <= 0 {
		return File{}, fmt.Errorf("%s has size %d", file.Name, file.Size)
	}
	decoded, err := hex.DecodeString(sum)
	if err != nil || len(decoded) != len(file.SHA256) || strings.ToLower(sum) != sum {
		return File{}, fmt.Errorf("%s has a SHA-256 that is not 64 lower-case hex digits: %q", file.Name, sum)
	}
	copy(file.SHA256[:], decoded)
	return file, nil
}

// complete returns an error unless the release lists the compiler API, tsc
// and at least one declaration file.
func (r Release) complete() error {
	for _, want := range []string{apiFile, tscFile, "lib/lib.d.ts"} {
		if _, ok := r.file(want); !ok {
			return fmt.Errorf("%s lists no %s", r.Version, want)
		}
	}
	return nil
}

func (r Release) file(name string) (File, bool) {
	i, ok := slices.BinarySearchFunc(r.Files, name, func(f File, name string) int { return strings.Compare(f.Name, name) })
	if !ok {
		return File{}, false
	}
	return r.Files[i], true
}

// FormatList writes releases in the list's format, one file to a line.
func FormatList(releases []Release) []byte {
	var b bytes.Buffer
	b.WriteString("{\"releases\": [")
	for i, r := range releases {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "\n  {\"version\": %q, \"files\": [", r.Version)
		for j, f := range r.Files {
			if j > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "\n    [%q, %d, %q]", f.Name, f.Size, hex.EncodeToString(f.SHA256[:]))
		}
		b.WriteString("\n  ]}")
	}
	b.WriteString("\n]}\n")
	return b.Bytes()
}

// embedded parses the embedded list once, when it is first needed: most
// runs of the engine check no TypeScript.
var embedded = sync.OnceValues(func() ([]Release, error) {
	releases, err := ParseList(releasesJSON)
	if err == nil && len(releases) == 0 {
		err = errors.New("the list of TypeScript releases is empty")
	}
	return releases, err
})

// Lookup is the listed release of version.
func Lookup(version string) (Release, bool, error) {
	releases, err := embedded()
	if err != nil {
		return Release{}, false, fmt.Errorf("the engine's list of TypeScript releases (an engine bug): %w", err)
	}
	if _, _, _, stable := StableVersion(version); !stable {
		return Release{}, false, nil
	}
	i, ok := slices.BinarySearchFunc(releases, version, func(r Release, v string) int { return CompareVersions(r.Version, v) })
	if !ok {
		return Release{}, false, nil
	}
	return releases[i], true, nil
}

// Newest is the version of the newest listed release.
func Newest() (string, error) {
	releases, err := embedded()
	if err != nil {
		return "", fmt.Errorf("the engine's list of TypeScript releases (an engine bug): %w", err)
	}
	return releases[len(releases)-1].Version, nil
}

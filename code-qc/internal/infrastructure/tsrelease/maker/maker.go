// Package maker makes the engine's list of genuine TypeScript releases (see
// tsrelease) from the npm registry. Each stable release from 4.0 to 6.x is
// taken only once its registry signature, made with one of npm's pinned
// keys, and its archive's integrity hash check out; the archive is read in
// memory and nothing in it runs. scripts/typescript-releases.sh runs it.
package maker

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"millennium-code-qc/internal/infrastructure/tsrelease"
)

// The releases the list holds: every stable one from 4.0 on whose compiler
// API the analyzer can use, which TypeScript 7 replaced.
const (
	firstMajor = 4
	lastMajor  = 6
	// pkg is the package's name, which its signatures cover.
	pkg = "typescript"
)

// Limits on what the registry may send.
const (
	maxPackument = 128 << 20
	maxTarball   = 64 << 20
)

// Source fetches a URL, bounded by limit bytes.
type Source interface {
	Get(ctx context.Context, url string, limit int64) ([]byte, error)
}

// Maker makes the list from a registry.
type Maker struct {
	source   Source
	registry string
	keys     []Key
}

// New returns a maker that fetches from the registry at base, such as
// https://registry.npmjs.org, through source, and trusts keys.
func New(source Source, base string, keys []Key) *Maker {
	return &Maker{source: source, registry: strings.TrimSuffix(base, "/"), keys: keys}
}

// packument is the part of the registry's document of the package the
// maker reads.
type packument struct {
	Versions map[string]struct {
		Dist struct {
			Integrity  string      `json:"integrity"`
			Tarball    string      `json:"tarball"`
			Signatures []signature `json:"signatures"`
		} `json:"dist"`
	} `json:"versions"`
	Time map[string]string `json:"time"`
}

// Make fetches and checks every release the list holds, oldest first. Any
// release that does not check out fails it: the list is never partial.
// progress is told of each release as it is checked.
func (m *Maker) Make(ctx context.Context, progress func(version string)) ([]tsrelease.Release, error) {
	data, err := m.source.Get(ctx, m.registry+"/"+pkg, maxPackument)
	if err != nil {
		return nil, fmt.Errorf("fetch the registry's document of %s: %w", pkg, err)
	}
	var doc packument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse the registry's document of %s: %w", pkg, err)
	}
	var releases []tsrelease.Release
	for _, version := range selected(doc) {
		progress(version)
		release, err := m.release(ctx, doc, version)
		if err != nil {
			return nil, err
		}
		releases = append(releases, release)
	}
	if len(releases) == 0 {
		return nil, fmt.Errorf("the registry lists no stable release of %s from %d to %d", pkg, firstMajor, lastMajor)
	}
	// The engine reads the list as ParseList does; a list it would refuse
	// is not written.
	return tsrelease.ParseList(tsrelease.FormatList(releases))
}

// selected are the versions the list holds, oldest first.
func selected(doc packument) []string {
	var versions []string
	for version := range doc.Versions {
		if major, _, _, ok := tsrelease.StableVersion(version); ok && major >= firstMajor && major <= lastMajor {
			versions = append(versions, version)
		}
	}
	slices.SortFunc(versions, tsrelease.CompareVersions)
	return versions
}

// release checks one release's signatures, fetches its archive from the
// registry, checks its integrity and reads its listed files.
func (m *Maker) release(ctx context.Context, doc packument, version string) (tsrelease.Release, error) {
	dist := doc.Versions[version].Dist
	published, err := time.Parse(time.RFC3339, doc.Time[version])
	if err != nil {
		return tsrelease.Release{}, fmt.Errorf("%s@%s has no publish time the registry states: %w", pkg, version, err)
	}
	if err := verifySignatures(m.keys, pkg, version, dist.Integrity, published, dist.Signatures); err != nil {
		return tsrelease.Release{}, err
	}
	want := fmt.Sprintf("%s/%s/-/%s-%s.tgz", m.registry, pkg, pkg, version)
	if dist.Tarball != want {
		return tsrelease.Release{}, fmt.Errorf("%s@%s: the archive is at %q, not at the registry's %q", pkg, version, dist.Tarball, want)
	}
	tarball, err := m.source.Get(ctx, want, maxTarball)
	if err != nil {
		return tsrelease.Release{}, fmt.Errorf("fetch %s@%s: %w", pkg, version, err)
	}
	if err := checkIntegrity(dist.Integrity, tarball); err != nil {
		return tsrelease.Release{}, fmt.Errorf("%s@%s: %w", pkg, version, err)
	}
	release, err := listedFiles(version, tarball)
	if err != nil {
		return tsrelease.Release{}, fmt.Errorf("%s@%s: %w", pkg, version, err)
	}
	return release, nil
}

// Unchanged returns an error when a release of previous, the list as it
// was, is not the same in next: a published release never changes, so a
// difference means the registry, or a key, cannot be trusted.
func Unchanged(previous, next []tsrelease.Release) error {
	for _, old := range previous {
		i := slices.IndexFunc(next, func(r tsrelease.Release) bool { return r.Version == old.Version })
		if i < 0 {
			return fmt.Errorf("%s@%s is in the list but no longer on the registry", pkg, old.Version)
		}
		if !slices.Equal(old.Files, next[i].Files) {
			return fmt.Errorf("the files of %s@%s differ from the list's: a published release never changes", pkg, old.Version)
		}
	}
	return nil
}

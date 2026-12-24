package tsrelease

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// AC-3: the embedded list holds every stable release from 4.0 to 6.0, as
// the registry listed them on 2026-12-14 (E-3): 37 of 4.x, 24 of 5.x and 2
// of 6.x, the first 4.0.2 and the last 6.0.3. lib/_tsc.js ships from 5.7.
func TestEmbeddedListHoldsEveryStableReleaseFrom4To6(t *testing.T) {
	releases, err := embedded()
	if err != nil {
		t.Fatal(err)
	}
	perMajor := map[string]int{}
	var withRealTsc []string
	for _, r := range releases {
		perMajor[r.Version[:1]]++
		if _, ok := r.file(realTscFile); ok {
			withRealTsc = append(withRealTsc, r.Version)
		}
	}
	if perMajor["4"] != 37 || perMajor["5"] != 24 || perMajor["6"] != 2 || len(releases) != 63 {
		t.Fatalf("releases per major = %v, %d in all", perMajor, len(releases))
	}
	if releases[0].Version != "4.0.2" {
		t.Fatalf("the oldest listed is %s", releases[0].Version)
	}
	if newest, err := Newest(); err != nil || newest != "6.0.3" {
		t.Fatalf("Newest = %s, %v", newest, err)
	}
	if want := []string{"5.7.2", "5.7.3", "5.8.2", "5.8.3", "5.9.2", "5.9.3", "6.0.2", "6.0.3"}; !slices.Equal(withRealTsc, want) {
		t.Fatalf("releases with lib/_tsc.js = %q", withRealTsc)
	}
}

// The list's entries for the releases the tests have are those releases'
// files, hashed here from the packages npm installed.
func TestEmbeddedListMatchesInstalledReleases(t *testing.T) {
	checked := 0
	for _, variable := range []string{"MILLENNIUM_TYPESCRIPT", "MILLENNIUM_TYPESCRIPT_OLDEST"} {
		base := os.Getenv(variable)
		if base == "" {
			continue
		}
		dir := filepath.Join(base, "node_modules", "typescript")
		p := pkg{path: dir, display: "fixture"}
		version, err := p.version()
		if err != nil {
			t.Fatal(err)
		}
		release, ok, err := Lookup(version)
		if err != nil || !ok {
			t.Fatalf("%s holds %s, which is not listed: %v", variable, version, err)
		}
		for _, f := range release.Files {
			data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Name)))
			if err != nil || int64(len(data)) != f.Size || sha256.Sum256(data) != f.SHA256 {
				t.Errorf("%s %s: the list's entry is not the installed file (%v)", version, f.Name, err)
			}
		}
		assertListsEveryLibFile(t, dir, release)
		checked++
	}
	if checked == 0 {
		t.Skip("MILLENNIUM_TYPESCRIPT is not set; see AGENTS.md for the vetted TypeScript test fixture")
	}
}

// assertListsEveryLibFile fails unless release lists every lib/lib*.d.ts of
// the package in dir.
func assertListsEveryLibFile(t *testing.T, dir string, release Release) {
	t.Helper()
	declarations, err := filepath.Glob(filepath.Join(dir, "lib", "lib*.d.ts"))
	if err != nil || len(declarations) == 0 {
		t.Fatalf("no declarations in %s: %v", dir, err)
	}
	for _, d := range declarations {
		if _, ok := release.file("lib/" + filepath.Base(d)); !ok {
			t.Errorf("%s does not list lib/%s", release.Version, filepath.Base(d))
		}
	}
}

func TestLookup(t *testing.T) {
	for _, tt := range []struct {
		version string
		listed  bool
	}{
		{"4.0.2", true}, {"5.4.5", true}, {"6.0.3", true},
		{"4.0.1", false}, {"5.2.1", false}, {"6.0.99", false}, {"6.1.0", false}, {"7.0.2", false}, {"3.9.10", false},
		{"6.0.3-patched", false}, {"6.0.3+build", false}, {"06.0.3", false}, {"v6.0.3", false}, {"", false},
	} {
		release, ok, err := Lookup(tt.version)
		if err != nil || ok != tt.listed || ok && release.Version != tt.version {
			t.Errorf("Lookup(%q) = %s, %v, %v; want listed %v", tt.version, release.Version, ok, err, tt.listed)
		}
	}
}

func TestListed(t *testing.T) {
	for name, want := range map[string]bool{
		"lib/typescript.js": true, "lib/tsc.js": true, "lib/_tsc.js": true, "lib/lib.d.ts": true, "lib/lib.es2015.core.d.ts": true,
		"lib/typescript.d.ts": false, "lib/tsserver.js": false, "bin/tsc": false, "package.json": false,
		"lib/de/lib.d.ts": false, "lib/lib.d.ts.map": false, "typescript.js": false,
	} {
		if Listed(name) != want {
			t.Errorf("Listed(%q) = %v", name, !want)
		}
	}
}

const (
	hashA = "2dc8c927c9c162a773c6bb3cdc4f3286c23f10eedc67414028f9cb5951610f60"
	files = `["lib/lib.d.ts", 1, "` + hashA + `"], ["lib/tsc.js", 1, "` + hashA + `"], ["lib/typescript.js", 1, "` + hashA + `"]`
)

// A list the engine embeds is read strictly: anything malformed fails it.
func TestParseListRefusesAMalformedList(t *testing.T) {
	release := func(version, files string) string { return `{"version": "` + version + `", "files": [` + files + `]}` }
	for name, list := range map[string]string{
		"not JSON":          `releases`,
		"unknown field":     `{"releases": [], "other": 1}`,
		"trailing data":     `{"releases": []} {}`,
		"unstable version":  `{"releases": [` + release("6.0.3-rc", files) + `]}`,
		"out of order":      `{"releases": [` + release("6.0.3", files) + `, ` + release("6.0.2", files) + `]}`,
		"a version twice":   `{"releases": [` + release("6.0.3", files) + `, ` + release("6.0.3", files) + `]}`,
		"unlisted file":     `{"releases": [` + release("6.0.3", files+`, ["package.json", 1, "`+hashA+`"]`) + `]}`,
		"files unsorted":    `{"releases": [` + release("6.0.3", `["lib/tsc.js", 1, "`+hashA+`"], ["lib/lib.d.ts", 1, "`+hashA+`"], ["lib/typescript.js", 1, "`+hashA+`"]`) + `]}`,
		"a file twice":      `{"releases": [` + release("6.0.3", files+`, ["lib/typescript.js", 1, "`+hashA+`"]`) + `]}`,
		"no compiler":       `{"releases": [` + release("6.0.3", `["lib/lib.d.ts", 1, "`+hashA+`"], ["lib/typescript.js", 1, "`+hashA+`"]`) + `]}`,
		"size zero":         `{"releases": [` + release("6.0.3", `["lib/lib.d.ts", 0, "`+hashA+`"], ["lib/tsc.js", 1, "`+hashA+`"], ["lib/typescript.js", 1, "`+hashA+`"]`) + `]}`,
		"short hash":        `{"releases": [` + release("6.0.3", `["lib/lib.d.ts", 1, "2dc8"], ["lib/tsc.js", 1, "`+hashA+`"], ["lib/typescript.js", 1, "`+hashA+`"]`) + `]}`,
		"upper-case hash":   `{"releases": [` + release("6.0.3", `["lib/lib.d.ts", 1, "`+strings.ToUpper(hashA)+`"], ["lib/tsc.js", 1, "`+hashA+`"], ["lib/typescript.js", 1, "`+hashA+`"]`) + `]}`,
		"not a triple":      `{"releases": [` + release("6.0.3", `["lib/lib.d.ts", 1]`) + `]}`,
		"a size as text":    `{"releases": [` + release("6.0.3", `["lib/lib.d.ts", "1", "`+hashA+`"]`) + `]}`,
		"a file not array":  `{"releases": [` + release("6.0.3", `{"name": "lib/lib.d.ts"}`) + `]}`,
		"a version as text": `{"releases": [{"version": 6, "files": []}]}`,
	} {
		if _, err := ParseList([]byte(list)); err == nil {
			t.Errorf("%s: the list was accepted", name)
		}
	}
	if releases, err := ParseList([]byte(`{"releases": [` + release("4.0.2", files) + `, ` + release("4.10.0", files) + `]}`)); err != nil || len(releases) != 2 {
		t.Fatalf("a well-formed list: %v, %v", releases, err)
	}
}

// FormatList writes what ParseList reads back the same.
func TestFormatListRoundTrips(t *testing.T) {
	releases, err := embedded()
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParseList(FormatList(releases))
	if err != nil || len(again) != len(releases) {
		t.Fatalf("ParseList(FormatList) = %d releases, %v", len(again), err)
	}
	for i := range releases {
		if again[i].Version != releases[i].Version || !slices.Equal(again[i].Files, releases[i].Files) {
			t.Fatalf("release %s changed", releases[i].Version)
		}
	}
	if string(FormatList(releases)) != string(releasesJSON) {
		t.Fatal("the embedded list is not as FormatList writes it")
	}
}

func TestCompareVersions(t *testing.T) {
	ordered := []string{"4.0.2", "4.0.10", "4.1.0", "4.10.0", "5.0.0", "10.0.0"}
	for i := 1; i < len(ordered); i++ {
		if CompareVersions(ordered[i-1], ordered[i]) >= 0 || CompareVersions(ordered[i], ordered[i-1]) <= 0 {
			t.Errorf("%s and %s are out of order", ordered[i-1], ordered[i])
		}
	}
	if CompareVersions("5.1.2", "5.1.2") != 0 {
		t.Error("a version differs from itself")
	}
}

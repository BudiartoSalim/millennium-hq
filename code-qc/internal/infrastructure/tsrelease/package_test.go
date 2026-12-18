package tsrelease

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The package is found by name in the folders from dir up to the root, a
// linked node_modules included, never above the root.
func TestLocate(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	writeTree(t, base, map[string]string{
		"node_modules/typescript/package.json":      "{}",
		"repo/web/src/a.ts":                         "",
		"repo/api/node_modules/typescript/lib/x.js": "",
		"store/typescript/package.json":             "{}",
	})
	if _, err := locate(root, filepath.Join(root, "web", "src")); err == nil || !strings.Contains(err.Error(), strconv.Quote(filepath.Join(root, "node_modules", "typescript"))) ||
		strings.Contains(err.Error(), strconv.Quote(filepath.Join(base, "node_modules", "typescript"))) || !strings.Contains(err.Error(), "npm ci") {
		t.Fatalf("a package above the repository was found, or the error does not say where it looked: %v", err)
	}
	if _, err := locate(root, filepath.Join(root, "api")); err == nil {
		t.Fatal("a folder without package.json counts as the package")
	}
	if err := os.Symlink(filepath.Join(base, "store"), filepath.Join(root, "node_modules")); err != nil {
		t.Fatal(err)
	}
	p, err := locate(root, filepath.Join(root, "web", "src"))
	if err != nil || p.path != filepath.Join(root, "node_modules", "typescript") || p.display != "node_modules/typescript" {
		t.Fatalf("locate = %+v, %v; want the linked node_modules of the root", p, err)
	}
	if _, err := locate(root, base); err == nil {
		t.Fatal("a folder above the repository was searched")
	}
}

// AC-3: the version is read from package.json as data; one that cannot be
// read as text fails, naming the package and the fix.
func TestVersionIsReadAsData(t *testing.T) {
	for content, want := range map[string]string{
		`{"version": "6.0.3", "main": "planted.js"}`: "",
		`not json`:                 "is not JSON",
		`{"name": "typescript"}`:   "states no version",
		`{"version": ["6.0.3"]}`:   "states no version",
		`{"version": null}`:        "states no version",
		`{"version": 6}`:           "states no version",
		`["version", "6.0.3"]`:     "is not JSON",
		`{"version": "6.0.3"} 123`: "is not JSON",
	} {
		_, p := testPackage(t, "x")
		writeTree(t, p.path, map[string]string{"package.json": content})
		version, err := p.version()
		if want == "" {
			if err != nil || version != "6.0.3" {
				t.Errorf("%s: %q, %v", content, version, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "node_modules/typescript/package.json") || !strings.Contains(err.Error(), "npm ci") {
			t.Errorf("%s: err = %v, want %q", content, err, want)
		}
	}
}

// AC-3: a version not on the list blocks, naming the newest listed release;
// TypeScript 7 keeps its own message.
func TestReleaseOfAVersionNotListed(t *testing.T) {
	_, p := testPackage(t, "x")
	if release, err := p.release("5.4.5"); err != nil || release.Version != "5.4.5" {
		t.Fatalf("a listed release: %+v, %v", release.Version, err)
	}
	for _, version := range []string{"6.0.99", "6.0.3-patched", "5.2.1", "3.9.10", "6.0.3+build", "06.0.3"} {
		_, err := p.release(version)
		if err == nil || !strings.Contains(err.Error(), strconv.Quote(version)) || !strings.Contains(err.Error(), "6.0.3,") || !strings.Contains(err.Error(), "npm ci") {
			t.Errorf("%s: err = %v", version, err)
		}
	}
	for _, version := range []string{"7.0.2", "7.1.0-dev.20260708.3", "10.0.0"} {
		if _, err := p.release(version); err == nil || !strings.Contains(err.Error(), "TypeScript 7 replaced it") || !strings.Contains(err.Error(), strconv.Quote(version)) {
			t.Errorf("%s: err = %v", version, err)
		}
	}
}

// AC-1: a claimed version is shown quoted, escaped and shortened to 40
// characters, in the messages of an unlisted release and of a later major.
func TestClaimedVersionIsShownQuoted(t *testing.T) {
	_, p := testPackage(t, "x")
	for version, want := range map[string]string{
		"6.0.3\x1b]52;c;QUFB\x07\n":    `"6.0.3\x1b]52;c;QUFB\a\n"`,
		"6.0.3\u202e":                  `"6.0.3\u202e"`,
		strings.Repeat("A", 500):       `"` + strings.Repeat("A", 40) + `"...`,
		"7." + strings.Repeat("9", 60): `"7.` + strings.Repeat("9", 38) + `"...`,
	} {
		_, err := p.release(version)
		if err == nil || !strings.Contains(err.Error(), " "+want+" ") && !strings.Contains(err.Error(), " "+want+",") {
			t.Errorf("release(%q) = %v; want it to show %s", version, err, want)
		}
	}
}

// SR-4, AC-1: each listed file is read without following a link, refused
// unless its size is the listed one, and hashed. A missing, linked,
// resized or changed file fails, naming the package, the claimed version,
// the file and the fix.
func TestReadRefusesAFileThatIsNotTheReleases(t *testing.T) {
	release := testRelease("6.0.3")
	tests := []struct {
		name, want string
		change     func(t *testing.T, file string)
	}{
		{"missing", "it is missing", func(t *testing.T, file string) { remove(t, file) }},
		{"a link to the same bytes", "it is a symlink, not a regular file", func(t *testing.T, file string) {
			moved := filepath.Join(t.TempDir(), "elsewhere")
			if err := os.Rename(file, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(moved, file); err != nil {
				t.Fatal(err)
			}
		}},
		{"a folder", "it is a directory, not a regular file", func(t *testing.T, file string) {
			remove(t, file)
			if err := os.Mkdir(file, 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{"larger", "its size differs", func(t *testing.T, file string) { appendTo(t, file, "x") }},
		{"smaller", "its size differs", func(t *testing.T, file string) { truncate(t, file, 1) }},
		{"one byte changed", "its content differs", func(t *testing.T, file string) { changeByte(t, file) }},
	}
	for _, tt := range tests {
		for _, name := range []string{"lib/_tsc.js", "lib/lib.es5.d.ts"} {
			_, p := testPackage(t, "6.0.3")
			tt.change(t, filepath.Join(p.path, filepath.FromSlash(name)))
			_, err := p.read(release)
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "node_modules/typescript claims TypeScript \"6.0.3\"") ||
				!strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "npm ci") {
				t.Errorf("%s %s: err = %v, want %q", tt.name, name, err, tt.want)
			}
		}
	}
	_, p := testPackage(t, "6.0.3")
	writeTree(t, p.path, map[string]string{"lib/planted.js": "x", "README.md": "changed", "lib/lib.planted.d.ts": "x"})
	files, err := p.read(release)
	if err != nil || len(files) != len(release.Files) || string(files["lib/_tsc.js"]) != testFiles["lib/_tsc.js"] {
		t.Fatalf("read = %d files, %v; want the listed ones only, other files ignored", len(files), err)
	}
}

func remove(t *testing.T, file string) {
	t.Helper()
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
}

func appendTo(t *testing.T, file, text string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func truncate(t *testing.T, file string, size int64) {
	t.Helper()
	if err := os.Truncate(file, size); err != nil {
		t.Fatal(err)
	}
}

// changeByte changes the first byte of file, keeping its size.
func changeByte(t *testing.T, file string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	data[0] ^= 0x20
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

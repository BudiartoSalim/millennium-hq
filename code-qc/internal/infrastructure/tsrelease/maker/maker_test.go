package maker

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"millennium-code-qc/internal/infrastructure/tsrelease"
)

const registry = "https://registry.example"

// entry is one entry of a test archive.
type entry struct {
	name, content string
	typeflag      byte
}

// genuine are the entries of a test release: the listed files, and others
// the list leaves out.
func genuine(version string) []entry {
	return []entry{
		{name: "package/package.json", content: `{"version":"` + version + `"}`},
		{name: "package/lib/typescript.js", content: "api " + version},
		{name: "package/lib/tsc.js", content: "tsc " + version},
		{name: "package/lib/lib.d.ts", content: "/// lib"},
		{name: "package/lib/lib.es5.d.ts", content: "interface Array<T> {}"},
		{name: "package/lib/typescript.d.ts", content: "declare namespace ts {}"},
		{name: "package/lib/de/diagnosticMessages.generated.json", content: "{}"},
		{name: "package/bin/tsc", content: "#!/usr/bin/env node"},
	}
}

func archive(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zipped := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zipped)
	for _, e := range entries {
		header := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.content)), Typeflag: tar.TypeReg}
		if e.typeflag != 0 {
			header.Typeflag, header.Size, header.Linkname = e.typeflag, 0, e.content
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fakeRegistry serves a packument and archives from memory, signed with a
// key of the test's.
type fakeRegistry struct {
	key       *ecdsa.PrivateKey
	versions  map[string]any
	time      map[string]string
	files     map[string][]byte
	requested []string
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &fakeRegistry{key: key, versions: map[string]any{}, time: map[string]string{}, files: map[string][]byte{}}
}

func (f *fakeRegistry) keys() []Key { return []Key{{ID: "SHA256:test", Public: &f.key.PublicKey}} }

// publish adds a release whose archive is tarball, signed over integrity.
func (f *fakeRegistry) publish(t *testing.T, version string, tarball []byte, integrity string) {
	t.Helper()
	if integrity == "" {
		sum := sha512.Sum512(tarball)
		integrity = "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
	}
	digest := sha256.Sum256([]byte("typescript@" + version + ":" + integrity))
	sig, err := ecdsa.SignASN1(rand.Reader, f.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("%s/typescript/-/typescript-%s.tgz", registry, version)
	f.versions[version] = map[string]any{"dist": map[string]any{
		"integrity":  integrity,
		"tarball":    url,
		"signatures": []map[string]string{{"keyid": "SHA256:test", "sig": base64.StdEncoding.EncodeToString(sig)}},
	}}
	f.time[version] = "2026-01-02T03:04:05.000Z"
	f.files[url] = tarball
}

func (f *fakeRegistry) Get(_ context.Context, url string, _ int64) ([]byte, error) {
	f.requested = append(f.requested, url)
	if url == registry+"/typescript" {
		return json.Marshal(map[string]any{"versions": f.versions, "time": f.time})
	}
	if data, ok := f.files[url]; ok {
		return data, nil
	}
	return nil, errors.New("404 " + url)
}

func (f *fakeRegistry) make(t *testing.T) ([]tsrelease.Release, error) {
	t.Helper()
	return New(f, registry+"/", f.keys()).Make(t.Context(), func(string) {})
}

func names(r tsrelease.Release) []string {
	var out []string
	for _, f := range r.Files {
		out = append(out, f.Name)
	}
	return out
}

// The list holds every stable release from 4 to 6, oldest first, each with
// the files a release lists and their sizes and hashes; no other release's
// archive is fetched.
func TestMakeListsStableReleasesFrom4To6(t *testing.T) {
	f := newFakeRegistry(t)
	for _, version := range []string{"6.0.3", "4.10.0", "4.9.5", "3.9.10", "5.0.0-beta", "7.0.2", "6.1.0-dev.2026"} {
		f.publish(t, version, archive(t, genuine(version)), "")
	}
	releases, err := f.make(t)
	if err != nil {
		t.Fatal(err)
	}
	var versions []string
	for _, r := range releases {
		versions = append(versions, r.Version)
	}
	if !slices.Equal(versions, []string{"4.9.5", "4.10.0", "6.0.3"}) {
		t.Fatalf("versions = %q", versions)
	}
	if got := names(releases[0]); !slices.Equal(got, []string{"lib/lib.d.ts", "lib/lib.es5.d.ts", "lib/tsc.js", "lib/typescript.js"}) {
		t.Fatalf("files = %q", got)
	}
	api := releases[2].Files[3]
	if api.Size != int64(len("api 6.0.3")) || api.SHA256 != sha256.Sum256([]byte("api 6.0.3")) {
		t.Fatalf("lib/typescript.js of 6.0.3 = %+v", api)
	}
	for _, url := range f.requested {
		if strings.Contains(url, "3.9.10") || strings.Contains(url, "7.0.2") || strings.Contains(url, "beta") {
			t.Errorf("fetched %s", url)
		}
	}
}

// SR-10: a release whose archive is not what its signed integrity names,
// whose signature is not valid, or whose archive holds a listed file that is
// not a regular file, once, fails the whole list.
func TestMakeFailsOnAnyReleaseThatDoesNotCheckOut(t *testing.T) {
	tests := []struct {
		name, want string
		publish    func(t *testing.T, f *fakeRegistry)
	}{
		{"wrong hash", "SHA-512", func(t *testing.T, f *fakeRegistry) {
			f.publish(t, "6.0.3", archive(t, genuine("6.0.3")), "sha512-"+base64.StdEncoding.EncodeToString(make([]byte, 64)))
		}},
		{"integrity not SHA-512", "not one SHA-512", func(t *testing.T, f *fakeRegistry) {
			f.publish(t, "6.0.3", archive(t, genuine("6.0.3")), "sha1-AAAA")
		}},
		{"wrong signature", "not valid", func(t *testing.T, f *fakeRegistry) {
			f.publish(t, "6.0.3", archive(t, genuine("6.0.3")), "")
			other := newFakeRegistry(t)
			other.publish(t, "6.0.3", archive(t, genuine("6.0.3")), "")
			f.versions["6.0.3"] = other.versions["6.0.3"]
		}},
		{"archive elsewhere", "not at the registry's", func(t *testing.T, f *fakeRegistry) {
			f.publish(t, "6.0.3", archive(t, genuine("6.0.3")), "")
			f.versions["6.0.3"].(map[string]any)["dist"].(map[string]any)["tarball"] = "https://elsewhere.example/typescript-6.0.3.tgz"
		}},
		{"no publish time", "no publish time", func(t *testing.T, f *fakeRegistry) {
			f.publish(t, "6.0.3", archive(t, genuine("6.0.3")), "")
			delete(f.time, "6.0.3")
		}},
		{"missing archive", "fetch typescript@6.0.3", func(t *testing.T, f *fakeRegistry) {
			f.publish(t, "6.0.3", archive(t, genuine("6.0.3")), "")
			delete(f.files, registry+"/typescript/-/typescript-6.0.3.tgz")
		}},
		{"not gzip", "unzip", func(t *testing.T, f *fakeRegistry) {
			f.publish(t, "6.0.3", []byte("plain"), "")
		}},
		{"a link", "not a regular file", func(t *testing.T, f *fakeRegistry) {
			entries := append(genuine("6.0.3")[:2], entry{name: "package/lib/tsc.js", content: "typescript.js", typeflag: tar.TypeSymlink})
			f.publish(t, "6.0.3", archive(t, entries), "")
		}},
		{"twice", "comes twice", func(t *testing.T, f *fakeRegistry) {
			f.publish(t, "6.0.3", archive(t, append(genuine("6.0.3"), entry{name: "package/lib/tsc.js", content: "planted"})), "")
		}},
		{"no compiler", "lists no lib/tsc.js", func(t *testing.T, f *fakeRegistry) {
			entries := slices.DeleteFunc(genuine("6.0.3"), func(e entry) bool { return e.name == "package/lib/tsc.js" })
			f.publish(t, "6.0.3", archive(t, entries), "")
		}},
	}
	for _, tt := range tests {
		f := newFakeRegistry(t)
		f.publish(t, "5.9.3", archive(t, genuine("5.9.3")), "")
		tt.publish(t, f)
		if _, err := f.make(t); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
	}
}

// A registry with no release from 4 to 6 makes no list.
func TestMakeNeedsAReleaseToList(t *testing.T) {
	f := newFakeRegistry(t)
	f.publish(t, "7.0.2", archive(t, genuine("7.0.2")), "")
	if _, err := f.make(t); err == nil || !strings.Contains(err.Error(), "lists no stable release") {
		t.Fatalf("err = %v", err)
	}
}

// An archive is read in memory, bounded: one that unpacks past the limit
// fails rather than being read whole or cut short.
func TestArchiveUnpackLimit(t *testing.T) {
	r := &limitedReader{r: strings.NewReader("123456"), left: 4}
	if _, err := r.Read(make([]byte, 6)); err == nil || !strings.Contains(err.Error(), "unpacks to more than") {
		t.Fatalf("err = %v", err)
	}
	f := newFakeRegistry(t)
	f.publish(t, "6.0.3", []byte("x"), "")
	if _, err := New(f, registry, f.keys()).Make(t.Context(), func(string) {}); err == nil {
		t.Fatal("an archive that is not one passed")
	}
}

// The registry's document must be JSON, and fetched.
func TestMakeNeedsTheRegistrysDocument(t *testing.T) {
	broken := sourceFunc(func(context.Context, string, int64) ([]byte, error) { return []byte("<html>"), nil })
	if _, err := New(broken, registry, nil).Make(t.Context(), func(string) {}); err == nil || !strings.Contains(err.Error(), "parse") {
		t.Fatalf("err = %v", err)
	}
	down := sourceFunc(func(context.Context, string, int64) ([]byte, error) { return nil, errors.New("down") })
	if _, err := New(down, registry, nil).Make(t.Context(), func(string) {}); err == nil || !strings.Contains(err.Error(), "down") {
		t.Fatalf("err = %v", err)
	}
}

type sourceFunc func(context.Context, string, int64) ([]byte, error)

func (s sourceFunc) Get(ctx context.Context, url string, limit int64) ([]byte, error) {
	return s(ctx, url, limit)
}

// A published release never changes: a list that would change or drop one
// is refused.
func TestUnchanged(t *testing.T) {
	f := newFakeRegistry(t)
	f.publish(t, "6.0.3", archive(t, genuine("6.0.3")), "")
	f.publish(t, "6.0.2", archive(t, genuine("6.0.2")), "")
	before, err := f.make(t)
	if err != nil {
		t.Fatal(err)
	}
	if err := Unchanged(before[:1], before); err != nil {
		t.Errorf("a new release refused: %v", err)
	}
	changed := slices.Clone(before)
	changed[1].Files = slices.Clone(changed[1].Files)
	changed[1].Files[0].Size++
	if err := Unchanged(before, changed); err == nil || !strings.Contains(err.Error(), "never changes") {
		t.Errorf("a changed release: %v", err)
	}
	if err := Unchanged(before, before[:1]); err == nil || !strings.Contains(err.Error(), "no longer") {
		t.Errorf("a dropped release: %v", err)
	}
}

// The list is written whole and read back the same; a missing list is an
// empty one.
func TestWriteAndReadList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "releases.json")
	if releases, err := ReadList(path); err != nil || releases != nil {
		t.Fatalf("a missing list: %v, %v", releases, err)
	}
	f := newFakeRegistry(t)
	f.publish(t, "6.0.3", archive(t, genuine("6.0.3")), "")
	releases, err := f.make(t)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteList(path, releases); err != nil {
		t.Fatal(err)
	}
	read, err := ReadList(path)
	if err != nil || len(read) != 1 || !slices.Equal(read[0].Files, releases[0].Files) {
		t.Fatalf("read back %+v, %v", read, err)
	}
	if err := WriteList(filepath.Join(path, "below-a-file"), releases); err == nil {
		t.Fatal("wrote below a file")
	}
	if _, err := ReadList(t.TempDir()); err == nil {
		t.Fatal("read a folder as a list")
	}
}

// The HTTP source fails on any answer but 200 and on one past the limit.
func TestHTTPSource(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("12345"))
	}))
	t.Cleanup(server.Close)
	source := NewHTTP(time.Minute)
	if body, err := source.Get(t.Context(), server.URL+"/ok", 5); err != nil || string(body) != "12345" {
		t.Errorf("Get = %q, %v", body, err)
	}
	if _, err := source.Get(t.Context(), server.URL+"/ok", 4); err == nil || !strings.Contains(err.Error(), "longer than 4") {
		t.Errorf("past the limit: %v", err)
	}
	if _, err := source.Get(t.Context(), server.URL+"/missing", 5); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("404: %v", err)
	}
	if _, err := source.Get(t.Context(), "http://[::1]:0/", 5); err == nil {
		t.Error("an unreachable server answered")
	}
	if _, err := source.Get(t.Context(), "\x00", 5); err == nil {
		t.Error("a malformed URL was fetched")
	}
}

// A pinned key must be an ECDSA P-256 key.
func TestPinnedKeyMustBeP256(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (pinnedKey{id: "x", public: base64.StdEncoding.EncodeToString(der)}).parse(); err == nil || !strings.Contains(err.Error(), "P-256") {
		t.Fatalf("err = %v", err)
	}
}

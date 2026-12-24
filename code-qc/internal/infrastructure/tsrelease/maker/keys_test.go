package maker

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// fixture is real registry data of two releases: 5.7.3, signed with npm's
// key that expired on 2025-01-29, before it did, and 6.0.3, signed with
// the key that replaced it.
const fixture = "../../../../../scripts/fixtures/typescript-releases/packument.json"

func readFixture(t *testing.T) packument {
	t.Helper()
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	var doc packument
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func pinnedKeys(t *testing.T) []Key {
	t.Helper()
	keys, err := NPMKeys()
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// The pinned keys are npm's two: the first expired on 2025-01-29.
func TestNPMKeys(t *testing.T) {
	keys := pinnedKeys(t)
	if len(keys) != 2 || keys[0].Expires.Format(time.DateOnly) != "2025-01-29" || !keys[1].Expires.IsZero() {
		t.Fatalf("keys = %+v", keys)
	}
	for _, bad := range []pinnedKey{
		{id: "x", public: "not base64!"},
		{id: "x", public: "AAAA"},
		{id: "x", public: npmKeys[0].public, expires: "yesterday"},
	} {
		if _, err := bad.parse(); err == nil {
			t.Errorf("%+v parsed", bad)
		}
	}
}

// SR-10: a release's registry signature is checked with npm's pinned keys.
// Each change to real registry data fails it: a later publish date for a
// release signed with the expired key, another signature, an unknown key,
// none, or another integrity.
func TestVerifySignaturesWithNPMsKeys(t *testing.T) {
	doc, keys := readFixture(t), pinnedKeys(t)
	check := func(version string, change func(integrity *string, published *time.Time, sigs []signature) []signature) error {
		dist := doc.Versions[version].Dist
		published, err := time.Parse(time.RFC3339, doc.Time[version])
		if err != nil {
			t.Fatal(err)
		}
		integrity, sigs := dist.Integrity, append([]signature(nil), dist.Signatures...)
		if change != nil {
			sigs = change(&integrity, &published, sigs)
		}
		return verifySignatures(keys, "typescript", version, integrity, published, sigs)
	}
	for _, version := range []string{"5.7.3", "6.0.3"} {
		if err := check(version, nil); err != nil {
			t.Errorf("%s as the registry signed it: %v", version, err)
		}
	}
	tests := []struct {
		name, version, want string
		change              func(*string, *time.Time, []signature) []signature
	}{
		{"published after the key expired", "5.7.3", "after its signing key", func(_ *string, p *time.Time, s []signature) []signature {
			*p = time.Date(2025, 1, 29, 0, 0, 0, 0, time.UTC)
			return s
		}},
		{"another signature", "6.0.3", "not valid", func(_ *string, _ *time.Time, s []signature) []signature {
			s[0].Sig = doc.Versions["5.7.3"].Dist.Signatures[0].Sig
			return s
		}},
		{"a signature that is not base64", "6.0.3", "not valid", func(_ *string, _ *time.Time, s []signature) []signature {
			s[0].Sig = "%%%"
			return s
		}},
		{"an unknown key", "6.0.3", "not one of npm's pinned keys", func(_ *string, _ *time.Time, s []signature) []signature {
			s[0].KeyID = "SHA256:unknown"
			return s
		}},
		{"a second signature with an unknown key", "6.0.3", "not one of npm's pinned keys", func(_ *string, _ *time.Time, s []signature) []signature {
			return append(s, signature{KeyID: "SHA256:unknown", Sig: s[0].Sig})
		}},
		{"no signature", "6.0.3", "no registry signature", func(*string, *time.Time, []signature) []signature { return nil }},
		{"another integrity", "6.0.3", "not valid", func(i *string, _ *time.Time, s []signature) []signature {
			*i = doc.Versions["5.7.3"].Dist.Integrity
			return s
		}},
	}
	for _, tt := range tests {
		if err := check(tt.version, tt.change); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
	}
}

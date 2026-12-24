package maker

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"time"
)

// Key is a registry signing key: its id, the P-256 public key and when it
// expired, zero for one that has not.
type Key struct {
	ID      string
	Public  *ecdsa.PublicKey
	Expires time.Time
}

// pinnedKey is a key as the registry serves it: base64 of the public key in
// PKIX form, and the expiry in RFC 3339, "" for none.
type pinnedKey struct {
	id, public, expires string
}

// npmKeys are the npm registry's signing keys, as
// https://registry.npmjs.org/-/npm/v1/keys served them on 2026-12-16. They
// are pinned, never fetched: a list that took its keys from the registry
// would trust whatever answered. A new key needs a change here.
var npmKeys = []pinnedKey{
	{
		id:      "SHA256:jl3bwswu80PjjokCgh0o2w5c2U4LhQAE57gj9cz1kzA",
		public:  "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE1Olb3zMAFFxXKHiIkQO5cJ3Yhl5i6UPp+IhuteBJbuHcA5UogKo0EWtlWwW6KSaKoTNEYL7JlCQiVnkhBktUgg==",
		expires: "2025-01-29T00:00:00.000Z",
	},
	{
		id:     "SHA256:DhQ8wR5APBvFHLF/+Tc+AYvPOdTpcIDqOhxsBHRwC7U",
		public: "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEY6Ya7W++7aUPzvMTrezH6Ycx3c+HOKYCcNGybJZSCJq/fd7Qa8uuAKtdIkUQtQiEKERhAmE5lMMJhP8OkDOa2g==",
	},
}

// NPMKeys are the npm registry's pinned signing keys.
func NPMKeys() ([]Key, error) {
	keys := make([]Key, 0, len(npmKeys))
	for _, pinned := range npmKeys {
		key, err := pinned.parse()
		if err != nil {
			return nil, fmt.Errorf("the pinned npm key %s: %w", pinned.id, err)
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func (p pinnedKey) parse() (Key, error) {
	der, err := base64.StdEncoding.DecodeString(p.public)
	if err != nil {
		return Key{}, err
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return Key{}, err
	}
	public, ok := parsed.(*ecdsa.PublicKey)
	if !ok || public.Curve.Params().Name != "P-256" {
		return Key{}, errors.New("not an ECDSA P-256 key")
	}
	key := Key{ID: p.id, Public: public}
	if p.expires != "" {
		if key.Expires, err = time.Parse(time.RFC3339, p.expires); err != nil {
			return Key{}, err
		}
	}
	return key, nil
}

// signature is one of a release's registry signatures.
type signature struct {
	KeyID string `json:"keyid"`
	Sig   string `json:"sig"`
}

// verifySignatures returns an error unless the release has at least one
// signature and each is valid, made with one of keys over
// "<name>@<version>:<integrity>". A key that has expired counts only for a
// release published before it expired.
func verifySignatures(keys []Key, name, version, integrity string, published time.Time, signatures []signature) error {
	if len(signatures) == 0 {
		return fmt.Errorf("%s@%s has no registry signature", name, version)
	}
	digest := sha256.Sum256([]byte(name + "@" + version + ":" + integrity))
	for _, s := range signatures {
		key, err := keyOf(keys, s.KeyID)
		if err != nil {
			return fmt.Errorf("%s@%s: %w", name, version, err)
		}
		if !key.Expires.IsZero() && !published.Before(key.Expires) {
			return fmt.Errorf("%s@%s was published %s, after its signing key %s expired on %s", name, version,
				published.Format(time.RFC3339), key.ID, key.Expires.Format(time.RFC3339))
		}
		sig, err := base64.StdEncoding.DecodeString(s.Sig)
		if err != nil || !ecdsa.VerifyASN1(key.Public, digest[:], sig) {
			return fmt.Errorf("%s@%s: the signature made with %s is not valid", name, version, key.ID)
		}
	}
	return nil
}

func keyOf(keys []Key, id string) (Key, error) {
	for _, key := range keys {
		if key.ID == id {
			return key, nil
		}
	}
	return Key{}, fmt.Errorf("signed with %q, which is not one of npm's pinned keys", id)
}

// Package ids makes unguessable poll ids.
package ids

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// New returns 16 random hex characters.
func New() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

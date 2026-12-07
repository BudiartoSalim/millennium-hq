package ids

import (
	"regexp"
	"testing"
)

func TestNewIsHexAndDiffers(t *testing.T) {
	shape := regexp.MustCompile(`^[0-9a-f]{16}$`)
	seen := map[string]bool{}
	for range 50 {
		id, err := New()
		if err != nil {
			t.Fatal(err)
		}
		if !shape.MatchString(id) || seen[id] {
			t.Fatalf("id %q: bad shape or repeated", id)
		}
		seen[id] = true
	}
}

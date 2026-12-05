package domain

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// fixLine is the line the messages must give, written out here rather than
// taken from the code under test.
const fixLine = `export GOCACHE="$TMPDIR/go-cache" GOMODCACHE="$TMPDIR/go-mod" GOPATH="$TMPDIR/go"`

// The finding names GOCACHE, its location and why, and the line that fixes
// it for the session.
func TestGoCacheUnwritable(t *testing.T) {
	tests := []struct {
		location string
		want     []string
	}{
		{"/home/u/.cache/go-build", []string{"GOCACHE is /home/u/.cache/go-build,", "cannot write there (read-only file system)", fixLine}},
		{`C:\Users\u\AppData\Local\go-build`, []string{`GOCACHE is C:\Users\u\AppData\Local\go-build,`, fixLine}},
		{"", []string{"GOCACHE is not set (go env GOCACHE is empty)", fixLine}},
	}
	for _, tt := range tests {
		got := GoCacheUnwritable(tt.location, errors.New("read-only file system"))
		for _, want := range tt.want {
			if !strings.Contains(got, want) {
				t.Errorf("GoCacheUnwritable(%q) = %q, want it to hold %q", tt.location, got, want)
			}
		}
	}
}

// A failed Go tool's output gets the fix when a line of it names one of the
// caches, each GOPATH entry included, with a reason it cannot be written;
// with no location known, any such line does.
func TestGoCacheHint(t *testing.T) {
	caches := GoCaches{
		Build:   "/home/u/.cache/go-build",
		Modules: "/home/u/go/pkg/mod",
		Path:    strings.Join([]string{"/home/u/go", "/opt/gopath"}, string(filepath.ListSeparator)),
	}
	tests := []struct {
		name   string
		caches GoCaches
		output string
		want   bool
	}{
		{"the module cache, permission denied", caches, "go: writing go.mod cache: mkdir /home/u/go/pkg/mod/cache: permission denied", true},
		{"the second GOPATH entry, a read-only mount", caches, "ok\nmkdir /opt/gopath/bin: read-only file system\n", true},
		{"the build cache, a sandbox policy", caches, "open /home/u/.cache/go-build/00/x: Operation not permitted", true},
		{"Windows", GoCaches{Modules: `C:\Users\u\go\pkg\mod`}, `go: mkdir C:\Users\u\go\pkg\mod\cache: Access is denied.`, true},
		{"location and reason on different lines", caches, "mkdir /home/u/go/pkg/mod/x: exists\nopen /etc/x: permission denied", false},
		{"another directory", caches, "mkdir /srv/cache: permission denied", false},
		{"a cache named without a reason", caches, "/home/u/go/pkg/mod/x.go:3: undefined: y", false},
		{"no output", caches, "", false},
		{"unknown locations, a reason", GoCaches{}, "go: download go1.99.0: mkdir /x/toolchain: read-only file system", true},
		{"unknown locations, no reason", GoCaches{}, "go: unknown flag -x", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hint := tt.caches.GoCacheHint(tt.output)
			if got := hint != ""; got != tt.want {
				t.Fatalf("GoCacheHint(%q) = %q, want a hint: %v", tt.output, hint, tt.want)
			}
			if tt.want && !strings.Contains(hint, fixLine) {
				t.Fatalf("GoCacheHint(%q) = %q, want it to give %q", tt.output, hint, fixLine)
			}
		})
	}
}

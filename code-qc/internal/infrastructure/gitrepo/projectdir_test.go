package gitrepo

import (
	"errors"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeInfo is what a fake stat tells of a path.
type fakeInfo struct{ mode fs.FileMode }

func (f fakeInfo) Name() string       { return "x" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

// hostAbs is p, a path rooted at `/`, made absolute on the OS the tests run
// on: Windows needs a drive as well.
func hostAbs(p string) string {
	if runtime.GOOS == "windows" {
		return `C:` + filepath.FromSlash(p)
	}
	return p
}

// SR-24a: CLAUDE_PROJECT_DIR must be absolute as the OS reads it, have no
// `..` part, and name an existing directory; anything else is refused,
// naming the variable, the value and the fix. Windows' rules are applied
// on any OS: `\x` (rooted without a drive) and `C:x` (a drive without a
// root) are not absolute there.
func TestCheckProjectDir(t *testing.T) {
	stat := func(p string) (fs.FileInfo, error) {
		switch {
		case strings.HasSuffix(p, "pipe"):
			return fakeInfo{fs.ModeNamedPipe}, nil
		case strings.HasSuffix(p, "file"):
			return fakeInfo{0}, nil
		case strings.HasSuffix(p, "missing"):
			return nil, fs.ErrNotExist
		case strings.HasSuffix(p, "locked"):
			return nil, fs.ErrPermission
		}
		return fakeInfo{fs.ModeDir}, nil
	}
	tests := []struct {
		name, value string
		syntax      pathSyntax
		want        string // the folder, when accepted and shown cleaned here
		problem     string // why it is refused, "" when it is not
	}{
		{"an absolute folder", hostAbs("/p/q/"), hostSyntax, hostAbs("/p/q"), ""},
		{"relative", "p/q", hostSyntax, "", "is not an absolute path"},
		{"a .. part", hostAbs("/p/../q"), hostSyntax, "", "has a `..` part"},
		{"a named pipe", hostAbs("/p/pipe"), hostSyntax, "", "not a directory but a named pipe"},
		{"a file", hostAbs("/p/file"), hostSyntax, "", "not a directory but a file"},
		{"missing", hostAbs("/p/missing"), hostSyntax, "", "cannot be looked at"},
		{"a parent that may not be looked into", hostAbs("/p/locked"), hostSyntax, "", "cannot be looked at"},
		{"Windows, a drive", `C:\p`, windowsSyntax, "", ""},
		{"Windows, UNC", `\\server\share\p`, windowsSyntax, "", ""},
		{"Windows, rooted without a drive", `\x`, windowsSyntax, "", "is not an absolute path"},
		{"Windows, a drive without a root", `C:x`, windowsSyntax, "", "is not an absolute path"},
		{"Windows, a .. part", `C:\p\..\q`, windowsSyntax, "", "has a `..` part"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := checkProjectDir(tt.value, tt.syntax, stat)
			if tt.problem == "" && (err != nil || (tt.want != "" && got != tt.want)) {
				t.Fatalf("checkProjectDir(%q) = %q, %v; want %q", tt.value, got, err, tt.want)
			}
			if tt.problem != "" && !refusedFor(err, tt.value, tt.problem) {
				t.Fatalf("checkProjectDir(%q) = %q, %v; want it refused because it %s", tt.value, got, err, tt.problem)
			}
		})
	}
}

// refusedFor reports whether err refuses CLAUDE_PROJECT_DIR's value for
// problem, naming the variable, the value and the fix.
func refusedFor(err error, value, problem string) bool {
	return err != nil && strings.Contains(err.Error(), problem) && strings.Contains(err.Error(), "CLAUDE_PROJECT_DIR is "+quote(value)) &&
		strings.Contains(err.Error(), "start the session again from that folder")
}

// SR-24a: the stat error is shown, and wraps nothing a caller could take
// for a missing repository.
func TestCheckProjectDirSaysWhyItCannotLook(t *testing.T) {
	_, err := checkProjectDir(hostAbs("/p"), hostSyntax, func(string) (fs.FileInfo, error) { return nil, errors.New("input/output error") })
	if err == nil || !strings.Contains(err.Error(), "input/output error") || errors.Is(err, ErrNotRepository) {
		t.Fatalf("err = %v", err)
	}
}

// SR-24, SR-24f: whether the working directory's repository is another
// one, and whether it lies outside the project, is told by identity, never
// by path text: a working directory spelled in another letter case on a
// case-insensitive file system is the project's own (fake identities stand
// in for macOS and Windows), and a folder spelled alike in another place is
// not.
func TestASessionTellsRepositoriesApartByIdentity(t *testing.T) {
	ids := identities(func(p string) (fileID, error) {
		return fileID{volume: 1, index: uint64(len(strings.ToLower(p)))}, nil
	})
	project := anchor{root: "/work/Checkout"}
	tests := []struct {
		name, here string
		own        bool
	}{
		{"the project spelled in another case", "/work/CHECKOUT", false},
		{"the project as named", "/work/Checkout", false},
		{"another repository", "/work/elsewhere/repo", true},
	}
	for _, tt := range tests {
		s := &Session{folders: &agentFolders{ids: ids}, project: []anchor{project}, here: anchor{root: tt.here}}
		if s.OwnRepository() != tt.own || s.Outside() != tt.own {
			t.Errorf("%s: own repository %v, outside %v; want %v", tt.name, s.OwnRepository(), s.Outside(), tt.own)
		}
	}
	none := &Session{folders: &agentFolders{ids: ids, files: newOSFiles()}, project: []anchor{project}, start: "/"}
	if !none.Outside() {
		t.Errorf("a working directory in no repository is not outside the project")
	}
}

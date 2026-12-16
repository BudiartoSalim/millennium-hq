package toolpath

import (
	"slices"
	"testing"
)

// PATH holds the folders kept, whatever it held before. On Windows its name
// is read without regard to case, a folder that holds the separator is
// quoted, and programs are not looked up in the current directory (SR-3).
func TestTrustedEnviron(t *testing.T) {
	tests := []struct {
		name          string
		environ, kept []string
		goos          string
		want          []string
	}{
		{"Linux", []string{"A=1", "PATH=/repo/bin:/usr/bin", "Path=kept"}, []string{"/usr/bin", "/bin"}, "linux",
			[]string{"A=1", "Path=kept", "PATH=/usr/bin:/bin"}},
		{"Windows", []string{`=C:=C:\x`, `Path=C:\repo;C:\git`, "A=1"}, []string{`C:\git`, `C:\a;b`}, "windows",
			[]string{`=C:=C:\x`, "A=1", `PATH=C:\git;"C:\a;b"`, "NoDefaultCurrentDirectoryInExePath=1"}},
	}
	for _, tt := range tests {
		if got := trustedEnviron(tt.environ, tt.kept, tt.goos); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q\nwant %q", tt.name, got, tt.want)
		}
	}
}

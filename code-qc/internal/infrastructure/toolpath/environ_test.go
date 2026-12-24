package toolpath

import (
	"slices"
	"strings"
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

// WithoutVariables drops the variables drop names, reading names as the OS
// does: Linux tells letter case apart, Windows does not, and a Windows name
// may start with `=`. The environment given is left as it was.
func TestWithoutVariables(t *testing.T) {
	dropped := func(name string) bool {
		return name == "PATH" || name == "=C:" || strings.HasPrefix(name, "PYTHON")
	}
	tests := []struct {
		name          string
		environ, want []string
		goos          string
	}{
		{"Linux", []string{"PATH=/x", "Path=kept", "PYTHONPATH=/y", "pythonpath=kept", "=C:=C:\\x", "A=1=2", "B", ""}, []string{"Path=kept", "pythonpath=kept", "=C:=C:\\x", "A=1=2", "B", ""}, "linux"},
		{"Windows", []string{`Path=C:\x`, "PythonPath=y", `=C:=C:\x`, `=D:=D:\x`, "a=1", "=", ""}, []string{`=D:=D:\x`, "a=1", "=", ""}, "windows"},
		{"nothing", nil, nil, "windows"},
	}
	for _, tt := range tests {
		before := slices.Clone(tt.environ)
		if got := WithoutVariables(tt.environ, tt.goos, dropped); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q\nwant %q", tt.name, got, tt.want)
		}
		if !slices.Equal(tt.environ, before) {
			t.Errorf("%s: the environment given became %q", tt.name, tt.environ)
		}
	}
}

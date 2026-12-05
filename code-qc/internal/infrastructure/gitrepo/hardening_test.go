package gitrepo

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The version gates which protections hold, so anything but "git version"
// and two numbers is refused rather than guessed at.
func TestParseGitVersion(t *testing.T) {
	tests := []struct {
		out  string
		want gitVersion
	}{
		{"git version 2.53.0", gitVersion{2, 53}},
		{"git version 2.47.1.windows.2", gitVersion{2, 47}},
		{"git version 2.39.5 (Apple Git-154)", gitVersion{2, 39}},
		{"git version 2.31 (custom)", gitVersion{2, 31}},
		{"git version 3.0", gitVersion{3, 0}},
	}
	for _, tt := range tests {
		if got, err := parseGitVersion(tt.out); err != nil || got != tt.want {
			t.Errorf("parseGitVersion(%q) = %v, %v; want %v", tt.out, got, err, tt.want)
		}
	}
	for _, out := range []string{"", "git version", "git version 2", "version 2.53.0", "git version x.53", "git version 2.x", "git version -1.40", "git version 2.-1", "hub version 2.53.0"} {
		if got, err := parseGitVersion(out); err == nil || !strings.Contains(err.Error(), "cannot read git's version") {
			t.Errorf("parseGitVersion(%q) = %v, %v; want an error", out, got, err)
		}
	}
}

// Below 2.31 git cannot take config from GIT_CONFIG_COUNT, so the filter
// drivers could not be neutralised: it blocks, naming both versions.
func TestCheckGitVersion(t *testing.T) {
	tests := []struct {
		version gitVersion
		ok      bool
	}{
		{gitVersion{1, 99}, false},
		{gitVersion{2, 0}, false},
		{gitVersion{2, 30}, false},
		{gitVersion{2, 31}, true},
		{gitVersion{2, 53}, true},
		{gitVersion{3, 0}, true},
	}
	for _, tt := range tests {
		err := checkGitVersion(tt.version)
		if tt.ok != (err == nil) {
			t.Errorf("checkGitVersion(%v) = %v, want ok: %v", tt.version, err, tt.ok)
		}
		if err != nil && (!strings.Contains(err.Error(), "git "+tt.version.String()+" is too old") || !strings.Contains(err.Error(), "2.31 or later")) {
			t.Errorf("checkGitVersion(%v) = %v; want it to name both versions", tt.version, err)
		}
	}
}

// A git older than 2.45 ignores GIT_NO_LAZY_FETCH, so it blocks a partial
// clone, and only a partial clone.
func TestCheckLazyFetch(t *testing.T) {
	tests := []struct {
		version gitVersion
		partial bool
		ok      bool
	}{
		{gitVersion{2, 31}, false, true},
		{gitVersion{2, 44}, false, true},
		{gitVersion{2, 31}, true, false},
		{gitVersion{2, 44}, true, false},
		{gitVersion{2, 45}, true, true},
		{gitVersion{3, 0}, true, true},
	}
	for _, tt := range tests {
		err := checkLazyFetch(tt.version, tt.partial)
		if tt.ok != (err == nil) {
			t.Errorf("checkLazyFetch(%v, %v) = %v, want ok: %v", tt.version, tt.partial, err, tt.ok)
		}
		if err != nil && !strings.Contains(err.Error(), "partial clone") {
			t.Errorf("checkLazyFetch(%v, %v) = %v; want it to say why", tt.version, tt.partial, err)
		}
	}
}

func TestParseConfigList(t *testing.T) {
	tests := []struct {
		name string
		out  string
		want []configEntry
	}{
		{"nothing", "", nil},
		{"a value", "filter.lfs.clean\ngit-lfs clean -- %f\x00", []configEntry{{"filter.lfs.clean", "git-lfs clean -- %f", true}}},
		{"no value", "filter.x.required\x00", []configEntry{{"filter.x.required", "", false}}},
		{"an empty value", "filter.x.smudge\n\x00", []configEntry{{"filter.x.smudge", "", true}}},
		{"a value with newlines", "filter.x.clean\na\nb\x00remote.o.promisor\ntrue\x00", []configEntry{{"filter.x.clean", "a\nb", true}, {"remote.o.promisor", "true", true}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseConfigList([]byte(tt.out))
			if err != nil || !slices.Equal(got, tt.want) {
				t.Fatalf("parseConfigList(%q) = %+v, %v; want %+v", tt.out, got, err, tt.want)
			}
		})
	}
	if got, err := parseConfigList([]byte("filter.x.clean\ncut")); err == nil || !strings.Contains(err.Error(), "cut its config listing short") {
		t.Fatalf("a listing without its final NUL = %+v, %v; want an error", got, err)
	}
}

// Driver names are split as git splits keys: the section to the first dot,
// the variable after the last, so a name may hold dots, "=", a leading "-"
// or nothing at all.
func TestFilterDrivers(t *testing.T) {
	entries := func(keys ...string) []configEntry {
		var list []configEntry
		for _, k := range keys {
			list = append(list, configEntry{key: k, value: "v", hasValue: true})
		}
		return list
	}
	tests := []struct {
		name string
		keys []string
		want []string
	}{
		{"none", nil, nil},
		{"one driver, several settings", []string{"filter.lfs.clean", "filter.lfs.smudge", "filter.lfs.process", "filter.lfs.required"}, []string{"lfs"}},
		{"names git's -c would misread", []string{"filter.a=b.clean", "filter.-x.process", "filter.A.B.clean", "filter..clean"}, []string{"a=b", "-x", "A.B", ""}},
		{"other keys", []string{"remote.origin.promisor", "extensions.partialclone", "filter.x.clean"}, []string{"x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := filterDrivers(entries(tt.keys...))
			if err != nil || !slices.Equal(got, tt.want) {
				t.Fatalf("filterDrivers(%q) = %q, %v; want %q", tt.keys, got, err, tt.want)
			}
		})
	}
	if got, err := filterDrivers(entries("filter.x.clean", "filter.clean")); err == nil || !strings.Contains(err.Error(), `"filter.clean", which names no filter driver`) {
		t.Fatalf("a key without a driver = %q, %v; want an error naming it", got, err)
	}
}

// More drivers than the engine neutralises block; exactly the cap passes.
func TestFilterDriversAreBounded(t *testing.T) {
	var list []configEntry
	for i := range maxFilterDrivers {
		list = append(list, configEntry{key: fmt.Sprintf("filter.d%d.clean", i)})
	}
	if got, err := filterDrivers(list); err != nil || len(got) != maxFilterDrivers {
		t.Fatalf("%d drivers: %d, %v; want all of them", maxFilterDrivers, len(got), err)
	}
	list = append(list, configEntry{key: "filter.one-more.clean"})
	if _, err := filterDrivers(list); err == nil || !strings.Contains(err.Error(), "more than the 100") {
		t.Fatalf("%d drivers: err = %v, want the cap", len(list), err)
	}
}

// A promisor remote or extensions.partialClone makes a partial clone; only
// a value git reads as false unmarks a remote.
func TestPartialClone(t *testing.T) {
	tests := []struct {
		name    string
		entries []configEntry
		want    bool
	}{
		{"nothing", nil, false},
		{"filters only", []configEntry{{"filter.lfs.clean", "x", true}}, false},
		{"extensions.partialClone", []configEntry{{"extensions.partialclone", "origin", true}}, true},
		{"a promisor remote", []configEntry{{"remote.origin.promisor", "true", true}}, true},
		{"a promisor remote, no value", []configEntry{{"remote.origin.promisor", "", false}}, true},
		{"a promisor remote, yes", []configEntry{{"remote.a.b.promisor", "Yes", true}}, true},
		{"a promisor remote, unreadable", []configEntry{{"remote.origin.promisor", "maybe", true}}, true},
		{"promisor false", []configEntry{{"remote.origin.promisor", "false", true}}, false},
		{"promisor off, 0, no, empty", []configEntry{{"remote.a.promisor", "OFF", true}, {"remote.b.promisor", "0", true}, {"remote.c.promisor", "no", true}, {"remote.d.promisor", "", true}}, false},
		{"one false, one true", []configEntry{{"remote.a.promisor", "false", true}, {"remote.b.promisor", "1", true}}, true},
	}
	for _, tt := range tests {
		if got := partialClone(tt.entries); got != tt.want {
			t.Errorf("%s: partialClone = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Every driver gets an empty clean, smudge and process and required=false,
// numbered after the entries the environment already holds, and the count
// covers them all.
func TestNeutralisingEnv(t *testing.T) {
	got, err := neutralisingEnv("2", []string{"a=b", "-x"})
	want := []string{
		"GIT_CONFIG_KEY_2=filter.a=b.clean", "GIT_CONFIG_VALUE_2=",
		"GIT_CONFIG_KEY_3=filter.a=b.smudge", "GIT_CONFIG_VALUE_3=",
		"GIT_CONFIG_KEY_4=filter.a=b.process", "GIT_CONFIG_VALUE_4=",
		"GIT_CONFIG_KEY_5=filter.a=b.required", "GIT_CONFIG_VALUE_5=false",
		"GIT_CONFIG_KEY_6=filter.-x.clean", "GIT_CONFIG_VALUE_6=",
		"GIT_CONFIG_KEY_7=filter.-x.smudge", "GIT_CONFIG_VALUE_7=",
		"GIT_CONFIG_KEY_8=filter.-x.process", "GIT_CONFIG_VALUE_8=",
		"GIT_CONFIG_KEY_9=filter.-x.required", "GIT_CONFIG_VALUE_9=false",
		"GIT_CONFIG_COUNT=10",
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("neutralisingEnv = %q, %v\nwant %q", got, err, want)
	}
	if got, err := neutralisingEnv("", []string{"x"}); err != nil || got[0] != "GIT_CONFIG_KEY_0=filter.x.clean" || got[len(got)-1] != "GIT_CONFIG_COUNT=4" {
		t.Fatalf("no inherited count: %q, %v; want entries from 0", got, err)
	}
	if got, err := neutralisingEnv("3", nil); err != nil || got != nil {
		t.Fatalf("no drivers: %q, %v; want the environment left alone", got, err)
	}
	for _, bogus := range []string{"x", "-1", " 1", "1.5"} {
		if _, err := neutralisingEnv(bogus, []string{"x"}); err == nil || !strings.Contains(err.Error(), "GIT_CONFIG_COUNT is") {
			t.Errorf("inherited count %q: err = %v, want it refused", bogus, err)
		}
	}
}

// An inherited GIT_CONFIG_COUNT that git reads but the engine cannot count
// from blocks: the engine's entries could not be numbered after it.
func TestChangesBlocksOnAnInheritedCountItCannotRead(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "a\n")
	commitAll(t, dir, "base")
	t.Setenv("GIT_CONFIG_COUNT", " 1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.abbrev")
	t.Setenv("GIT_CONFIG_VALUE_0", "12")
	repo := open(t, dir)
	if _, err := repo.Changes(t.Context(), ""); err == nil || !strings.Contains(err.Error(), `GIT_CONFIG_COUNT is " 1"`) {
		t.Fatalf("Changes: err = %v, want the inherited count refused", err)
	}
}

// Open's rev-parse must give three absolute paths, a line each; a path
// with a newline in it makes more lines and is refused.
func TestPinnedRepository(t *testing.T) {
	abs := func(name string) string { return t.TempDir() + "/" + name }
	gitDir, common, top := abs(".git"), abs("common"), abs("top")
	repo, err := pinnedRepository([]byte(gitDir+"\n"+common+"\n"+top+"\n"), gitVersion{2, 53})
	if err != nil || repo.gitDir != gitDir || repo.commonDir != common || repo.Root() != top || repo.version != (gitVersion{2, 53}) {
		t.Fatalf("pinnedRepository = %+v, %v", repo, err)
	}
	for name, out := range map[string]string{
		"two lines":     gitDir + "\n" + top + "\n",
		"four lines":    gitDir + "\n" + common + "\nnew\nline\n",
		"relative path": ".git\n" + common + "\n" + top + "\n",
		"nothing":       "",
	} {
		if _, err := pinnedRepository([]byte(out), gitVersion{2, 53}); err == nil || !strings.Contains(err.Error(), "an absolute path a line") {
			t.Errorf("%s: err = %v, want the output refused", name, err)
		}
	}
}

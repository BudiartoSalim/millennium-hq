package gitrepo

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"millennium-code-qc/internal/infrastructure/toolpath"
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

// R2-PERF-1: a driver's name goes into four variables of the diffs'
// environment, so one longer than 1 KiB blocks, naming its key without
// printing all of it; exactly 1 KiB passes.
func TestFilterDriverNamesAreBounded(t *testing.T) {
	longest := strings.Repeat("n", 1024)
	if got, err := filterDrivers([]configEntry{{key: "filter." + longest + ".clean"}}); err != nil || !slices.Equal(got, []string{longest}) {
		t.Fatalf("a 1024-byte name: %d drivers, %v; want it", len(got), err)
	}
	for _, size := range []int{1025, 140 << 10} {
		key := "filter." + strings.Repeat("n", size) + ".clean"
		_, err := filterDrivers([]configEntry{{key: "filter.ok.clean"}, {key: key}})
		if err == nil || !strings.Contains(err.Error(), `sets "filter.nnnn`) || !strings.Contains(err.Error(), fmt.Sprintf("name is %d bytes long, more than the 1024", size)) || len(err.Error()) > 400 {
			t.Errorf("a %d-byte name: err = %.300v; want a short message naming the key", size, err)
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

// R2-PERF-1: the overrides of one driver named with L bytes, numbered from
// 0, take 207+4L bytes: KEY_0 to KEY_3 are "GIT_CONFIG_KEY_n=filter." (24)
// and the name and ".clean", ".smudge", ".process" or ".required" (6 to 9),
// VALUE_0 to VALUE_2 "GIT_CONFIG_VALUE_n=" (19) and VALUE_3 that and
// "false". 64 KiB of them pass, a byte more blocks.
func TestNeutralisingEnvIsBounded(t *testing.T) {
	fits := strings.Repeat("n", 16332) // 207 + 4*16332 = 65535
	if got, err := neutralisingEnv("", []string{fits}); err != nil || len(got) != 9 {
		t.Fatalf("65535 bytes of overrides: %d entries, %v; want them", len(got), err)
	}
	tooMany := strings.Repeat("n", 16333) // 65539
	if _, err := neutralisingEnv("", []string{tooMany}); err == nil || !strings.Contains(err.Error(), "the 1 filter drivers git's config defines need 65539 bytes of overrides") || !strings.Contains(err.Error(), "more than the 65536") {
		t.Fatalf("65539 bytes of overrides: err = %.300v; want the cap", err)
	}
	var many []string
	for i := range maxFilterDrivers {
		many = append(many, fmt.Sprintf("%0200d", i))
	}
	if _, err := neutralisingEnv("", many); err == nil || !strings.Contains(err.Error(), "the 100 filter drivers") {
		t.Fatalf("100 drivers of 200 bytes: err = %.300v; want the cap", err)
	}
}

// Open's rev-parse must give three absolute paths, a line each; a path
// with a newline in it makes more lines and is refused. Each is taken in
// the OS's form: git for Windows prints `C:/x/y` (WIN-2).
func TestPinnedRepository(t *testing.T) {
	abs := func(name string) string { return filepath.Join(t.TempDir(), name) }
	gitDir, common, top := abs(".git"), abs("common"), abs("top")
	printed := filepath.ToSlash(gitDir) + "\n" + filepath.ToSlash(common) + "\n" + filepath.ToSlash(top) + "\n"
	repo, err := pinnedRepository([]byte(printed))
	if err != nil || repo.gitDir != gitDir || repo.commonDir != common || repo.top != top {
		t.Fatalf("pinnedRepository(%q) = %+v, %v; want %s, %s and %s", printed, repo, err, gitDir, common, top)
	}
	for name, out := range map[string]string{
		"two lines":     gitDir + "\n" + top + "\n",
		"four lines":    gitDir + "\n" + common + "\nnew\nline\n",
		"relative path": ".git\n" + common + "\n" + top + "\n",
		"nothing":       "",
	} {
		if _, err := pinnedRepository([]byte(out)); err == nil || !strings.Contains(err.Error(), "an absolute path a line") {
			t.Errorf("%s: err = %v, want the output refused", name, err)
		}
	}
}

// SR-30: an old git prints the git and common directories, asked at the
// top level, absolute or relative to it; each relative one is joined to
// it, and every one is taken in the OS's form (WIN-2). A line that is
// empty, or that a git echoes for an option it does not know, is refused.
func TestPinnedFromTop(t *testing.T) {
	top := t.TempDir()
	linked, common := filepath.Join(t.TempDir(), "worktrees", "x"), t.TempDir()
	tests := []struct {
		name, out           string
		wantGit, wantCommon string
	}{
		{"a main checkout", ".git\n.git\n", filepath.Join(top, ".git"), filepath.Join(top, ".git")},
		{"a linked worktree", linked + "\n" + common + "\n", linked, common},
		{"paths as git for Windows prints them", filepath.ToSlash(linked) + "\n" + filepath.ToSlash(common) + "\n", linked, common},
		{"a relative common directory", linked + "\n../shared\n", linked, filepath.Join(filepath.Dir(top), "shared")},
	}
	for _, tt := range tests {
		repo, err := pinnedFromTop(top, []byte(tt.out))
		if err != nil || repo.gitDir != tt.wantGit || repo.commonDir != tt.wantCommon {
			t.Errorf("%s: pinnedFromTop = %+v, %v; want %s and %s", tt.name, repo, err, tt.wantGit, tt.wantCommon)
		}
	}
	for name, out := range map[string]string{
		"an echoed option": ".git\n--git-common-dir\n",
		"one line":         ".git\n",
		"three lines":      ".git\n.git\nmore\n",
		"an empty line":    "\n.git\n",
		"nothing":          "",
	} {
		if _, err := pinnedFromTop(top, []byte(out)); err == nil || !strings.Contains(err.Error(), "not the git directory and common directory a line") {
			t.Errorf("%s: err = %v, want the output refused", name, err)
		}
	}
}

// SR-30 (R2-CR-1): only the two working-tree diffs list the filter
// drivers, so a config or environment they cannot neutralise blocks them,
// naming the reason, and no call that reads objects alone: whether a
// repository is opted in can still be told.
func TestOnlyTheWorkingTreeDiffsListTheFilters(t *testing.T) {
	manyDrivers := ""
	for i := range maxFilterDrivers + 1 {
		manyDrivers += fmt.Sprintf("[filter \"d%d\"]\n\tclean = cat\n", i)
	}
	tests := []struct {
		name, config, count, want string
	}{
		{"a key without a driver", "[filter]\n\tclean = cat\n", "", `"filter.clean", which names no filter driver`},
		{"more drivers than the cap", manyDrivers, "", "defines 101 filter drivers, more than the 100"},
		{"a driver name of 140 KiB", "[filter \"" + strings.Repeat("n", 140<<10) + "\"]\n\tclean = cat\n", "", "name is 143360 bytes long"},
		{"an inherited count the engine cannot number after", "", " 1", `GIT_CONFIG_COUNT is " 1"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := newRepo(t)
			write(t, dir, "a.txt", "a\n")
			commitAll(t, dir, "base")
			appendConfig(t, dir, tt.config)
			if tt.count != "" {
				t.Setenv("GIT_CONFIG_COUNT", tt.count)
				t.Setenv("GIT_CONFIG_KEY_0", "core.abbrev")
				t.Setenv("GIT_CONFIG_VALUE_0", "12")
			}
			assertOnlyTheDiffsBlock(t, open(t, dir), tt.want)
		})
	}
}

// assertOnlyTheDiffsBlock checks that repo reads a.txt, committed as "a\n",
// from its objects, and that both working-tree diffs block with want.
func assertOnlyTheDiffsBlock(t *testing.T, repo *Repository, want string) {
	t.Helper()
	if tracked, err := repo.Tracked(t.Context(), "HEAD", "a.txt"); err != nil || !tracked {
		t.Fatalf("Tracked = %v, %v; want the file found", tracked, err)
	}
	if data, found, err := repo.ReadAt(t.Context(), "HEAD", "a.txt"); err != nil || !found || string(data) != "a\n" {
		t.Fatalf("ReadAt = %q, %v, %v; want the file", data, found, err)
	}
	if _, err := repo.Changes(t.Context(), ""); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Changes: err = %.300v, want %q", err, want)
	}
	if _, err := repo.ChangedLines(t.Context(), "HEAD", "a.txt"); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("ChangedLines: err = %.300v, want %q", err, want)
	}
}

// SR-24 (U-20) and SR-26: every git call, Open's and those pinned after
// it, passes before its subcommand the options that keep the repository's
// config from choosing for it: alias.remote-%.command empty, so an
// [alias "remote-%"] section, which git runs from 2.54, cannot answer the
// "%" helper the transport allowlist names; core.fsmonitor off; and no
// bare repository discovered. It reads the command line, so it fails on
// any git when one of them goes.
func TestEveryCallPassesTheProtectingOptions(t *testing.T) {
	dir := t.TempDir()
	gitDir := filepath.Join(dir, ".git")
	tools := toolpath.New(NewResolver())
	calls := map[string]gitCall{
		"Open's":        {tools: tools, dir: dir},
		"a pinned call": (&Repository{tools: tools, root: dir, gitDir: gitDir, commonDir: gitDir}).pinned(),
	}
	want := [][2]string{{"-c", "alias.remote-%.command="}, {"-c", "core.fsmonitor=false"}, {"-c", "safe.bareRepository=explicit"}, {"-C", dir}}
	for name, call := range calls {
		for _, args := range [][]string{{"version"}, {"cat-file", "blob", "HEAD:a.go"}, {"diff", "--name-status", "-z", "HEAD", "--"}} {
			cmd, err := call.command(t.Context(), args)
			if err != nil {
				t.Fatal(err)
			}
			options := optionsBefore(t, cmd.Args, args)
			if missing := slices.DeleteFunc(slices.Clone(want), func(p [2]string) bool { return containsPair(options, p) }); len(missing) != 0 {
				t.Errorf("%s: git %q: options %q before the subcommand lack %q", name, args, options, missing)
			}
		}
	}
}

// optionsBefore returns the words of the command line between the program
// and args, failing the test unless the line ends with args.
func optionsBefore(t *testing.T, line, args []string) []string {
	t.Helper()
	if len(line) < len(args)+1 || !slices.Equal(line[len(line)-len(args):], args) {
		t.Fatalf("command line %q does not end with git %q", line, args)
	}
	return line[1 : len(line)-len(args)]
}

// containsPair reports whether pair is two adjacent words of words.
func containsPair(words []string, pair [2]string) bool {
	for i := range len(words) - 1 {
		if words[i] == pair[0] && words[i+1] == pair[1] {
			return true
		}
	}
	return false
}

// appendConfig adds text to the repository's own config file.
func appendConfig(t *testing.T, dir, text string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(text)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}

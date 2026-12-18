package toolpath_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/toolpath"
	"millennium-code-qc/internal/infrastructure/toolpath/toolpathtest"
)

// tool is the name of the program these tests look for; no machine has it.
const tool = "millennium-test-tool"

// executable writes a program that does nothing at dir/name, creating dir,
// and returns its path.
func executable(t *testing.T, dir, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the programs are shell scripts, and links need a privilege on Windows")
	}
	path := filepath.Join(dir, name)
	mkdirs(t, dir)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// link makes name lead to target, as written, creating name's folder.
func link(t *testing.T, target, name string) {
	t.Helper()
	mkdirs(t, filepath.Dir(name))
	if err := os.Symlink(target, name); err != nil {
		t.Fatal(err)
	}
}

func mkdirs(t *testing.T, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// tempDir is a temporary directory without links on the way to it.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func setPath(t *testing.T, entries ...string) {
	t.Helper()
	t.Setenv("PATH", strings.Join(entries, string(os.PathListSeparator)))
}

// placing puts a copy of tool where a case has it and returns the PATH
// entry that offers it; agents write repo and not outside.
type placing func(t *testing.T, repo, outside string) (entry string)

// refusedPlaces are the copies of a tool some name on the way to which lies
// in a folder agents can write.
var refusedPlaces = map[string]placing{
	"a folder in the repository": func(t *testing.T, repo, _ string) string {
		return filepath.Dir(executable(t, filepath.Join(repo, ".venv", "bin"), tool))
	},
	"the repository itself": func(t *testing.T, repo, _ string) string {
		return filepath.Dir(executable(t, repo, tool))
	},
	"a link out of the repository": func(t *testing.T, repo, outside string) string {
		executable(t, filepath.Join(outside, "bin"), tool)
		link(t, filepath.Join(outside, "bin"), filepath.Join(repo, "bin"))
		return filepath.Join(repo, "bin")
	},
	"a link into the repository": func(t *testing.T, repo, outside string) string {
		executable(t, filepath.Join(repo, "bin"), tool)
		link(t, filepath.Join(repo, "bin"), filepath.Join(outside, "bin"))
		return filepath.Join(outside, "bin")
	},
	"a link through the repository": func(t *testing.T, repo, outside string) string {
		executable(t, filepath.Join(outside, "real"), tool)
		link(t, filepath.Join(outside, "real"), filepath.Join(repo, "hop"))
		link(t, filepath.Join(repo, "hop"), filepath.Join(outside, "bin"))
		return filepath.Join(outside, "bin")
	},
	"a file that is a link into the repository": func(t *testing.T, repo, outside string) string {
		link(t, executable(t, filepath.Join(repo, "bin"), tool), filepath.Join(outside, "bin", tool))
		return filepath.Join(outside, "bin")
	},
	"a file whose links pass through the repository": func(t *testing.T, repo, outside string) string {
		link(t, executable(t, filepath.Join(outside, "real"), tool), filepath.Join(repo, "hop"))
		link(t, filepath.Join("..", filepath.Base(repo), "hop"), filepath.Join(outside, tool))
		return outside
	},
	"a '..' after a link into the repository": func(t *testing.T, repo, outside string) string {
		executable(t, filepath.Join(repo, "bin"), tool)
		mkdirs(t, filepath.Join(repo, "sub"))
		link(t, filepath.Join(repo, "sub"), filepath.Join(outside, "in"))
		return outside + "/in/../bin"
	},
	"a '..' that reads as the repository, as Windows takes it": func(t *testing.T, repo, outside string) string {
		base, name := filepath.Split(repo)
		executable(t, filepath.Join(outside, "deep", name), tool)
		mkdirs(t, filepath.Join(outside, "deep", "er"))
		link(t, filepath.Join(outside, "deep", "er"), filepath.Join(base, "lnk"))
		return filepath.Join(base, "lnk") + "/../" + name
	},
}

// acceptedPlaces are copies no agent could have written.
var acceptedPlaces = map[string]placing{
	"a folder outside": func(t *testing.T, _, outside string) string {
		return filepath.Dir(executable(t, filepath.Join(outside, "bin"), tool))
	},
	"links outside": func(t *testing.T, _, outside string) string {
		link(t, executable(t, filepath.Join(outside, "real"), tool), filepath.Join(outside, "etc", tool))
		link(t, filepath.Join("..", "etc", tool), filepath.Join(outside, "bin", tool))
		return filepath.Join(outside, "bin")
	},
	"another git checkout, such as nvm's, pyenv's or Homebrew's": func(t *testing.T, _, outside string) string {
		mkdirs(t, filepath.Join(outside, ".nvm", ".git"))
		return filepath.Dir(executable(t, filepath.Join(outside, ".nvm", "bin"), tool))
	},
	"a folder whose name starts with the repository's": func(t *testing.T, repo, _ string) string {
		return filepath.Dir(executable(t, repo+"-tools", tool))
	},
}

// A tool is refused when any name on the way to it lies in a folder agents
// can write: the PATH folder as written, every link step and the file's own
// links (SR-2). The next copy on PATH is used instead.
func TestFindRefusesAToolAgentsCouldHaveWritten(t *testing.T) {
	for name, place := range refusedPlaces {
		t.Run(name, func(t *testing.T) {
			if entry, got, good := findPlaced(t, place); got != good {
				t.Fatalf("with PATH entry %q, Find = %q; want it ignored and the next, %q", entry, got, good)
			}
		})
	}
	for name, place := range acceptedPlaces {
		t.Run(name, func(t *testing.T) {
			if entry, got, _ := findPlaced(t, place); got != filepath.Join(entry, tool) {
				t.Fatalf("with PATH entry %q, Find = %q; want its copy", entry, got)
			}
		})
	}
}

// findPlaced finds tool with the entry place makes first on PATH, then a
// folder outside the repository that holds the copy good.
func findPlaced(t *testing.T, place placing) (entry, got, good string) {
	t.Helper()
	base := tempDir(t)
	repo, outside := filepath.Join(base, "repo"), filepath.Join(base, "outside")
	mkdirs(t, repo, outside)
	good = executable(t, filepath.Join(base, "good"), tool)
	entry = place(t, repo, outside)
	if _, err := exec.LookPath(entry + "/" + tool); err != nil {
		t.Fatalf("the case offers no tool, so it shows nothing: %v", err)
	}
	setPath(t, entry, filepath.Dir(good))
	got, err := toolpathtest.Trusted(repo).Find(tool)
	if err != nil {
		t.Fatal(err)
	}
	return entry, got, good
}

// Folders are compared by what they are, not by how they are spelled: the
// agent's folder named through a link is the same folder.
func TestFindComparesFoldersByIdentity(t *testing.T) {
	base := tempDir(t)
	repo, alias := filepath.Join(base, "repo"), filepath.Join(base, "alias")
	executable(t, filepath.Join(repo, "bin"), tool)
	link(t, repo, alias)
	setPath(t, filepath.Join(repo, "bin"))
	if got, err := toolpathtest.Trusted(alias).Find(tool); err == nil {
		t.Fatalf("Find = %q; want the copy in the repository, known by its link, ignored", got)
	}
}

// Another letter case of the agent's folder is the same folder where the
// file system ignores case, as on macOS, Windows and WSL's Windows drives.
func TestFindIgnoresLetterCaseWhereTheFileSystemDoes(t *testing.T) {
	base := tempDir(t)
	repo, other := filepath.Join(base, "repo"), filepath.Join(base, "REPO")
	executable(t, filepath.Join(repo, "bin"), tool)
	if _, err := os.Stat(other); err != nil {
		t.Skip("the file system tells letter case apart")
	}
	setPath(t, filepath.Join(other, "BIN"))
	if got, err := toolpathtest.Trusted(repo).Find(tool); err == nil {
		t.Fatalf("Find = %q; want the copy ignored in another letter case", got)
	}
}

// Relative and empty PATH entries name the current directory or one below
// it: they are ignored, whatever lies there.
func TestFindIgnoresRelativeAndEmptyEntries(t *testing.T) {
	cwd := tempDir(t)
	executable(t, cwd, tool)
	executable(t, filepath.Join(cwd, "bin"), tool)
	t.Chdir(cwd)
	for _, entry := range []string{".", "", "bin", "./bin"} {
		setPath(t, entry, tempDir(t))
		_, err := toolpathtest.Trusted().Find(tool)
		var ignored *toolpath.IgnoredError
		if !errors.As(err, &ignored) || !strings.Contains(err.Error(), "is not an absolute path") {
			t.Errorf("PATH entry %q: err = %v; want the copy ignored, with the reason", entry, err)
		}
	}
}

// A PATH entry the engine cannot follow, here one that leads elsewhere for
// each process, is ignored.
func TestFindIgnoresAFolderThatCannotBeFollowed(t *testing.T) {
	if _, err := os.Stat("/proc/self/cwd"); err != nil {
		t.Skip("no /proc here")
	}
	cwd := tempDir(t)
	executable(t, cwd, tool)
	t.Chdir(cwd)
	setPath(t, "/proc/self/cwd")
	if got, err := toolpathtest.Trusted().Find(tool); err == nil || !strings.Contains(err.Error(), "leads somewhere else for each process") {
		t.Fatalf("Find = %q, %v", got, err)
	}
}

// When only an agent's folder offers a tool, the error says where that copy
// is, why it is not used and what to do; for Python, which version, under
// whichever name the copy is found (AC-8).
func TestIgnoredCopyIsExplained(t *testing.T) {
	repo := tempDir(t)
	bin := filepath.Join(repo, ".venv", "bin")
	planted, python := executable(t, bin, tool), executable(t, bin, "python")
	setPath(t, bin)
	tools := toolpathtest.Trusted(repo)
	_, err := tools.Find(tool)
	assertExplained(t, err, planted, repo, "install "+tool+" outside the repository")
	_, err = tools.Python()
	assertExplained(t, err, python, repo, "install Python 3.10 or newer outside the repository")
	err = tools.Locate(domain.ToolRequirement{Names: []string{"python3", "python", "py"}})
	assertExplained(t, err, python, repo, "install Python 3.10 or newer outside the repository")
}

func assertExplained(t *testing.T, err error, wants ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range append(wants, "where agents can write") {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v; want it to say %q", err, want)
		}
	}
}

// A folder that counts for a reason given with it, such as a worktree
// record naming it, is named with that reason in the refusal of a tool in
// it; one added without a reason, or again by another name with one, is
// named alone (SR-21).
func TestARefusalSaysWhyTheFolderCounts(t *testing.T) {
	recorded, plain := tempDir(t), tempDir(t)
	inRecorded, inPlain := executable(t, recorded, tool), executable(t, plain, tool+"-2")
	alias := filepath.Join(tempDir(t), "alias")
	link(t, plain, alias)
	setPath(t, recorded, plain)
	tools := toolpathtest.Trusted(plain)
	tools.RefuseFolders(toolpath.Folder{Path: recorded, Origin: "the record r names it"}, toolpath.Folder{Path: alias, Origin: "the record s names it"})
	_, err := tools.Find(tool)
	assertExplained(t, err, inRecorded, strconv.Quote(recorded)+" counts because the record r names it")
	var writable *toolpath.WritableError
	if !errors.As(err, &writable) || writable.Folder != recorded || writable.Origin != "the record r names it" {
		t.Errorf("err = %#v; want a WritableError naming %s and why it counts", err, recorded)
	}
	_, err = tools.Find(tool + "-2")
	assertExplained(t, err, inPlain)
	if strings.Contains(err.Error(), "counts because") {
		t.Errorf("err = %v; want no reason for a folder that counts without one", err)
	}
}

// A folder given with what tells which one it is counts as that folder,
// without a look at its path: the caller read it already.
func TestRefuseFoldersTakesTheIdentityGiven(t *testing.T) {
	repo, good := tempDir(t), tempDir(t)
	executable(t, repo, tool)
	want := executable(t, good, tool)
	setPath(t, repo, good)
	info, err := os.Stat(repo)
	if err != nil {
		t.Fatal(err)
	}
	tools := toolpathtest.Trusted()
	tools.RefuseFolders(toolpath.Folder{Path: filepath.Join(good, "not-there"), Info: info})
	if got, err := tools.Find(tool); err != nil || got != want {
		t.Fatalf("Find = %q, %v; want %q", got, err, want)
	}
}

// Locate accepts any of a tool's names, as Windows has Python under other
// ones. A project tool is found where the user's PATH offers it, a trusted
// one is not.
func TestLocate(t *testing.T) {
	repo := tempDir(t)
	inside := filepath.Dir(executable(t, filepath.Join(repo, ".venv", "bin"), tool))
	outside := filepath.Dir(executable(t, tempDir(t), "other-"+tool))
	setPath(t, inside, outside)
	tools := toolpathtest.Trusted(repo)
	missing := "no-such-" + tool
	tests := []struct {
		name  string
		tool  domain.ToolRequirement
		found bool
	}{
		{"a trusted tool's second name", domain.ToolRequirement{Names: []string{missing, "other-" + tool}}, true},
		{"a trusted tool in the repository", domain.ToolRequirement{Names: []string{tool}}, false},
		{"a project tool in the repository", domain.ToolRequirement{Names: []string{tool}, Kind: domain.ProjectTool}, true},
		{"a project tool's second name", domain.ToolRequirement{Names: []string{missing, tool}, Kind: domain.ProjectTool}, true},
		{"no trusted tool", domain.ToolRequirement{Names: []string{missing}}, false},
		{"no project tool", domain.ToolRequirement{Names: []string{missing}, Kind: domain.ProjectTool}, false},
	}
	for _, tt := range tests {
		if err := tools.Locate(tt.tool); (err == nil) != tt.found {
			t.Errorf("%s: err = %v, want found %v", tt.name, err, tt.found)
		}
	}
	if err := tools.Locate(domain.ToolRequirement{Names: []string{missing, "nor-" + tool}}); !errors.Is(err, exec.ErrNotFound) || !strings.Contains(err.Error(), missing+" or nor-"+tool) {
		t.Errorf("a missing tool: err = %v; want its names", err)
	}
}

// The project's Python is the one the user's PATH puts first, an active
// virtualenv's in the repository included, while the trusted one is not
// (AC-9).
func TestProjectPythonIsTheActiveVirtualenvs(t *testing.T) {
	repo := tempDir(t)
	venv, system := executable(t, filepath.Join(repo, ".venv", "bin"), "python3"), executable(t, tempDir(t), "python3")
	setPath(t, filepath.Dir(venv), filepath.Dir(system))
	if got := toolpath.ProjectPython(); !slices.Equal(got, []string{venv}) {
		t.Fatalf("ProjectPython = %q, want the virtualenv's %q", got, venv)
	}
	tools := toolpathtest.Trusted(repo)
	python, err := tools.Python()
	if err != nil || len(python) != 1 {
		t.Fatalf("Python = %q, %v", python, err)
	}
	if got, err := tools.Find(python[0]); err != nil || got != system {
		t.Fatalf("Python = %q, found at %q, %v; want %q", python, got, err, system)
	}
}

// The py launcher of native Windows is run as Python 3; without any Python
// the project's is nil.
func TestPythonUnderItsOtherNames(t *testing.T) {
	launcher := executable(t, tempDir(t), "py")
	setPath(t, filepath.Dir(launcher))
	if got := toolpath.ProjectPython(); !slices.Equal(got, []string{launcher, "-3"}) {
		t.Errorf("ProjectPython = %q; want the launcher run as Python 3", got)
	}
	if got, err := toolpathtest.Trusted().Python(); err != nil || !slices.Equal(got, []string{"py", "-3"}) {
		t.Errorf("Python = %q, %v; want the launcher run as Python 3", got, err)
	}
	setPath(t, tempDir(t))
	if got := toolpath.ProjectPython(); got != nil {
		t.Errorf("ProjectPython without one = %q", got)
	}
}

// A trusted tool is started by its absolute path, and gets the PATH folders
// agents cannot write, in order, and everything else as the user set it
// (SR-3): through the starter with Program, and as gitrepo's plain
// command with Command, until F9 moves gitCall to Program.
func TestCommandGivesAToolOnlyTrustedFolders(t *testing.T) {
	t.Run("Program", func(t *testing.T) { assertOnlyTrustedFolders(t, programCommand(t)) })
	t.Run("Command", func(t *testing.T) { assertOnlyTrustedFolders(t, (*toolpath.Tools).Command) })
}

// commandMaker makes the command of a trusted tool, as Program or Command
// does.
type commandMaker func(tools *toolpath.Tools, ctx context.Context, dir, name string, args ...string) (*exec.Cmd, error)

// programCommand is Program's command, which has the starter's cap.
func programCommand(t *testing.T) commandMaker {
	return func(tools *toolpath.Tools, ctx context.Context, dir, name string, args ...string) (*exec.Cmd, error) {
		cmd, err := tools.Program(ctx, dir, name, args...)
		if err != nil {
			return nil, err
		}
		if cmd.Limit != starter.Cap {
			t.Errorf("Program's limit = %s, want the cap", cmd.Limit)
		}
		return cmd.Cmd, nil
	}
}

// assertOnlyTrustedFolders checks the command newCommand makes, as
// TestCommandGivesAToolOnlyTrustedFolders says.
func assertOnlyTrustedFolders(t *testing.T, newCommand commandMaker) {
	t.Helper()
	repo, good, usual, dir := tempDir(t), tempDir(t), tempDir(t), tempDir(t)
	into := filepath.Join(tempDir(t), "into")
	path := executable(t, good, tool)
	link(t, repo, into)
	setPath(t, filepath.Join(repo, "bin"), "", ".", into, good, usual)
	t.Setenv("MILLENNIUM_TEST_OF_THE_USERS", "as set")
	cmd, err := newCommand(toolpathtest.Trusted(repo), t.Context(), dir, tool, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != path || !slices.Equal(cmd.Args, []string{path, "a", "b"}) || cmd.Dir != dir {
		t.Fatalf("command %q %q in %q", cmd.Path, cmd.Args, cmd.Dir)
	}
	env := cmd.Environ()
	for _, want := range []string{"PATH=" + good + string(os.PathListSeparator) + usual, "MILLENNIUM_TEST_OF_THE_USERS=as set", "PWD=" + dir} {
		if !slices.Contains(env, want) {
			t.Errorf("the environment lacks %q", want)
		}
	}
	if _, err := newCommand(toolpathtest.Trusted(repo, good), t.Context(), dir, tool); err == nil {
		t.Error("a command was made for a tool only agents' folders offer")
	}
}

// A folder refused later, as the one git's answer adds, counts from then on,
// for a tool found before too.
func TestRefuseForgetsWhatWasFound(t *testing.T) {
	repo, good := tempDir(t), tempDir(t)
	first, second := executable(t, repo, tool), executable(t, good, tool)
	setPath(t, repo, good)
	tools := toolpathtest.Trusted()
	if got, err := tools.Find(tool); err != nil || got != first {
		t.Fatalf("Find = %q, %v; want %q", got, err, first)
	}
	tools.Refuse(repo, filepath.Join(repo, "gone"))
	if got, err := tools.Find(tool); err != nil || got != second {
		t.Fatalf("Find after Refuse = %q, %v; want %q", got, err, second)
	}
}

// The root of a file system never counts as a folder agents can write,
// however it is named: it would leave no tool to trust. Folders refused with
// it still count.
func TestRefuseLeavesOutTheRootOfAFileSystem(t *testing.T) {
	base := tempDir(t)
	root := filepath.VolumeName(base) + string(filepath.Separator)
	repo, good, toRoot := filepath.Join(base, "repo"), filepath.Join(base, "good"), filepath.Join(base, "to-root")
	executable(t, repo, tool)
	want := executable(t, good, tool)
	link(t, root, toRoot)
	setPath(t, repo, good)
	for _, named := range []string{root, toRoot, toRoot + "/.."} {
		if got, err := toolpathtest.Trusted(named, repo).Find(tool); err != nil || got != want {
			t.Errorf("with %s refused, Find = %q, %v; want %q", named, got, err, want)
		}
	}
}

// Check decides a path that does not exist yet by the part that does, so a
// caller can ask before it creates one.
func TestCheck(t *testing.T) {
	repo, outside := tempDir(t), tempDir(t)
	tools := toolpathtest.Trusted(repo)
	if err := tools.Check(filepath.Join(outside, "new", "folder")); err != nil {
		t.Errorf("a new folder outside: %v", err)
	}
	for _, refused := range []string{repo, filepath.Join(repo, "new", "folder"), "relative"} {
		if err := tools.Check(refused); err == nil {
			t.Errorf("Check(%s) accepted it", refused)
		}
	}
}

// The PATH a trusted tool gets leaves out every folder that leads through
// a folder agents can write, the repository by another name included, and
// keeps every other, in order: more of them than are followed at once
// (SR-2, SR-3).
func TestCommandPathLeavesOutTheFoldersFindRefuses(t *testing.T) {
	base := tempDir(t)
	var repos, entries, want []string
	place := func(name string, placed placing, kept bool) {
		dir := filepath.Join(base, fmt.Sprintf("case%d", len(repos)))
		repo, outside := filepath.Join(dir, "repo"), filepath.Join(dir, "outside")
		mkdirs(t, repo, outside)
		repos = append(repos, repo)
		entry := placed(t, repo, outside)
		entries = append(entries, entry)
		if kept {
			want = append(want, entry)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(refusedPlaces)) {
		// A tool that is a link is refused, but not the folder it lies in,
		// which agents cannot write: PATH names folders.
		place(name, refusedPlaces[name], strings.HasPrefix(name, "a file "))
		place("outside", acceptedPlaces["a folder outside"], true)
	}
	for _, name := range slices.Sorted(maps.Keys(acceptedPlaces)) {
		place(name, acceptedPlaces[name], true)
	}
	place("the repository by another name", func(t *testing.T, repo, outside string) string {
		link(t, repo, filepath.Join(outside, "alias"))
		return filepath.Join(outside, "alias", "bin")
	}, false)
	entries = append(entries, "", ".", "bin")
	if len(entries) <= 16 {
		t.Fatalf("only %d PATH entries", len(entries))
	}
	setPath(t, entries...)
	cmd, err := toolpathtest.Trusted(repos...).Command(t.Context(), "", tool)
	if err != nil {
		t.Fatal(err)
	}
	if got, wantPath := pathOf(cmd.Environ()), strings.Join(want, string(os.PathListSeparator)); got != wantPath {
		t.Fatalf("PATH = %q\nwant %q", got, wantPath)
	}
}

// pathOf is the value of the last PATH in env.
func pathOf(env []string) string {
	path := ""
	for _, kv := range env {
		if value, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = value
		}
	}
	return path
}

package starter

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// starters are what starts a program, or holds one to start, without the
// starter: by import path, then name.
var starters = map[string][]string{
	"os/exec": {"Command", "CommandContext", "Cmd"},
	"os":      {"StartProcess"},
	"syscall": {"StartProcess", "ForkExec", "Exec"},
}

// engineRoot is the engine's module, from this package's folder.
var engineRoot = filepath.Join("..", "..", "..")

// allowed are the files, relative to engineRoot, that may still use
// starters, and why. Each must still use one, so the entry goes when its
// reason does.
var allowed = map[string]string{
	"internal/infrastructure/gitrepo/repository.go": "F9 moves gitCall to the starter",
	"internal/infrastructure/toolpath/tools.go":     "Tools.Command makes gitCall's command; F9 moves gitCall to the starter",
}

// Every program the engine starts goes through the starter: no file of the
// engine but the starter's own, its tests aside, uses exec.Command,
// exec.CommandContext or exec.Cmd, or starts a process another way
// (SR-22d).
func TestOnlyTheStarterStartsPrograms(t *testing.T) {
	used := map[string]bool{}
	for _, file := range engineFiles(t) {
		rel := filepath.ToSlash(mustRel(t, file))
		if strings.HasPrefix(rel, "internal/infrastructure/starter/") {
			continue
		}
		for _, use := range uses(t, file, starters) {
			if _, ok := allowed[rel]; ok {
				used[rel] = true
				continue
			}
			t.Errorf("%s uses %s: start programs with starter.Command, or toolpath.Tools.Program for a trusted tool", use.at, use.name)
		}
	}
	for file, reason := range allowed {
		if !used[file] {
			t.Errorf("%s is allowed to start programs without the starter (%s) but no longer does: remove it from allowed", file, reason)
		}
	}
}

// The helpers are started with the context of the run that needs them,
// which ends at the hook's budget, never one that never ends (SR-22d).
func TestHelpersAreStartedWithTheRunsContext(t *testing.T) {
	never := map[string][]string{"context": {"Background", "TODO"}}
	files, err := filepath.Glob(filepath.Join(engineRoot, "internal", "infrastructure", "helperanalyzer", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no helperanalyzer files: %v", err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		for _, use := range uses(t, file, never) {
			t.Errorf("%s uses %s: start the helpers with the context the caller passes", use.at, use.name)
		}
	}
}

// The check finds each use it forbids, under any import name, called or
// not, and nothing else.
func TestUsesFindsEveryUse(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.go")
	writeFile(t, p, `package x

import (
	"os"
	run "os/exec"
	. "syscall"
)

var start = os.StartProcess

func f(c *run.Cmd) {
	_ = run.CommandContext
	_, _ = run.LookPath("a")
	_ = os.Getpid()
	_ = ForkExec
}
`)
	var got []string
	for _, use := range uses(t, p, starters) {
		got = append(got, use.name)
	}
	slices.Sort(got)
	want := []string{"os.StartProcess", "os/exec.Cmd", "os/exec.CommandContext", "syscall with a dot"}
	if !slices.Equal(got, want) {
		t.Fatalf("uses = %q, want %q", got, want)
	}
}

// use is a use of a watched name, and where it is.
type use struct{ at, name string }

// uses are the uses of watched names in the Go file at p, under whatever
// name each package is imported; importing one with a dot counts as using
// all of its names.
func uses(t *testing.T, p string, watched map[string][]string) []use {
	t.Helper()
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, p, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	imported := map[string]string{}
	var found []use
	for _, spec := range file.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		name := filepath.Base(path)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if _, ok := watched[path]; ok && name == "." {
			found = append(found, use{files.Position(spec.Pos()).String(), path + " with a dot"})
		}
		imported[name] = path
	}
	ast.Inspect(file, func(n ast.Node) bool {
		selector, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := selector.X.(*ast.Ident); ok && slices.Contains(watched[imported[pkg.Name]], selector.Sel.Name) {
			found = append(found, use{files.Position(selector.Pos()).String(), imported[pkg.Name] + "." + selector.Sel.Name})
		}
		return true
	})
	return found
}

// engineFiles are the engine's Go files, its tests left out.
func engineFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(engineRoot, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 100 {
		t.Fatalf("found %d Go files under %s, not the engine's", len(files), engineRoot)
	}
	return files
}

func mustRel(t *testing.T, file string) string {
	t.Helper()
	rel, err := filepath.Rel(engineRoot, file)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

package gitrepo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// unguardedOpeners are the calls that open, list or read a file or folder
// without strictfile's one opener: they follow a final link, or wait on a
// named pipe, or both. By import path, then name.
var unguardedOpeners = map[string][]string{
	"os":            {"Open", "OpenFile", "OpenInRoot", "OpenRoot", "ReadDir", "ReadFile", "DirFS", "NewFile", "CopyFS"},
	"io/ioutil":     {"ReadDir", "ReadFile"},
	"io/fs":         {"ReadDir", "ReadFile", "Glob", "WalkDir", "Sub"},
	"path/filepath": {"Glob", "Walk", "WalkDir"},
	"syscall":       {"Open", "Openat"},
}

// The packages that decide before git runs, gitrepo and toolpath, read
// files and folders where agents can write (the repository, its `.git`,
// worktree records and the folders they name) through strictfile alone,
// which never waits on a pipe and follows no final link unless the caller
// asks to, as go build does: no other call in them opens, lists or reads
// one (SR-20a, U-20). Nor do goanalyzer, which reads go.mod and Go sources
// in the gates, and packs, which lists the conventions folder (U-23). None
// needs an exception: none reads a path agents cannot write, but packs'
// built-in packs, which it reads from the engine's embedded files through
// their own methods, no opener of the file system.
func TestOnlyTheOneOpenerReadsFiles(t *testing.T) {
	for _, root := range []string{".", filepath.Join("..", "toolpath"), filepath.Join("..", "goanalyzer"), filepath.Join("..", "packs")} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			for _, call := range unguardedCalls(t, p) {
				t.Errorf("%s calls %s: read files and folders through strictfile (ReadRegular, ReadFollowed, ReadDir)", call.at, call.name)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// unguardedCall is a use of one of unguardedOpeners, and where it is.
type unguardedCall struct{ at, name string }

// unguardedCalls are the uses of unguardedOpeners in the Go file at p,
// called or not, under whatever name each package is imported; importing
// one of them with a dot counts as using all.
func unguardedCalls(t *testing.T, p string) []unguardedCall {
	t.Helper()
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, p, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	imported := map[string]string{}
	var calls []unguardedCall
	for _, spec := range file.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		name := filepath.Base(path)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if _, watched := unguardedOpeners[path]; watched && name == "." {
			calls = append(calls, unguardedCall{files.Position(spec.Pos()).String(), path + " with a dot"})
		}
		imported[name] = path
	}
	ast.Inspect(file, func(n ast.Node) bool {
		selector, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := selector.X.(*ast.Ident); ok && isUnguarded(imported[pkg.Name], selector.Sel.Name) {
			calls = append(calls, unguardedCall{files.Position(selector.Pos()).String(), imported[pkg.Name] + "." + selector.Sel.Name})
		}
		return true
	})
	return calls
}

// isUnguarded reports whether name, in the package at path, is one of
// unguardedOpeners.
func isUnguarded(path, name string) bool {
	for _, unguarded := range unguardedOpeners[path] {
		if name == unguarded {
			return true
		}
	}
	return false
}

// The check finds each kind of use it forbids, under any import name, and
// nothing else (SR-20a).
func TestUnguardedCalls(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.go")
	writeFile(t, p, `package x

import (
	"os"
	fp "path/filepath"
	. "io/ioutil"
)

var open = os.Open

func f() {
	_, _ = os.ReadFile("a")
	_ = fp.WalkDir
	_, _ = os.Lstat("a")
	_ = fp.Join("a")
	_, _ = ReadFile("a")
}
`)
	var got []string
	for _, call := range unguardedCalls(t, p) {
		got = append(got, call.name)
	}
	assertSameSet(t, got, []string{"io/ioutil with a dot", "os.Open", "os.ReadFile", "path/filepath.WalkDir"})
}

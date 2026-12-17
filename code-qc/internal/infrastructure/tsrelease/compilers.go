package tsrelease

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"millennium-code-qc/internal/infrastructure/toolpath"
)

// Compilers finds the TypeScript of the projects of one repository, checks
// that it is a listed release and keeps the engine's copy of it. It is not
// safe for concurrent use.
type Compilers struct {
	root  string
	tools *toolpath.Tools
	// found is the compiler, or the error, of each package, by its path:
	// one run of the engine checks a package once.
	found map[string]result
	// temporary are the temporary copies, removed by Close.
	temporary []string
}

type result struct {
	compiler *Compiler
	err      error
}

// New returns the compilers of the repository at root; tools decides which
// folders agents can write, and starts node.
func New(root string, tools *toolpath.Tools) *Compilers {
	return &Compilers{root: root, tools: tools, found: map[string]result{}}
}

// Compiler is a project's TypeScript, a listed release, and the engine's
// copy of it.
type Compiler struct {
	pkg     pkg
	release Release
	// dir is the copy's folder, and lib its lib folder with every link
	// followed, as node names the files it loads from it.
	dir, lib string
	owner    *Compilers
}

// Find is the compiler of the project in dir, an absolute folder in the
// repository: the node_modules/typescript nearest above it, which must be a
// listed release, every file of it the engine reads or runs the release's
// own. The error of one that is not says which package it is, what version
// it claims and how to fix it.
func (c *Compilers) Find(dir string) (*Compiler, error) {
	p, err := locate(c.root, dir)
	if err != nil {
		return nil, err
	}
	if found, ok := c.found[p.path]; ok {
		return found.compiler, found.err
	}
	compiler, err := c.check(p)
	c.found[p.path] = result{compiler: compiler, err: err}
	return compiler, err
}

// check checks the package p and makes the compiler of it.
func (c *Compilers) check(p pkg) (*Compiler, error) {
	version, err := p.version()
	if err != nil {
		return nil, err
	}
	release, err := p.release(version)
	if err != nil {
		return nil, err
	}
	files, err := p.read(release)
	if err != nil {
		return nil, err
	}
	compiler := &Compiler{pkg: p, release: release, owner: c}
	return compiler, compiler.place(files)
}

// Ready checks the copy before it runs: it is hashed again, and an entry
// that is not listed fails it too. A copy that fails is made anew once,
// from the project's package, read and checked again; if that fails too, a
// fresh temporary one takes its place.
func (c *Compiler) Ready() error {
	if checkCopy(c.dir, c.release) == nil {
		return nil
	}
	files, err := c.pkg.read(c.release)
	if err != nil {
		return err
	}
	return c.place(files)
}

// place puts the copy in the first private place where it is, or can be
// made, whole; else in a fresh temporary folder.
func (c *Compiler) place(files map[string][]byte) error {
	var problems []string
	for _, place := range privatePlaces(c.owner.tools) {
		dir := filepath.Join(place, c.release.Version)
		err := checkCopy(dir, c.release)
		if err != nil {
			err = buildChecked(dir, c.release, files)
		}
		if err == nil {
			return c.use(dir)
		}
		problems = append(problems, err.Error())
	}
	dir, err := c.owner.temporaryCopy(c.release, files)
	if err != nil {
		problems = append(problems, err.Error())
		return fmt.Errorf("the engine could not keep its copy of TypeScript %s: %s", c.release.Version, strings.Join(problems, "; "))
	}
	return c.use(dir)
}

// buildChecked makes the copy at dir and checks it.
func buildChecked(dir string, release Release, files map[string][]byte) error {
	if err := buildCopy(dir, release, files); err != nil {
		return err
	}
	return checkCopy(dir, release)
}

// temporaryCopy makes the copy in a fresh temporary folder, readable by its
// owner only, which Close removes.
func (c *Compilers) temporaryCopy(release Release, files map[string][]byte) (string, error) {
	if err := c.tools.Check(os.TempDir()); err != nil {
		return "", fmt.Errorf("the temporary directory: %w", err)
	}
	dir, err := os.MkdirTemp("", "millennium-typescript-")
	if err != nil {
		return "", err
	}
	c.temporary = append(c.temporary, dir)
	if err := writeFiles(dir, release, files); err != nil {
		return "", err
	}
	return dir, checkCopy(dir, release)
}

// use makes dir the copy that runs.
func (c *Compiler) use(dir string) error {
	lib, err := filepath.EvalSymlinks(filepath.Join(dir, libDir))
	if err != nil {
		return err
	}
	c.dir, c.lib = dir, lib
	return nil
}

// Close removes the temporary copies.
func (c *Compilers) Close() error {
	var errs []error
	for _, dir := range c.temporary {
		errs = append(errs, os.RemoveAll(dir))
	}
	c.temporary = nil
	return errors.Join(errs...)
}

// Version is the release's version.
func (c *Compiler) Version() string { return c.release.Version }

// API is the copy's compiler API, lib/typescript.js.
func (c *Compiler) API() string { return filepath.Join(c.lib, filepath.Base(apiFile)) }

// Tsc is the copy's compiler: lib/_tsc.js where the release ships it, which
// lib/tsc.js only loads after it has switched on Node's compile cache, and
// lib/tsc.js before.
func (c *Compiler) Tsc() string {
	if _, ok := c.release.file(realTscFile); ok {
		return filepath.Join(c.lib, filepath.Base(realTscFile))
	}
	return filepath.Join(c.lib, filepath.Base(tscFile))
}

// KnowsTrace reports whether tsc has the --generateTrace option, which
// came with TypeScript 4.1.
func (c *Compiler) KnowsTrace() bool {
	major, minor, _, _ := StableVersion(c.release.Version)
	return major > 4 || minor >= 1
}

// Original is the file of the project's package that a path tsc printed
// is the copy of, relative to dir, the absolute folder tsc ran in, or
// absolute; false for a file that is not in the copy. Messages name the
// project's file, never the engine's copy.
func (c *Compiler) Original(dir, printed string) (string, bool) {
	file := filepath.FromSlash(printed)
	if !filepath.IsAbs(file) {
		// tsc prints paths relative to its working directory with every
		// link followed, as the OS reports it.
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", false
		}
		file = filepath.Join(real, file)
	}
	rel, err := filepath.Rel(c.lib, file)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsRune(rel, filepath.Separator) {
		return "", false
	}
	return filepath.Join(c.pkg.path, libDir, rel), true
}

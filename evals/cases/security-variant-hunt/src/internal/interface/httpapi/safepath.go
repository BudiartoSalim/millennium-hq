 1	package httpapi
 2
 3	import (
 4		"errors"
 5		"path/filepath"
 6		"strings"
 7	)
 8
 9	var errBadName = errors.New("bad file name")
10
11	// safeJoin joins a single plain file name to base, refusing anything that
12	// could leave base: an empty name, separators, "." and "..".
13	func safeJoin(base, name string) (string, error) {
14		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
15			return "", errBadName
16		}
17		return filepath.Join(base, name), nil
18	}

package gitrepo

import (
	"bytes"
	"fmt"
	"strings"

	"millennium-code-qc/internal/domain"
)

// gitlinkMode is the mode git gives a gitlink: a submodule's commit.
const gitlinkMode = "160000"

// listedEntry is a path git lists with the mode it gives it: the new side's
// for a diff, the index's for ls-files.
type listedEntry struct {
	file domain.ChangedFile
	mode string
}

// parseRaw reads `git diff --raw -z --no-renames` output: per entry a
// header ":<old mode> <new mode> <old id> <new id> <status>" and a path,
// each NUL-terminated.
func parseRaw(out []byte) ([]listedEntry, error) {
	fields := splitNUL(out)
	if len(fields)%2 != 0 {
		return nil, fmt.Errorf("unexpected git diff output: %d fields, want header/path pairs", len(fields))
	}
	entries := make([]listedEntry, 0, len(fields)/2)
	for i := 0; i < len(fields); i += 2 {
		mode, status, err := rawHeader(fields[i])
		if err != nil {
			return nil, err
		}
		kind, err := changeKind(status)
		if err != nil {
			return nil, err
		}
		path, err := checkedPath(fields[i+1])
		if err != nil {
			return nil, err
		}
		entries = append(entries, listedEntry{file: domain.ChangedFile{Path: path, Kind: kind}, mode: mode})
	}
	return entries, nil
}

// rawHeader returns the new mode and the status of a raw diff header.
func rawHeader(header string) (mode, status string, err error) {
	words := strings.Split(strings.TrimPrefix(header, ":"), " ")
	if !strings.HasPrefix(header, ":") || len(words) != 5 || !isMode(words[1]) {
		return "", "", fmt.Errorf("unexpected git diff output: header %q, want \":<mode> <mode> <id> <id> <status>\"", header)
	}
	return words[1], words[4], nil
}

// parseStage reads the entries of `git ls-files --stage -z`:
// "<mode> <object> <stage>\t<path>".
func parseStage(fields []string) ([]listedEntry, error) {
	entries := make([]listedEntry, 0, len(fields))
	for _, field := range fields {
		header, name, ok := strings.Cut(field, "\t")
		words := strings.Split(header, " ")
		if !ok || len(words) != 3 || !isMode(words[0]) {
			return nil, fmt.Errorf("unexpected git ls-files output: %q, want \"<mode> <object> <stage>\\t<path>\"", field)
		}
		path, err := checkedPath(name)
		if err != nil {
			return nil, err
		}
		entries = append(entries, listedEntry{file: domain.ChangedFile{Path: path, Kind: domain.ChangeAdded}, mode: words[0]})
	}
	return entries, nil
}

// isMode reports whether s is a mode as git prints it: six octal digits.
func isMode(s string) bool {
	if len(s) != 6 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '7' {
			return false
		}
	}
	return true
}

// changeKind maps a status letter. A type change (T) and an unmerged path (U)
// still need checking, so both count as modified; anything else is a format
// this parser does not know and is refused.
func changeKind(status string) (domain.ChangeKind, error) {
	switch status {
	case "A":
		return domain.ChangeAdded, nil
	case "D":
		return domain.ChangeDeleted, nil
	case "M", "T", "U":
		return domain.ChangeModified, nil
	}
	return "", fmt.Errorf("unexpected git status %q", status)
}

// checkedPath returns p, a path git listed, if it is repository-relative.
// A name holding a backslash is refused on its own terms: it is inside the
// repository, but a backslash separates paths on Windows, where the same
// name would lead elsewhere, so the engine accepts none.
func checkedPath(p string) (string, error) {
	if domain.IsRepoRelative(p) {
		return p, nil
	}
	if strings.Contains(p, `\`) && domain.IsRepoRelative(strings.ReplaceAll(p, `\`, "-")) {
		return "", fmt.Errorf("git reported %q, whose name holds a backslash: a backslash separates paths on Windows, so the engine does not accept one in a name; rename it", p)
	}
	return "", fmt.Errorf("git reported a path outside the repository: %q", p)
}

func splitNUL(out []byte) []string {
	out = bytes.TrimSuffix(out, []byte{0})
	if len(out) == 0 {
		return nil
	}
	parts := bytes.Split(out, []byte{0})
	fields := make([]string, len(parts))
	for i, part := range parts {
		fields[i] = string(part)
	}
	return fields
}

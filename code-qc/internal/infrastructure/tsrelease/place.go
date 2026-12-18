package tsrelease

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/toolpath"
)

// maxPathShown is how many characters of a path a message shows.
const maxPathShown = 200

// place is a private place: a folder the engine keeps its copies of
// TypeScript in, with the scripts node runs (see placeScript) and tsc's
// build-info files (see Compiler.BuildInfoFile).
type place struct {
	// source names the setting the folder comes from.
	source string
	// dir is the folder, "" when the setting gives none.
	dir string
	// problem says why the place cannot be used, "" when it may be.
	problem string
}

// privatePlaces are the places, most private first: the plugin's data
// directory (CLAUDE_PLUGIN_DATA), which Claude Code gives its hooks and
// sandboxed agents cannot write, then millennium's folder in the user cache
// directory. None is a temporary folder: a hook may inherit the sandbox's
// TMPDIR, which agents write.
func privatePlaces() []place {
	data := place{source: "CLAUDE_PLUGIN_DATA"}
	if dir := os.Getenv("CLAUDE_PLUGIN_DATA"); dir != "" {
		data.dir = filepath.Join(dir, "typescript")
	} else {
		data.problem = "CLAUDE_PLUGIN_DATA is not set"
	}
	cache := place{source: "the user cache directory"}
	if dir, err := os.UserCacheDir(); err == nil {
		cache.dir = filepath.Join(dir, "millennium", "typescript")
	} else {
		cache.problem = fmt.Sprintf("the user cache directory is not known: %v", err)
	}
	return []place{data, cache}
}

// named names the place and its folder, as the subject of a sentence.
func (p place) named() string {
	return fmt.Sprintf("%s, %s,", p.source, domain.QuoteUntrusted(p.dir, maxPathShown))
}

// judge sets the problem of a place whose folder is not absolute, or that
// tools refuses: it lies in or is reached through a folder agents can
// write, or where its path leads cannot be told.
func (p *place) judge(tools *toolpath.Tools) {
	switch {
	case p.problem != "":
	case !filepath.IsAbs(p.dir):
		p.problem = fmt.Sprintf("%s is not an absolute path", p.named())
	default:
		if err := tools.Check(p.dir); err != nil {
			p.problem = fmt.Sprintf("%s is refused: %s", p.named(), folderReason(err))
		}
	}
}

// folderReason is why tools.Check refused a folder: toolpath's own words
// speak of a program, so a path that leads through a folder agents can
// write is told here.
func folderReason(err error) string {
	var writable *toolpath.WritableError
	if !errors.As(err, &writable) {
		return err.Error()
	}
	return fmt.Sprintf("its path leads through %s, where agents can write", writable.Shown()) + writable.Because()
}

// inPrivatePlace calls keep with the folder of each usable private place in
// turn, until keep keeps what it keeps there, and returns that folder. When
// none can be used, the error names each place, why it could not be used,
// and what to set.
func inPrivatePlace(tools *toolpath.Tools, keep func(dir string) error) (string, error) {
	var problems []string
	for _, p := range privatePlaces() {
		p.judge(tools)
		if p.problem == "" {
			err := keep(p.dir)
			if err == nil {
				return p.dir, nil
			}
			p.problem = fmt.Sprintf("%s cannot be used: %v", p.named(), err)
		}
		problems = append(problems, p.problem)
	}
	return "", fmt.Errorf("millennium runs TypeScript only from its own copy, which it keeps, with the scripts node runs and tsc's build-info files, "+
		"in a private place, never in the repository or a temporary folder, and no private place can be used: %s; "+
		"set CLAUDE_PLUGIN_DATA (Claude Code sets it for the plugin's hooks), or the user cache directory (%s), to a folder outside the repository that you can write",
		strings.Join(problems, "; "), cacheSetting(runtime.GOOS))
}

// cacheSetting says where the user cache directory is on goos, as
// os.UserCacheDir finds it.
func cacheSetting(goos string) string {
	switch goos {
	case "windows":
		return "%LocalAppData%"
	case "darwin":
		return "$HOME/Library/Caches"
	default:
		return "$XDG_CACHE_HOME, or $HOME/.cache when that is not set"
	}
}

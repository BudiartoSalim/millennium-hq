package gitrepo

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// A diff against the working tree reads stat-dirty files through the clean
// or process filter that .gitattributes assigns them, and git runs the
// program the config names for that filter. The engine cannot refuse every
// repository with a filter (git-lfs, nbstripout, git-crypt), so it lists
// the drivers the config defines and gives each an empty command: a filtered
// file is then read as it is on disk, and may show as changed with every
// line new, which costs noise, never a missed change. Only the two
// working-tree diffs need this; every other call reads objects alone.

const (
	// filterPattern selects the filter drivers' keys. git matches it
	// against keys with the section lower-cased.
	filterPattern = `^filter\.`
	// maxConfigList bounds the listing: a repository decides its size.
	maxConfigList = 1 << 20
	// maxFilterDrivers, maxDriverName and maxNeutralisingEnv bound the
	// overrides. Each driver adds four variables holding its name to the
	// environment of both working-tree diffs, and a system limits one
	// variable (32 KiB on Windows, 128 KiB on Linux) and the arguments and
	// environment together (1 MiB on macOS): past a limit, starting git
	// fails with "argument list too long", which names no config entry.
	maxFilterDrivers   = 100
	maxDriverName      = 1 << 10
	maxNeutralisingEnv = 64 << 10
)

// configEntry is one entry of `git config --null` output. A key set
// without "=" has no value, which git reads as true.
type configEntry struct {
	key, value string
	hasValue   bool
}

// listedConfig reads the output and error of `git config --null
// --get-regexp`, which exits 1, printing nothing, when no key matches.
func listedConfig(out []byte, err error) ([]configEntry, error) {
	var gitErr *gitError
	var exitErr *exec.ExitError
	if errors.As(err, &gitErr) && gitErr.stderr == "" && errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list the filter drivers in git's config: %w", err)
	}
	return parseConfigList(out)
}

// parseConfigList splits `git config --null` output: per entry the key, a
// newline and the value, or the key alone when it has no value, each entry
// ended by NUL. A key cannot hold a newline, so the first one ends it.
func parseConfigList(out []byte) ([]configEntry, error) {
	if len(out) == 0 {
		return nil, nil
	}
	if !bytes.HasSuffix(out, []byte{0}) {
		return nil, fmt.Errorf("git cut its config listing short: %q does not end with NUL", out)
	}
	var entries []configEntry
	for _, field := range strings.Split(string(out[:len(out)-1]), "\x00") {
		key, value, hasValue := strings.Cut(field, "\n")
		entries = append(entries, configEntry{key: key, value: value, hasValue: hasValue})
	}
	return entries, nil
}

// filterDrivers names the drivers of the listing's filter.<driver>.<variable>
// keys, each once, in the order listed. A driver's name runs from the first
// dot to the last, as git splits keys, so it may hold dots, "=" or a leading
// "-". A filter key without a driver blocks: what it would mean cannot be
// told apart from a listing misread. So does a name too long to pass.
func filterDrivers(entries []configEntry) ([]string, error) {
	var drivers []string
	seen := map[string]bool{}
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.key, "filter.")
		if !ok {
			continue
		}
		last := strings.LastIndex(rest, ".")
		if last < 0 {
			return nil, fmt.Errorf("git's config sets %q, which names no filter driver (filter.<driver>.<setting>); remove it from the config", e.key)
		}
		name := rest[:last]
		if len(name) > maxDriverName {
			return nil, fmt.Errorf("git's config sets %.64q..., whose filter driver's name is %d bytes long, more than the %d the engine can neutralise; remove it from the config", e.key, len(name), maxDriverName)
		}
		if !seen[name] {
			seen[name] = true
			drivers = append(drivers, name)
		}
	}
	if len(drivers) > maxFilterDrivers {
		return nil, fmt.Errorf("git's config defines %d filter drivers, more than the %d the engine neutralises; remove the ones the repository does not use", len(drivers), maxFilterDrivers)
	}
	return drivers, nil
}

// neutralisingEnv gives every driver empty clean, smudge and process
// commands, and required=false, so git neither runs a program nor fails
// for want of one. It uses GIT_CONFIG_COUNT, KEY_n and VALUE_n, after the
// entries the environment already holds (inherited, a count), as `-c`
// would split a driver name holding "=" at it and set another key.
func neutralisingEnv(inherited string, drivers []string) ([]string, error) {
	start := 0
	if inherited != "" {
		n, err := strconv.Atoi(inherited)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("GIT_CONFIG_COUNT is %q, which is not a count of config entries; fix or unset it", inherited)
		}
		start = n
	}
	var env []string
	size := 0
	n := start
	for _, driver := range drivers {
		for _, setting := range [][2]string{{"clean", ""}, {"smudge", ""}, {"process", ""}, {"required", "false"}} {
			key := fmt.Sprintf("GIT_CONFIG_KEY_%d=filter.%s.%s", n, driver, setting[0])
			value := fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, setting[1])
			env = append(env, key, value)
			size += len(key) + len(value)
			n++
		}
	}
	if size > maxNeutralisingEnv {
		return nil, fmt.Errorf("the %d filter drivers git's config defines need %d bytes of overrides in git's environment, more than the %d the engine passes; remove the ones the repository does not use, or shorten their names", len(drivers), size, maxNeutralisingEnv)
	}
	if n == start {
		return nil, nil
	}
	return append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", n)), nil
}

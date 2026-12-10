package domain

import (
	"slices"
	"strings"
)

// The provable reading forms of `git config` (AC-9, SR-13). git's option
// parser accepts unambiguous abbreviations of long options, their `--no-`
// forms and grouped short options, and git 2.46 added subcommands
// (`git config set`), so only whole option names from these lists pass,
// each taking as many value words as git gives it; anything else, a value
// word after the name included, may write.

// configOrder is where a form of git config reads its options.
type configOrder string

const (
	// optionsBeforeNames: without a subcommand, git config stops reading
	// options at the first name, and every word after it is a name, a
	// value or a value pattern, an option's spelling included: `git config
	// core.hooksPath x --get` sets core.hooksPath (SEC-1).
	optionsBeforeNames configOrder = "before-names"
	// optionsAnywhere: git 2.46's subcommands read options among their
	// names, up to a `--`.
	optionsAnywhere configOrder = "anywhere"
)

// configReading are the options of `git config` that read: what they
// take no value for, and what takes the next word, or a value after `=`
// for a long one.
type configReading struct {
	order         configOrder
	flags, valued []string
	// actions are the options that choose a reading action, with the
	// least and most names (and value patterns or URLs) each reads.
	actions map[string][2]int
}

// configCommon are the options of every reading form: where config is
// read from, how values are typed, and how they are printed.
var configCommon = configReading{
	order: optionsAnywhere,
	flags: []string{
		"--global", "--system", "--local", "--worktree", "--bool", "--int", "--bool-or-int", "--path",
		"--expiry-date", "-z", "--null", "--name-only", "--show-origin", "--show-scope", "--includes",
	},
	valued: []string{"-f", "--file", "--blob", "--type"},
}

// configLegacy is how git config reads options without a subcommand: the
// reading actions, and with none one name, read as with --get.
var configLegacy = configReading{
	order:  optionsBeforeNames,
	flags:  slices.Concat(configCommon.flags, []string{"--fixed-value"}),
	valued: slices.Concat(configCommon.valued, []string{"--default"}),
	actions: map[string][2]int{
		"--get": {1, 2}, "--get-all": {1, 2}, "--get-regexp": {1, 2}, "--get-urlmatch": {2, 2},
		"--get-color": {1, 2}, "--get-colorbool": {1, 2}, "--list": {0, 0}, "-l": {0, 0},
	},
}

// configSubcommands are git 2.46's subcommands of git config that read,
// with their options and the names each reads.
var configSubcommands = map[string]struct {
	options configReading
	names   int
}{
	"get": {configReading{
		order:  optionsAnywhere,
		flags:  slices.Concat(configCommon.flags, []string{"--all", "--regexp", "--fixed-value"}),
		valued: slices.Concat(configCommon.valued, []string{"--default", "--value", "--url"}),
	}, 1},
	"list": {configCommon, 0},
}

// configCommands are every subcommand of git config, the writing ones
// included: git 2.46 may read one where an older git read a name.
var configCommands = []string{"get", "list", "set", "unset", "rename-section", "remove-section", "edit"}

// maxConfigReadWords bounds the words after `git config` that a reading
// form may have. One has a few options and at most two names, so the
// bound refuses no real read; it keeps the work for each git config
// among a simple command's words constant, where `git-config -f
// git-config -f …` would have each read every word after it (PERF-1).
const maxConfigReadWords = 32

// readsConfig reports whether `git config`, with args, provably only
// reads: `-h` among its options, which prints git's usage; a reading
// subcommand with its options and names; or without one the reading
// options with one reading action and its names, or at most one name and
// no action (with none, git prints its usage). A first name that is a
// subcommand git 2.46 may run is no name.
func readsConfig(args []string) bool {
	if len(args) > maxConfigReadWords {
		return false
	}
	if len(args) > 0 {
		if sub, ok := configSubcommands[args[0]]; ok {
			read := sub.options.read(args[1:])
			return read.help || (read.ok && read.action == "" && len(read.names) == sub.names)
		}
	}
	read := configLegacy.read(args)
	least, most := 0, 1
	if read.action != "" {
		least, most = configLegacy.actions[read.action][0], configLegacy.actions[read.action][1]
	}
	firstIsCommand := len(read.names) > 0 && slices.Contains(configCommands, read.names[0])
	return read.help || (read.ok && !firstIsCommand && len(read.names) >= least && len(read.names) <= most)
}

// configRead is what reading git config's args found: the names, which
// are the words that are no option or option value, and every word after
// `--`; the reading action; help, when `-h` stands among the options; and
// ok, false when an option is not one of the reading's, an option that
// takes a value has none or an unsafe one (see isConfigValue), or there is
// more than one action.
type configRead struct {
	names    []string
	action   string
	help, ok bool
}

// read reads args as git config's, its options where r.order says.
func (r configReading) read(args []string) configRead {
	var read configRead
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return read.withNames(args[i+1:])
		case arg == "-h":
			return configRead{help: true, ok: true}
		case len(arg) < 2 || arg[0] != '-':
			if r.order == optionsBeforeNames {
				return read.withNames(args[i:])
			}
			read.names = append(read.names, arg)
		default:
			values, ok := r.readOption(arg, &read)
			if !ok || (values > 0 && (i+1 >= len(args) || !isConfigValue(args[i+1]))) {
				return configRead{}
			}
			i += values
		}
	}
	read.ok = true
	return read
}

// withNames is read, complete, with names added.
func (read configRead) withNames(names []string) configRead {
	read.names = append(read.names, names...)
	read.ok = true
	return read
}

// readOption reads arg, an option, into read: whether it is one of r,
// and how many words after it are its value. A second action is not.
func (r configReading) readOption(arg string, read *configRead) (int, bool) {
	switch {
	case r.isAction(arg):
		ok := read.action == ""
		read.action = arg
		return 0, ok
	case slices.Contains(r.valued, arg):
		return 1, true
	}
	return 0, r.option(arg)
}

// isConfigValue reports whether word may be the value of an option that
// takes the next word: it starts with no dash, and is no subcommand. git
// 2.46 looks for a subcommand in a first pass that does not know which
// options take a value, so it may read the value of one spelled as a
// subcommand as that subcommand (`git config --file unset a.b`).
func isConfigValue(word string) bool {
	return !strings.HasPrefix(word, "-") && !slices.Contains(configCommands, word)
}

// isAction reports whether arg is one of r's reading actions.
func (r configReading) isAction(arg string) bool {
	_, ok := r.actions[arg]
	return ok
}

// option reports whether arg, an option, is a flag of r, or a long valued
// option of r with its value after `=`.
func (r configReading) option(arg string) bool {
	name, _, hasValue := strings.Cut(arg, "=")
	if hasValue {
		return strings.HasPrefix(name, "--") && slices.Contains(r.valued, name)
	}
	return slices.Contains(r.flags, arg)
}

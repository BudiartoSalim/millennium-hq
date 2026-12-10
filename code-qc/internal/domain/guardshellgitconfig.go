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

// configReading are the options of `git config` that read: what they
// take no value for, and what takes the next word, or a value after `=`
// for a long one.
type configReading struct {
	flags, valued []string
	// actions are the options that choose a reading action, with the
	// least and most names (and value patterns) each reads.
	actions map[string][2]int
}

// configCommon are the options of every reading form: where config is
// read from, how values are typed, and how they are printed.
var configCommon = configReading{
	flags: []string{
		"--global", "--system", "--local", "--worktree", "--bool", "--int", "--bool-or-int", "--path",
		"--expiry-date", "-z", "--null", "--name-only", "--show-origin", "--show-scope", "--includes",
	},
	valued: []string{"-f", "--file", "--blob", "--type"},
}

// configLegacy is how git config reads options without a subcommand: the
// reading actions, and with none one name, read as with --get.
var configLegacy = configReading{
	flags:  slices.Concat(configCommon.flags, []string{"--fixed-value"}),
	valued: slices.Concat(configCommon.valued, []string{"--default"}),
	actions: map[string][2]int{
		"--get": {1, 2}, "--get-all": {1, 2}, "--get-regexp": {1, 2}, "--list": {0, 0}, "-l": {0, 0},
	},
}

// configSubcommands are git 2.46's subcommands of git config that read,
// with their options and the names each reads.
var configSubcommands = map[string]struct {
	options configReading
	names   int
}{
	"get": {configReading{
		flags:  slices.Concat(configCommon.flags, []string{"--all", "--regexp", "--fixed-value"}),
		valued: slices.Concat(configCommon.valued, []string{"--default", "--value", "--url"}),
	}, 1},
	"list": {configCommon, 0},
}

// configCommands are every subcommand of git config, the writing ones
// included: git 2.46 may read one where an older git read a name.
var configCommands = []string{"get", "list", "set", "unset", "rename-section", "remove-section", "edit"}

// readsConfig reports whether `git config`, with args, provably only
// reads: a reading subcommand with its options and names, or without one
// the reading options with one reading action and its names, or at most
// one name and no action (with none, git prints its usage). A first name
// that is a subcommand git 2.46 may run is no name.
func readsConfig(args []string) bool {
	if len(args) > 0 {
		if sub, ok := configSubcommands[args[0]]; ok {
			names, action, ok := sub.options.split(args[1:])
			return ok && action == "" && len(names) == sub.names
		}
	}
	names, action, ok := configLegacy.split(args)
	least, most := 0, 1
	if action != "" {
		least, most = configLegacy.actions[action][0], configLegacy.actions[action][1]
	}
	firstIsCommand := len(names) > 0 && slices.Contains(configCommands, names[0])
	return ok && !firstIsCommand && len(names) >= least && len(names) <= most
}

// split reads args as git config's: the names, which are the words that
// are no option or option value, and every word after `--`; the reading
// action; and false when an option is not one of r, an option that takes
// a value has none or one that starts with a dash, or there is more than
// one action.
func (r configReading) split(args []string) (names []string, action string, ok bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return append(names, args[i+1:]...), action, true
		case len(arg) < 2 || arg[0] != '-':
			names = append(names, arg)
		case r.isAction(arg):
			if action != "" {
				return nil, "", false
			}
			action = arg
		case slices.Contains(r.valued, arg):
			i++
			if i >= len(args) || strings.HasPrefix(args[i], "-") {
				return nil, "", false
			}
		case !r.option(arg):
			return nil, "", false
		}
	}
	return names, action, true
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

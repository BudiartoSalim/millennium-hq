package tsrelease

import (
	"context"
	_ "embed"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"millennium-code-qc/internal/infrastructure/toolpath"
)

// guard is the JavaScript that comes before every script node runs here:
// it defines allowModule, and lets node load no other module than Node's
// own and those allowed.
//
//go:embed scripts/guard.js
var guard string

// tscScript runs tsc from a copy.
//
//go:embed scripts/tsc.js
var tscScript string

// unsetForNode are the variables node never gets: NODE_OPTIONS and
// NODE_PATH would make it load other code, NODE_ENV=development makes a
// compiler load source-map-support, TS_ETW_MODULE_PATH makes TypeScript 4
// load the module it names, and NODE_DISABLE_COMPILE_CACHE is set to 1, so
// that no compile cache, which lies in the temporary directory, feeds node
// code it did not read from the copy.
var unsetForNode = []string{"NODE_OPTIONS", "NODE_PATH", "NODE_ENV", "TS_ETW_MODULE_PATH", "NODE_DISABLE_COMPILE_CACHE"}

// heapSize is a NODE_OPTIONS entry that only sizes node's heap, which a
// large project may need; it is passed on as an argument.
var heapSize = regexp.MustCompile(`^--max-old-space-size=[0-9]{1,9}$`)

// NodeCommand is the command that runs script, after the guard, with the
// trusted node of tools in dir, with args after it (process.argv[1] on).
// script may call allowModule(file) before it loads a file of a copy. Only
// the guard and the runner are on the command line; the script is in a
// file placeScript keeps, checked now and by node before it runs.
func NodeCommand(ctx context.Context, tools *toolpath.Tools, dir, script string, args ...string) (*exec.Cmd, error) {
	file, err := placeScript(tools, []byte(script))
	if err != nil {
		return nil, err
	}
	nodeArgs := append(heapArgs(os.Getenv("NODE_OPTIONS")), "-e", guard+"\n"+runner, "--")
	nodeArgs = append(append(nodeArgs, file.args()...), args...)
	cmd, err := tools.Command(ctx, dir, "node", nodeArgs...)
	if err != nil {
		return nil, errors.Join(err, file.remove())
	}
	cmd.Env = nodeEnv(cmd.Env, runtime.GOOS)
	return cmd, nil
}

// Command is the command that runs tsc from the copy, with args, in dir,
// once the copy is checked (see Ready).
func (c *Compiler) Command(ctx context.Context, dir string, args ...string) (*exec.Cmd, error) {
	if err := c.Ready(); err != nil {
		return nil, err
	}
	return NodeCommand(ctx, c.owner.tools, dir, tscScript, append([]string{c.Tsc()}, args...)...)
}

// heapArgs are the arguments that keep the heap size options, a NODE_OPTIONS
// value, sets: the last plain --max-old-space-size=<n>, if any.
func heapArgs(options string) []string {
	fields := strings.Fields(options)
	for i := len(fields) - 1; i >= 0; i-- {
		if heapSize.MatchString(fields[i]) {
			return []string{fields[i]}
		}
	}
	return nil
}

// nodeEnv is environ without the variables in unsetForNode, compared as
// goos compares names, and with NODE_DISABLE_COMPILE_CACHE=1.
func nodeEnv(environ []string, goos string) []string {
	env := slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.ContainsFunc(unsetForNode, func(unset string) bool {
			return name == unset || goos == "windows" && strings.EqualFold(name, unset)
		})
	})
	return append(env, "NODE_DISABLE_COMPILE_CACHE=1")
}

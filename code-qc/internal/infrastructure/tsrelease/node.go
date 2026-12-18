package tsrelease

import (
	"context"
	_ "embed"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"millennium-code-qc/internal/infrastructure/starter"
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
// compiler load source-map-support, and TS_ETW_MODULE_PATH makes
// TypeScript 4 load the module it names. Node's compile cache stays off:
// NODE_COMPILE_CACHE and NODE_COMPILE_CACHE_PORTABLE would switch it on,
// and NODE_DISABLE_COMPILE_CACHE is set to 1. Nothing checks what a cache
// holds, so a planted entry would run as the code of a file node read
// from the copy.
var unsetForNode = []string{"NODE_OPTIONS", "NODE_PATH", "NODE_ENV", "TS_ETW_MODULE_PATH", "NODE_COMPILE_CACHE", "NODE_COMPILE_CACHE_PORTABLE", "NODE_DISABLE_COMPILE_CACHE"}

// heapSize is a NODE_OPTIONS entry that only sizes node's heap, which a
// large project may need; it is passed on as an argument.
var heapSize = regexp.MustCompile(`^--max-old-space-size=[0-9]{1,9}$`)

// NodeCommand is the command that runs script, after the guard, with the
// trusted node of tools in dir, with args after it (process.argv[1] on).
// script may call allowModule(file) before it loads a file of a copy. Only
// the guard and the runner are on the command line; the script is in a
// file placeScript keeps, checked now and by node before it runs.
func NodeCommand(ctx context.Context, tools *toolpath.Tools, dir, script string, args ...string) (*starter.Cmd, error) {
	file, err := placeScript(tools, []byte(script))
	if err != nil {
		return nil, err
	}
	nodeArgs := append(heapArgs(os.Getenv("NODE_OPTIONS")), "-e", guard+"\n"+runner, "--")
	nodeArgs = append(append(nodeArgs, file.args()...), args...)
	cmd, err := tools.Program(ctx, dir, "node", nodeArgs...)
	if err != nil {
		return nil, err
	}
	cmd.Env = nodeEnv(cmd.Env, runtime.GOOS)
	return cmd, nil
}

// Command is the command that runs tsc from the copy, with args, in dir,
// once the copy is checked (see Ready).
func (c *Compiler) Command(ctx context.Context, dir string, args ...string) (*starter.Cmd, error) {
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
	env := toolpath.WithoutVariables(environ, goos, func(name string) bool { return slices.Contains(unsetForNode, name) })
	return append(env, "NODE_DISABLE_COMPILE_CACHE=1")
}

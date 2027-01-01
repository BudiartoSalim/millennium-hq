// Package cli is the command-line delivery: it parses arguments, calls the
// use-cases and renders reports.
//
// Exit status is 0 only for a pass (or a repository that is not opted in).
// Every other outcome, usage and internal errors included, exits 2: the code
// Claude Code hooks treat as blocking, and non-zero for any other caller.
// Exit 1 is never used because Claude Code treats it as a non-blocking error.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

const (
	exitPass    = 0
	exitBlocked = 2
)

const usageText = `millennium-code-qc: the code quality engine of the millennium plugin.

Usage:
  millennium-code-qc gate [--base REV] [--require-config] [--proposal FILE] [--tier fast|full] [--format text|json]
      Check the changes against REV (default HEAD). Hooks run the fast tier;
      the full tier, the default, also runs the tests and measures coverage.
      With --proposal, against the config a proposal would apply.
  millennium-code-qc audit [--path PATH] [--proposal FILE] [--tier fast|full] [--format text|json]
      Check all existing code, or only PATH, against the full rules; with
      --proposal, against the config a proposal would apply.
  millennium-code-qc discover [--format text|json]
      Find the modules, languages and fitting conventions of a repository
      without a config, and draft a proposal for it.
  millennium-code-qc scope --base REV --allow PATTERN [--allow PATTERN ...]
      Check that a branch changes only its work package's paths, and no
      protected path or acceptance test. The tech lead runs it before merging.
  millennium-code-qc hook
      Handle a Claude Code hook event read from stdin (the plugin's hooks).
  millennium-code-qc stats [--project PATH] [--days N] [--format text|json]
      Report what the engine measured: gate runs, tool calls, subagent
      runs and token usage, aggregated by kind, per gate and in token
      totals. Text goes to stderr, JSON to stdout.
  millennium-code-qc config validate
      Validate .millennium/config.json.
  millennium-code-qc config apply [--local] [--confirm DIGEST] [PROPOSAL]
      Apply a proposal (default millennium.proposal.json) after showing what it
      changes and loosens. Only you run it: it asks you to confirm.
  millennium-code-qc config export [--local]
      Print the config as a proposal, to back it up or move it.
  millennium-code-qc config explain PATH
      Show which component, layers and limits apply to PATH.
  millennium-code-qc convention list [--local]
      List the convention packs: built in, and the project's own.
  millennium-code-qc convention show [--local] NAME
      Show a convention's rules, limits and guide.
  millennium-code-qc convention new [--local] [--from PACK] NAME
      Draft a new convention, copied from PACK (default clean-architecture),
      in millennium.proposal/conventions/NAME, to edit and propose.
  millennium-code-qc version

Paths are relative to the current directory. Exit status is 0 only when the
check passes or the repository is not opted in; every other outcome, errors
included, exits 2.
`

// GateRunner runs the gates over a change; usecase.RunGates implements it.
type GateRunner interface {
	Execute(ctx context.Context, in usecase.RunGatesInput) (domain.Report, error)
}

// AuditRunner runs the gates over existing code; usecase.RunAudit implements it.
type AuditRunner interface {
	Execute(ctx context.Context, in usecase.AuditInput) (domain.Report, error)
}

// ConfigLoader loads the project config; usecase.LoadConfig implements it.
type ConfigLoader interface {
	Execute(ctx context.Context) (domain.Config, bool, error)
}

// Explainer explains which rules apply to a file; usecase.ExplainFile
// implements it.
type Explainer interface {
	Execute(ctx context.Context, path string) (usecase.Explanation, error)
}

// ToolGuard decides an agent's tool call; usecase.GuardToolCall implements it.
type ToolGuard interface {
	Execute(ctx context.Context, call domain.ToolCall) domain.GuardDecision
}

// StopChecker runs the gates a Stop runs; usecase.StopCheck implements it.
type StopChecker interface {
	Execute(ctx context.Context) (domain.Report, error)
}

// StopCounter counts an agent's Stops in a row; usecase.StopAttempts
// implements it.
type StopCounter interface {
	Begin(key string) *usecase.StopCount
}

// ScopeChecker checks a branch against its work package; usecase.CheckScope
// implements it.
type ScopeChecker interface {
	Execute(ctx context.Context, in usecase.ScopeInput) (domain.Report, error)
}

// ConfigApplier validates, applies and exports configs; usecase.ApplyConfig
// implements it.
type ConfigApplier interface {
	Prepare(proposal []byte, dir string, target usecase.ApplyTarget) (usecase.ApplyPlan, error)
	Apply(plan usecase.ApplyPlan) error
	Export(target usecase.ApplyTarget) ([]byte, error)
}

// ConventionManager lists, shows and drafts convention packs;
// usecase.Conventions implements it.
type ConventionManager interface {
	List(target usecase.ApplyTarget) ([]domain.Pack, error)
	Show(target usecase.ApplyTarget, name domain.Convention) (domain.Pack, error)
	New(target usecase.ApplyTarget, name, from domain.Convention) (usecase.Draft, error)
}

// Discoverer inspects a repository without a config; usecase.Discover
// implements it.
type Discoverer interface {
	Execute(ctx context.Context) (usecase.DiscoverResult, error)
}

// ErrNoRepository is what a DepsFactory returns outside a git repository;
// hooks then do nothing, since nothing there is opted in.
var ErrNoRepository = errors.New("not inside a git repository")

// ErrNoDirectory is what a DepsFactory returns when the directory does not
// exist; a hook then looks in its nearest existing parent.
var ErrNoDirectory = errors.New("the directory does not exist")

// Deps are what the commands call.
type Deps struct {
	Gates   GateRunner
	Audit   AuditRunner
	Config  ConfigLoader
	Explain Explainer
	Guard   ToolGuard
	Stop    StopChecker
	Scope   ScopeChecker
	Apply   ConfigApplier
	// Discover and Conventions are nil only in tests that do not need them.
	Discover    Discoverer
	Conventions ConventionManager
	// Root is the repository's absolute path.
	Root string
	// LocalConfigDir holds the local configs; no agent may write there.
	LocalConfigDir string
	// RepoPath turns a path, relative to the current directory or
	// absolute, into a repository-relative one, with symlinks resolved; an
	// absolute path needs no current directory. A path outside the
	// repository is an error.
	RepoPath func(arg string) (string, error)
	// OtherWorktrees lists the absolute roots of the repository's other
	// working trees, the main checkout and every linked worktree, Root
	// excepted; a listing it cannot read unambiguously is an error.
	OtherWorktrees func(ctx context.Context) ([]string, error)
	// ResolvePath is an absolute path, cleaned, with its symlinks resolved
	// in the longest part of it that exists; a part that exists but cannot
	// be resolved is an error. The error of a path that reaches nothing (a
	// link that leads to nothing, a part below a file, a link loop) has a
	// ReachesNothing method that reports true; any other error means that
	// what the path reaches is unknown, as when a part may not be looked at.
	ResolvePath func(abs string) (string, error)
	// ResolveLocation is where a write to protected, a protected location
	// such as `.pi/extensions` (slash-separated), in the checkout at root,
	// as ResolvePath resolves it, lands: with its links followed, one that
	// leads nowhere as it reads, since a write lands there once its target
	// exists. It is "" when nothing can be written there (a part of it is
	// a file, or it goes through more links than the OS follows), and an
	// error when where it lands is unknown.
	ResolveLocation func(root, protected string) (string, error)
	// ReadProposal reads a proposal file named on the command line,
	// bounded and strictly.
	ReadProposal func(path string) ([]byte, error)
	// Close releases what the dependencies hold, such as analyzer
	// processes; nil when there is nothing to release.
	Close func()
}

// DepsFactory builds Deps on demand for the repository containing dir ("" is
// the current directory), so commands such as version work outside a git
// repository.
type DepsFactory func(ctx context.Context, dir string) (Deps, error)

// withDeps builds the dependencies for the current directory, runs use, and
// releases them.
func (a *App) withDeps(ctx context.Context, use func(Deps) error) error {
	return a.withDepsIn(ctx, "", use)
}

func (a *App) withDepsIn(ctx context.Context, dir string, use func(Deps) error) error {
	deps, err := a.deps(ctx, dir)
	if deps.Close != nil {
		defer deps.Close()
	}
	if err != nil {
		return err
	}
	return use(deps)
}

// refuseMoved refuses an opted-in repository that git takes from somewhere
// other than where the engine found it (port.ErrMovedRepository), as the
// config does for the gates: the commands that use no config would act on
// a tree git does not check. Any other problem with the config is the
// command's own: `config apply` replaces a broken one.
func refuseMoved(ctx context.Context, deps Deps) error {
	if _, _, err := deps.Config.Execute(ctx); errors.Is(err, port.ErrMovedRepository) {
		return err
	}
	return nil
}

// App is the command-line application.
type App struct {
	version string
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	deps    DepsFactory
	// terminal reports whether stdin is an interactive terminal, where
	// `config apply` may ask for confirmation.
	terminal func() bool
	// sessions finds what a hook checks (see WithSessions).
	sessions SessionFactory
	// attempts counts Stops; it needs no repository (see stopEvent).
	attempts StopCounter
	// countAfter is how long a Stop runs, from the hook's start, before
	// it is counted, and after starts the timer that counts it then
	// (time.AfterFunc, but in tests).
	countAfter time.Duration
	after      func(d time.Duration, f func()) stopper
	// engineCommand is how an agent's shell runs the engine: the plugin's
	// launcher, which is not on PATH, or plain "millennium-code-qc" outside the
	// plugin.
	engineCommand string
	// budgets are the hooks' budgets, and reserve what each keeps for its
	// answer (hookBudgets and answerTime, but in tests).
	budgets map[string]time.Duration
	reserve time.Duration
	// killAll kills every program the engine runs and says what it
	// killed, and exit ends the engine with a status: the watchdog's,
	// when a hook's budget runs out (see watch).
	killAll func() []domain.ProgramTimeout
	exit    func(code int)
	// measurements appends the engine's measurement records; nil records
	// nothing (see record).
	measurements port.MeasurementStore
	// statsRun aggregates the measurements store for `stats`; nil reports an
	// empty store.
	statsRun StatsRunner
}

// New returns the application. Text reports go to stderr, where Claude Code
// hooks pick them up; JSON reports go to stdout; hook events arrive on stdin.
func New(version string, stdin io.Reader, stdout, stderr io.Writer, deps DepsFactory) *App {
	return &App{version: version, stdin: stdin, stdout: stdout, stderr: stderr, deps: deps, terminal: func() bool { return isTerminal(stdin) },
		budgets: hookBudgets, reserve: answerTime, killAll: func() []domain.ProgramTimeout { return nil }, exit: func(int) {},
		countAfter: countAfter, after: afterFunc}
}

// countAfter is how long a Stop runs before it is counted (SR-22f, U-29):
// past it, the harness may kill the hook or its budget run out before it
// answers, and such Stops must still escalate; a Stop that passes sooner
// writes nothing.
const countAfter = 10 * time.Second

// stopper stops a timer, as *time.Timer does.
type stopper interface{ Stop() bool }

// afterFunc is time.AfterFunc. Its timer runs on the monotonic clock.
func afterFunc(d time.Duration, f func()) stopper { return time.AfterFunc(d, f) }

// WithEngineCommand sets how agents' shells run the engine, which the
// session context names.
func (a *App) WithEngineCommand(command string) *App {
	a.engineCommand = command
	return a
}

// WithWatchdog sets what a hook's watchdog does at the budget: killAll
// kills every program the engine runs and says what it killed, and exit
// ends the engine with the answer's status. Without them the watchdog
// kills nothing and leaves the exit to the hook, which ends once its work
// does.
func (a *App) WithWatchdog(killAll func() []domain.ProgramTimeout, exit func(code int)) *App {
	a.killAll, a.exit = killAll, exit
	return a
}

// WithStopAttempts sets where the Stop hooks count an agent's Stops. A
// Stop is blocked without one.
func (a *App) WithStopAttempts(attempts StopCounter) *App {
	a.attempts = attempts
	return a
}

// WithMeasurements sets where the engine records its measurements: gate
// runs, tool calls, subagent runs and token usage. Without it, nothing is
// recorded.
func (a *App) WithMeasurements(store port.MeasurementStore) *App {
	a.measurements = store
	return a
}

// WithStats sets what `stats` aggregates. Without it, `stats` reports an
// empty store.
func (a *App) WithStats(stats StatsRunner) *App {
	a.statsRun = stats
	return a
}

// isTerminal reports whether r is a character device, such as a terminal.
// /dev/null is one too, but a confirmation read from it gets no "yes".
func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// Run executes the command in args and returns the exit status.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.stderr, usageText)
		return exitBlocked
	}
	switch args[0] {
	case "gate":
		return a.gate(ctx, args[1:])
	case "audit":
		return a.audit(ctx, args[1:])
	case "scope":
		return a.scope(ctx, args[1:])
	case "discover":
		return a.discover(ctx, args[1:])
	case "hook":
		return a.hook(ctx)
	case "stats":
		return a.stats(ctx, args[1:])
	case "config":
		return a.config(ctx, args[1:])
	case "convention":
		return a.convention(ctx, args[1:])
	case "version":
		fmt.Fprintln(a.stdout, "millennium-code-qc", a.version)
		return exitPass
	case "help", "-h", "--help":
		fmt.Fprint(a.stdout, usageText)
		return exitPass
	}
	fmt.Fprintf(a.stderr, "millennium-code-qc: unknown command %q\n\n%s", args[0], usageText)
	return exitBlocked
}

func (a *App) gate(ctx context.Context, args []string) int {
	flags := a.flagSet("gate")
	base := flags.String("base", "", "revision to compare the working tree against (default HEAD)")
	requireConfig := flags.Bool("require-config", false, "block when the repository has no config")
	proposal := flags.String("proposal", "", "gate against the config in this proposal instead of the repository's")
	formatName := flags.String("format", "text", "report format: text or json")
	tierName := flags.String("tier", "full", "fast (hooks: no test runs) or full (also runs the tests and measures coverage)")
	render, ok := a.parse(flags, args, formatName, "changed files")
	if !ok || !a.valuesGiven(flags, "base", "proposal") {
		return exitBlocked
	}
	tier, ok := a.tier(*tierName)
	if !ok {
		return exitBlocked
	}
	in := usecase.RunGatesInput{Base: *base, Config: usecase.ConfigOptional, Tier: tier}
	if *requireConfig {
		in.Config = usecase.ConfigRequired
	}
	var report domain.Report
	err := a.withDeps(ctx, func(deps Deps) (err error) {
		if in.Proposed, err = proposedConfig(deps, *proposal); err != nil {
			return err
		}
		report, err = deps.Gates.Execute(ctx, in)
		if err == nil {
			a.recordGateRun(report, harnessCLI, "", boundedString(deps.Root, maxPathBytes), tier)
		}
		return err
	})
	return render.outcome(report, err)
}

func (a *App) audit(ctx context.Context, args []string) int {
	flags := a.flagSet("audit")
	pathArg := flags.String("path", "", "directory or file to audit, relative to the current directory (default: everything)")
	proposal := flags.String("proposal", "", "audit against the config in this proposal instead of the repository's")
	formatName := flags.String("format", "text", "report format: text or json")
	tierName := flags.String("tier", "full", "fast (no test runs) or full")
	render, ok := a.parse(flags, args, formatName, "audited files")
	if !ok || !a.valuesGiven(flags, "path", "proposal") {
		return exitBlocked
	}
	tier, ok := a.tier(*tierName)
	if !ok {
		return exitBlocked
	}
	var report domain.Report
	err := a.withDeps(ctx, func(deps Deps) (err error) {
		in := usecase.AuditInput{Tier: tier}
		if *pathArg != "" {
			if in.Path, err = deps.RepoPath(*pathArg); err != nil {
				return err
			}
		}
		if in.Proposed, err = proposedConfig(deps, *proposal); err != nil {
			return err
		}
		report, err = deps.Audit.Execute(ctx, in)
		return err
	})
	return render.outcome(report, err)
}

func (a *App) tier(name string) (domain.Tier, bool) {
	tier := domain.Tier(name)
	if !slices.Contains(domain.Tiers(), tier) {
		fmt.Fprintf(a.stderr, "millennium-code-qc: unknown tier %q: use fast or full\n", name)
		return "", false
	}
	return tier, true
}

// valuesGiven refuses any of the named flags given with an empty value,
// such as --base "$BASE" with BASE unset, which would otherwise read as the
// flag left out and check something else than asked.
func (a *App) valuesGiven(flags *flag.FlagSet, names ...string) bool {
	given := true
	flags.Visit(func(f *flag.Flag) {
		if slices.Contains(names, f.Name) && f.Value.String() == "" {
			fmt.Fprintf(a.stderr, "millennium-code-qc: --%s needs a value\n", f.Name)
			given = false
		}
	})
	return given
}

func (a *App) flagSet(name string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(a.stderr)
	return flags
}

// parseFlags parses the flags and refuses stray arguments, the first half
// of every command's parse; the commands that pick a renderer or a report
// writer build on it (MR-3).
func (a *App) parseFlags(flags *flag.FlagSet, args []string) bool {
	if err := flags.Parse(args); err != nil {
		return false
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(a.stderr, "millennium-code-qc: unexpected argument %q\n", flags.Arg(0))
		return false
	}
	return true
}

// parse reads the flags, refuses stray arguments and picks the renderer.
func (a *App) parse(flags *flag.FlagSet, args []string, formatName *string, filesLabel string) (renderer, bool) {
	if !a.parseFlags(flags, args) {
		return renderer{}, false
	}
	render, err := rendererFor(*formatName, a.stdout, a.stderr, filesLabel)
	if err != nil {
		fmt.Fprintf(a.stderr, "millennium-code-qc: %v\n", err)
		return renderer{}, false
	}
	return render, true
}

func (a *App) config(ctx context.Context, args []string) int {
	switch {
	case len(args) == 1 && args[0] == "validate":
		return a.validateConfig(ctx)
	case len(args) == 2 && args[0] == "explain":
		return a.explain(ctx, args[1])
	case len(args) >= 1 && args[0] == "apply":
		return a.applyConfig(ctx, args[1:])
	case len(args) >= 1 && args[0] == "export":
		return a.exportConfig(ctx, args[1:])
	}
	fmt.Fprint(a.stderr, usageText)
	return exitBlocked
}

func (a *App) validateConfig(ctx context.Context) int {
	err := a.withDeps(ctx, func(deps Deps) error {
		_, enabled, err := deps.Config.Execute(ctx)
		if err == nil && !enabled {
			err = errors.New("no " + domain.ConfigPath + " in this repository")
		}
		return err
	})
	if err != nil {
		fmt.Fprintf(a.stderr, "millennium-code-qc: %v\n", err)
		return exitBlocked
	}
	fmt.Fprintf(a.stdout, "millennium-code-qc: %s is valid\n", domain.ConfigPath)
	return exitPass
}

func (a *App) explain(ctx context.Context, arg string) int {
	var explanation usecase.Explanation
	err := a.withDeps(ctx, func(deps Deps) error {
		path, err := deps.RepoPath(arg)
		if err != nil {
			return err
		}
		explanation, err = deps.Explain.Execute(ctx, path)
		return err
	})
	if err != nil {
		fmt.Fprintf(a.stderr, "millennium-code-qc: %v\n", err)
		return exitBlocked
	}
	writeExplanation(a.stdout, explanation)
	return exitPass
}

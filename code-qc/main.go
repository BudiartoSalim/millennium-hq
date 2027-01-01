// Command millennium-code-qc is the code quality engine of the millennium plugin. main is the
// composition root: it builds the adapters, wires the use-cases and hands
// control to the CLI.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"millennium-code-qc/internal/application/gate"
	"millennium-code-qc/internal/application/port"
	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/analysiscache"
	"millennium-code-qc/internal/infrastructure/approvals"
	"millennium-code-qc/internal/infrastructure/buildtools"
	"millennium-code-qc/internal/infrastructure/configfile"
	"millennium-code-qc/internal/infrastructure/gitrepo"
	"millennium-code-qc/internal/infrastructure/goanalyzer"
	"millennium-code-qc/internal/infrastructure/goenv"
	"millennium-code-qc/internal/infrastructure/helperanalyzer"
	"millennium-code-qc/internal/infrastructure/manifests"
	"millennium-code-qc/internal/infrastructure/measurements"
	"millennium-code-qc/internal/infrastructure/packs"
	"millennium-code-qc/internal/infrastructure/projectfiles"
	"millennium-code-qc/internal/infrastructure/registry"
	"millennium-code-qc/internal/infrastructure/shellanalyzer"
	"millennium-code-qc/internal/infrastructure/shelltools"
	"millennium-code-qc/internal/infrastructure/starter"
	"millennium-code-qc/internal/infrastructure/statestore"
	"millennium-code-qc/internal/infrastructure/testrunner"
	"millennium-code-qc/internal/infrastructure/toolpath"
	"millennium-code-qc/internal/infrastructure/tsrelease"
	"millennium-code-qc/internal/interface/cli"
)

// version is set by release builds with -ldflags "-X main.version=<tag>".
var version = "dev"

func main() {
	// A closed terminal (SIGHUP) ends the engine as SIGTERM does: the hook
	// still answers, and no program outlives it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	code := newApp(os.Stdin, os.Stdout, os.Stderr, os.Exit).Run(ctx, os.Args[1:])
	stop()
	// No program outlives the engine, after SIGINT, SIGTERM or SIGHUP too
	// (SR-22c).
	_ = starter.KillAll() // what it killed is no longer anyone's answer
	os.Exit(code)
}

// newApp builds the application: the commands over the dependencies of the
// repository each runs in, the hooks over those of each repository their
// session checks, the Stop counter, and the hooks' watchdog, which kills
// every program the starter started and ends the engine with exit
// (SR-22a).
func newApp(stdin io.Reader, stdout, stderr io.Writer, exit func(code int)) *cli.App {
	private := statestore.PrivateLocations()
	attempts := usecase.NewStopAttempts(statestore.New(private.State, private.Place))
	measurementStore := measurements.New(private.Measurements, private.MeasurementsPlace)
	return cli.New(version, stdin, stdout, stderr, buildDeps).WithSessions(buildSession).WithStopAttempts(attempts).
		WithMeasurements(measurementStore).WithStats(usecase.NewStats(measurementStore)).
		WithWatchdog(starter.KillAll, exit).WithEngineCommand(engineCommand())
}

// buildDeps builds the dependencies of the repository dir lies in, the
// current directory when dir is "": what a command acts on (SR-24e).
func buildDeps(ctx context.Context, dir string) (cli.Deps, error) {
	repo, err := openRepository(ctx, dir, gitrepo.Open)
	if err != nil {
		return cli.Deps{}, err
	}
	return repositoryDeps(ctx, repo)
}

// buildSession finds the repositories a hook in cwd checks, each built
// when the hook first asks it (SR-24).
func buildSession(_ context.Context, cwd string) (cli.Session, error) {
	found, err := gitrepo.FindSession(cwd)
	if err != nil {
		return cli.Session{}, err
	}
	session := cli.Session{Problem: found.Problem(), Outside: found.Outside(), OwnRoot: found.OwnRoot(), Source: found.ProjectSource()}
	for i, root := range found.ProjectRoots() {
		session.Project = append(session.Project, cli.SessionRepository{Root: root, Role: found.ProjectRole(i), Open: func(ctx context.Context) (cli.Deps, error) {
			return openedDeps(ctx, root, func(ctx context.Context, _ string) (*gitrepo.Repository, error) { return found.OpenProject(ctx, i) })
		}})
	}
	if found.OwnRepository() {
		session.Own = func(ctx context.Context, dir string) (cli.Deps, error) { return openedDeps(ctx, dir, found.OpenOwn) }
	}
	return session, nil
}

// openedDeps builds the dependencies of the repository open opens for dir.
func openedDeps(ctx context.Context, dir string, open func(context.Context, string) (*gitrepo.Repository, error)) (cli.Deps, error) {
	repo, err := openRepository(ctx, dir, open)
	if err != nil {
		return cli.Deps{}, err
	}
	return repositoryDeps(ctx, repo)
}

// repositoryDeps builds the dependencies of repo.
func repositoryDeps(ctx context.Context, repo *gitrepo.Repository) (cli.Deps, error) {
	builtinPacks, err := packs.Builtin()
	if err != nil {
		return cli.Deps{}, fmt.Errorf("load the builtin convention packs (an engine bug): %w", err)
	}
	localDir, localPath, err := localConfig(repo)
	if err != nil {
		return cli.Deps{}, err
	}
	files := configFiles(repo.Root(), localPath, builtinPacks)
	loadConfig := usecase.NewLoadConfig(files.Committed, repo).WithLocal(files.Local)
	compilers := tsrelease.New(repo.Root(), repo.Tools())
	analyzers, closeAnalyzers := newAnalyzers(ctx, repo.Root(), repo.Tools(), compilers)
	private := statestore.PrivateLocations()
	g := gates(repo, analyzers, compilers, approvals.New(files.CommittedApprovals, files.LocalApprovals), private.ReportBases)
	runGates := usecase.NewRunGates(loadConfig, repo, g)
	writer := projectfiles.New(repo.Root())
	resolver := gitrepo.NewResolver()
	return cli.Deps{
		Gates:           runGates,
		Audit:           usecase.NewRunAudit(loadConfig, repo, g),
		Config:          loadConfig,
		Explain:         usecase.NewExplainFile(loadConfig),
		Guard:           usecase.NewGuardToolCall(loadConfig),
		Stop:            usecase.NewStopCheck(runGates),
		Scope:           usecase.NewCheckScope(loadConfig, repo),
		Apply:           usecase.NewApplyConfig(configfile.Codec{}, files, writer),
		Discover:        usecase.NewDiscover(repo, repo, files.Committed),
		Conventions:     usecase.NewConventions(files.Committed, files.Local, repo, configfile.Codec{}, writer, repo.Root()),
		Root:            repo.Root(),
		LocalConfigDir:  localDir,
		RepoPath:        repo.RepoPath,
		OtherWorktrees:  repo.OtherWorktrees,
		ResolvePath:     resolver.Resolve,
		ResolveLocation: resolver.Location,
		ReadProposal:    configfile.ReadProposal,
		Close:           closeAnalyzers,
	}, nil
}

// configFiles locates the committed and local configs, with the convention
// packs and dependency approvals beside each.
func configFiles(root, localPath string, builtin []domain.Pack) usecase.ConfigFiles {
	configPath := filepath.Join(root, filepath.FromSlash(domain.ConfigPath))
	return usecase.ConfigFiles{
		Committed:          configfile.NewLoader(configPath, builtin, domain.PackProject),
		CommittedPath:      configPath,
		Local:              configfile.NewLoader(localPath, builtin, domain.PackLocal),
		LocalPath:          localPath,
		CommittedApprovals: filepath.Join(root, filepath.FromSlash(domain.ApprovalsDir)),
		LocalApprovals:     filepath.Join(filepath.Dir(localPath), "deps"),
		CommittedPacks:     configfile.PacksPath(configPath),
		LocalPacks:         configfile.PacksPath(localPath),
	}
}

// newAnalyzers builds one analyzer per language and the function that stops
// the helper processes.
// Several gates read the same files; the cache parses each version once.
func newAnalyzers(ctx context.Context, root string, tools *toolpath.Tools, compilers *tsrelease.Compilers) (map[domain.Language]port.Analyzer, func()) {
	typeScript := helperanalyzer.TypeScript(ctx, root, tools, compilers)
	python := helperanalyzer.Python(ctx, root, tools)
	analyzers := map[domain.Language]port.Analyzer{
		domain.LanguageGo:         analysiscache.Wrap(goanalyzer.New(root)),
		domain.LanguageTypeScript: analysiscache.Wrap(typeScript),
		domain.LanguagePython:     analysiscache.Wrap(python),
		domain.LanguageShell:      analysiscache.Wrap(shellanalyzer.Analyzer{}),
	}
	return analyzers, func() {
		typeScript.Close()
		python.Close()
	}
}

// openRepository opens the repository containing dir, the current directory
// when dir is empty, and reports a directory outside any repository as
// cli.ErrNoRepository and one that does not exist as cli.ErrNoDirectory.
func openRepository(ctx context.Context, dir string, open func(context.Context, string) (*gitrepo.Repository, error)) (*gitrepo.Repository, error) {
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("find working directory: %w", err)
		}
		dir = wd
	}
	repo, err := open(ctx, dir)
	switch {
	case errors.Is(err, gitrepo.ErrNotRepository):
		return nil, fmt.Errorf("%s: %w", dir, cli.ErrNoRepository)
	case errors.Is(err, gitrepo.ErrNoDirectory):
		return nil, fmt.Errorf("%s: %w", dir, cli.ErrNoDirectory)
	}
	return repo, err
}

// gates lists every gate in the order reports show them. The tools they run
// are the repository's trusted ones, but for the project's own Python. go
// vet and go test share the Go toolchains, picked once per module.
func gates(repo *gitrepo.Repository, analyzers map[domain.Language]port.Analyzer, compilers *tsrelease.Compilers, approved port.ApprovalSource, reportBases []string) []port.Gate {
	trusted := repo.Tools()
	goEnv := goenv.New(repo.Root(), trusted)
	toolchains := goenv.NewToolchains(goEnv)
	tools := buildtools.New(repo.Root(), trusted, compilers, toolchains)
	goPreflight := gate.NewGoPreflight(goEnv)
	return []port.Gate{
		gate.NewToolchain(trusted),
		gate.NewStructure(analyzers, repo),
		gate.NewShell(repo, shelltools.New(repo.Root(), trusted)),
		gate.NewHygiene(analyzers, repo),
		gate.NewBuild(tools, repo, goPreflight),
		gate.NewTests(analyzers, repo, testrunner.New(repo.Root(), toolpath.ProjectPython(), toolchains).WithReportBases(reportBases...), repo, goanalyzer.NewSources(repo.Root()), goPreflight),
		gate.NewDeps(repo, manifests.Reader{}, approved, registry.New(registry.Public()), tools, time.Now),
	}
}

// localConfig is where this repository's local config lives: a directory
// per clone, named after the hash of git's common directory so every
// worktree finds the same one, under MILLENNIUM_LOCAL_DIR or the user
// config directory. Sandboxed agents cannot write there, and the hooks deny
// their file tools too, comparing absolute paths, so the directory must be
// absolute.
func localConfig(repo *gitrepo.Repository) (base, file string, err error) {
	identity, err := repo.Identity()
	if err != nil {
		return "", "", err
	}
	base = os.Getenv("MILLENNIUM_LOCAL_DIR")
	if base != "" && !filepath.IsAbs(base) {
		return "", "", fmt.Errorf("MILLENNIUM_LOCAL_DIR is %s, which is not an absolute path; set it to one, or unset it", base)
	}
	if base == "" {
		configDir, err := os.UserConfigDir()
		if err != nil {
			return "", "", fmt.Errorf("find the user config directory for local configs: %w", err)
		}
		base = filepath.Join(configDir, "millennium", "projects")
	}
	sum := sha256.Sum256([]byte(identity))
	return base, filepath.Join(base, hex.EncodeToString(sum[:8]), "config.json"), nil
}

// engineCommand is how agents' shells reach the engine: the plugin's
// launcher, under the plugin root that Claude Code's hooks (CLAUDE_PLUGIN_ROOT)
// or millennium's pi extension (MILLENNIUM_PLUGIN_ROOT) pass in.
func engineCommand() string {
	root := os.Getenv("MILLENNIUM_PLUGIN_ROOT")
	if root == "" {
		root = os.Getenv("CLAUDE_PLUGIN_ROOT")
	}
	if root == "" {
		return "millennium-code-qc"
	}
	return "'" + strings.ReplaceAll(filepath.Join(root, "scripts", "millennium-code-qc"), "'", `'\''`) + "'"
}

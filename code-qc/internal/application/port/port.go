// Package port declares what the application core needs from the outside
// world. Adapters in infrastructure implement these interfaces; main wires
// them together.
package port

import (
	"context"
	"errors"
	"time"

	"millennium-code-qc/internal/domain"
)

// ErrConfigNotFound is returned by a ConfigSource when the repository has no
// config file at all. Any other load failure is a different error.
var ErrConfigNotFound = errors.New("config not found")

// ErrMovedRepository is wrapped by what a Repository's Supported returns
// when version control takes the repository, or its working tree, from
// somewhere other than the folder the engine found it in itself (git's
// core.worktree, GIT_DIR, GIT_WORK_TREE). Whether the repository is opted
// in is then told without its working tree: only an opted-in one is
// refused.
var ErrMovedRepository = errors.New("the repository is not where the engine found it")

// ConfigSource loads and validates the project config, resolved against
// the convention packs available to it.
type ConfigSource interface {
	Load() (domain.Config, error)
}

// PackCatalog provides the convention packs a config can name: the
// engine's own and the project's.
type PackCatalog interface {
	Packs() (domain.Catalog, error)
}

// ConfigFile is a config source backed by a file, which can also return the
// file as it is, for export, and the packs beside it.
type ConfigFile interface {
	ConfigSource
	PackCatalog
	Raw() ([]byte, error)
}

// PackFiles are a convention pack's files: pack.json and guide.md.
type PackFiles struct {
	Pack  []byte
	Guide []byte
}

// ProposedPack is a convention pack a proposal adds or replaces.
type ProposedPack struct {
	Pack  domain.Pack
	Files PackFiles
}

// Proposal is a validated change an agent drafted for the user to apply: a
// new config, convention packs, dependency approvals, or any of them
// together.
type Proposal struct {
	// Config is nil when the proposal does not change the config. It is
	// not resolved yet: its conventions may name the proposal's packs.
	Config *domain.Config
	// Canonical is the config's indented JSON, as it will be written.
	Canonical []byte
	Packs     []ProposedPack
	Approvals []domain.Approval
}

// ProposalCodec reads proposals and formats what `config apply` and
// `convention new` write.
type ProposalCodec interface {
	// ParseProposal reads a proposal; dir is where it lives, which the pack
	// folders it names are relative to.
	ParseProposal(data []byte, dir string) (Proposal, error)
	FormatProposal(config []byte) ([]byte, error)
	FormatApproval(a domain.Approval) ([]byte, error)
	FormatPack(pack domain.Pack) (PackFiles, error)
}

// ProjectWriter writes the files `config apply` manages.
type ProjectWriter interface {
	// WriteFile writes data to an absolute path.
	WriteFile(target string, data []byte) error
	MergeSettings(pluginID string) error
	SetAgentsSection(section string) error
	Ignore(pattern string) error
}

// Repository reads change sets and history from version control.
type Repository interface {
	// Changes lists files that differ between base and the working tree,
	// untracked files included, with the resolved base revision. An empty
	// base means HEAD. A changed gitlink and an untracked nested repository
	// are not files: they are listed in LeftOut, and an entry that only
	// looks like one blocks. The tracked files the index marks to hide
	// their changes from the diff (assume-unchanged, skip-worktree) are
	// listed in Hidden.
	Changes(ctx context.Context, base string) (domain.ChangeSet, error)
	// Files lists every file in the working tree that is tracked or not
	// ignored, with its gitlinks and untracked nested repositories in
	// LeftOut.
	Files(ctx context.Context) (domain.WorkingFiles, error)
	// Tracked reports whether path exists in revision rev. A repository
	// without commits tracks nothing.
	Tracked(ctx context.Context, rev, path string) (bool, error)
	// Supported reports why the repository cannot be checked safely here,
	// such as a version control tool too old for the protections Changes
	// relies on, or one that takes the repository from elsewhere (an error
	// that wraps ErrMovedRepository), or nil. Tracked works either way, so
	// whether a repository is opted in can always be told.
	Supported() error
}

// SourceReader reads file contents for analysis.
type SourceReader interface {
	// ReadWorking reads a file from the working tree.
	ReadWorking(path string) ([]byte, error)
	// ReadAt reads a file as it was in rev, reporting false when it did not
	// exist there.
	ReadAt(ctx context.Context, rev, path string) ([]byte, bool, error)
	// ChangedLines lists the lines of a modified file that differ from rev,
	// as numbered in the working tree. Callers treat added files, and every
	// file of an audit, as wholly changed instead of asking.
	ChangedLines(ctx context.Context, rev, path string) (domain.LineSet, error)
}

// ShellChecker runs the shell toolchain on one script.
type ShellChecker interface {
	// Syntax returns the script's syntax errors from the shell's own parser;
	// none means it parses.
	Syntax(ctx context.Context, path string) ([]domain.LintIssue, error)
	// Lint returns shellcheck's findings. dialect is the shell to assume for
	// a script that does not say ("" lets shellcheck decide).
	Lint(ctx context.Context, path, dialect string) ([]domain.LintIssue, error)
}

// BuildTools runs each language's own compiler, formatter and type checker.
// Directories and files are repository-relative; issues name
// repository-relative files.
type BuildTools interface {
	// Gofmt returns the files that are not gofmt-formatted.
	Gofmt(ctx context.Context, files []string) ([]string, error)
	// GoVet runs go vet on every package of the module in dir, with the
	// toolchain picked there for run, whose checks passed.
	GoVet(ctx context.Context, dir string, run domain.GoRun) ([]domain.LintIssue, error)
	// TypeCheck runs the project's own tsc --noEmit for the tsconfig in dir.
	TypeCheck(ctx context.Context, dir string) ([]domain.LintIssue, error)
	// TSConfig returns the effective tsconfig of dir, extends resolved, as
	// tsc --showConfig prints it.
	TSConfig(ctx context.Context, dir string) ([]byte, error)
	// Mypy type-checks files, run from dir so the project's mypy config
	// applies.
	Mypy(ctx context.Context, dir string, files []string) ([]domain.LintIssue, error)
}

// TestResult is one test-suite run.
type TestResult struct {
	Failed bool
	// Summary names the failing tests, or the tail of the output.
	Summary string
	// Coverage is the coverage as the tool wrote it. A file it names need
	// not exist, and the lines it gives need not be in the file: the tests
	// gate checks that for the files it judges.
	Coverage domain.Coverage
}

// ForeignCoverageSource reads which code Go's cover counts as another
// file's. Whatever ran a Go suite (go test, or a component's own recipe
// around it), cover credits the code after a //line directive to the file
// the directive names, so the tests gate asks for the directories of the
// files it judges.
type ForeignCoverageSource interface {
	// GoForeignCoverage lists the code in the Go sources of the
	// repository-relative directory dir that cover credits to another
	// file. Test files and files a build constraint leaves out count; what
	// go build never reads (a name starting with _ or ., a directory) does
	// not. An error means a source could not be read, so what it lends is
	// unknown.
	GoForeignCoverage(dir string) ([]domain.ForeignCoverage, error)
}

// TestRunner runs test suites with line coverage. Directories are
// repository-relative. An error means the suite could not run at all.
type TestRunner interface {
	// GoTest runs go test with a coverage profile for the module in dir,
	// with the toolchain picked there for run, whose checks passed.
	GoTest(ctx context.Context, dir string, run domain.GoRun) (TestResult, error)
	// PythonTest runs unittest discovery for the project in dir.
	PythonTest(ctx context.Context, dir string) (TestResult, error)
	// Command runs a component's own test recipe from dir and reads its
	// lcov report.
	Command(ctx context.Context, dir string, recipe domain.TestRecipe) (TestResult, error)
}

// ManifestFacts is what a dependency manifest says.
type ManifestFacts struct {
	// Lockfile marks a file that pins the full dependency set; its packages
	// are what approvals and registry checks apply to.
	Lockfile bool
	Packages []domain.LockedPackage
	// Issues are pinning problems; Code is the rule name.
	Issues []domain.LintIssue
}

// ManifestReader reads dependency manifests and lockfiles.
type ManifestReader interface {
	// Read returns the facts of the manifest at path, or false when the
	// file is not a manifest.
	Read(path string, content []byte) (ManifestFacts, bool, error)
}

// ApprovalSource provides the dependency approvals in force.
type ApprovalSource interface {
	Approvals() (domain.Approvals, error)
}

// Registry answers questions about published packages over the network.
type Registry interface {
	// PublishedAt is when a version was released.
	PublishedAt(ctx context.Context, p domain.Package) (time.Time, error)
	// Vulnerabilities maps each package with known advisories, by its
	// String form, to the advisory ids.
	Vulnerabilities(ctx context.Context, packages []domain.Package) (map[string][]string, error)
}

// IntegrityTools checks the package managers' own integrity settings.
type IntegrityTools interface {
	// GoEnv returns the go environment of the module in dir.
	GoEnv(ctx context.Context, dir string) (map[string]string, error)
	// NpmAuditSignatures verifies registry signatures of the installed
	// packages of the project in dir; with nothing installed there is
	// nothing to verify.
	NpmAuditSignatures(ctx context.Context, dir string) error
}

// GoEnvironment says what GOFLAGS the go command would run with, where it
// keeps its caches and whether it can write there, and what the trusted go
// is. It reads and probes only; it never sets a Go variable.
type GoEnvironment interface {
	// GoSettings is GOCACHE, GOMODCACHE, GOPATH, GOVERSION, GOSUMDB and
	// GOPROXY as `go env` reports them, run with GOTOOLCHAIN=local and every
	// other Go variable as the user set it, and GOFLAGS in each place it is
	// set: the environment, and the GOENV file, which a set environment
	// hides from go env. With an error, the GOFLAGS read before it are still
	// set: the environment's is known without go env.
	GoSettings(ctx context.Context) (domain.GoSettings, error)
	// GoEnvFileToolchain is GOTOOLCHAIN as the GOENV file sets it, or as
	// $GOROOT/go.env does where the file sets none, read without switching
	// to the toolchain it names: trusted is the trusted go's GOVERSION,
	// which must be a release (domain.GoTrustedProblem).
	GoEnvFileToolchain(ctx context.Context, trusted string) (string, error)
	// GoModCacheOrigin is where GOMODCACHE was set: in the environment or
	// the GOENV file, directly or through GOPATH, or nowhere.
	GoModCacheOrigin(ctx context.Context) (domain.GoModCacheOrigin, error)
	// CheckOutsideAgentFolders is nil when path, absolute, lies in no
	// folder agents can write and no link on the way to it leads through
	// one; otherwise it says which, or why that cannot be told.
	CheckOutsideAgentFolders(path string) error
	// GoEnvFile is each of names as the GOENV file (`go env -w`) sets it and
	// as its default, in the order of names, read without starting any
	// program but the go command, and with each name unset in the
	// environment, so the user's own setting hides neither. It sets GOROOT
	// to its default to read the rest when the file's GOROOT keeps the go
	// command from running, and says so in that setting's Refused.
	GoEnvFile(ctx context.Context, names []string) ([]domain.GoEnvSetting, error)
	// ProbeWritable creates, with O_EXCL, and removes a file of an
	// unpredictable name in dir, or in its nearest ancestor that exists,
	// leaving nothing behind; an error says why it cannot.
	ProbeWritable(dir string) error
}

// FileFinder looks for marker files such as go.mod in the working tree.
type FileFinder interface {
	// NearestUp returns the closest directory at or above from, and inside
	// within, that contains marker.
	NearestUp(from, marker, within string) (string, bool)
}

// Analyzer extracts facts from source files of one language. Analyze may
// leave the file's runtime code unknown (see RuntimeAnalyzer).
type Analyzer interface {
	Analyze(ctx context.Context, path string, content []byte) (domain.FileFacts, error)
}

// RuntimeAnalyzer is an Analyzer that can also establish a file's runtime
// code (domain.RuntimeCode), which can cost several times a plain analysis
// (TypeScript transpiles the file for it). AnalyzeRuntime returns the facts
// Analyze returns, with the runtime code established where the analyzer
// can; a fact it cannot establish stays unknown. Only the tests gate needs
// runtime code, so only it asks, through AnalyzeRuntime.
type RuntimeAnalyzer interface {
	Analyzer
	AnalyzeRuntime(ctx context.Context, path string, content []byte) (domain.FileFacts, error)
}

// AnalyzeRuntime asks analyzer for the facts of content with its runtime
// code. An analyzer that is not a RuntimeAnalyzer cannot establish it, so
// its facts come with unknown runtime code, whatever its plain analysis
// reports: the file then counts as changed, and every touched line as
// runtime.
func AnalyzeRuntime(ctx context.Context, analyzer Analyzer, path string, content []byte) (domain.FileFacts, error) {
	if runtime, ok := analyzer.(RuntimeAnalyzer); ok {
		return runtime.AnalyzeRuntime(ctx, path, content)
	}
	facts, err := analyzer.Analyze(ctx, path, content)
	facts.Runtime = domain.RuntimeCode{}
	return facts, err
}

// AttemptStore counts an agent's consecutive blocked stops. It lives where
// agents cannot write, so an agent cannot reset its own count.
type AttemptStore interface {
	Increment(key string) (int, error)
	Reset(key string) error
}

// MeasurementStore keeps the engine's measurement records: it appends them
// where agents cannot write, and reads them back for `stats`. Measurements
// are advisory: no verdict, report or exit status depends on them.
type MeasurementStore interface {
	// Append writes one record. The error names what failed; no caller
	// prints it or lets it change an answer: measurements never block work
	// (SR-2).
	Append(rec domain.Measurement) error
	// Records visits the records of the last days days, oldest first,
	// one at a time: the store streams, so months of records cannot
	// grow the engine's memory. It cannot fail: malformed lines and
	// unreadable files are skipped and the reads are bounded, because a
	// corrupt store must degrade the report, never crash the command
	// (SR-3). That degradation is the designed behaviour, not an error
	// swallowed.
	Records(days int, visit func(rec domain.Measurement))
}

// ToolLocator finds executables. Locate returns an error describing why none
// of the tool's names can be run. A trusted tool that only a place agents
// write offers cannot be: the error then says where it is.
type ToolLocator interface {
	Locate(tool domain.ToolRequirement) error
}

// GateInput is what every gate receives.
type GateInput struct {
	Config  domain.Config
	Changes domain.ChangeSet
	// Tier is how thorough the run is; gates that run test suites do so
	// only in the full tier.
	Tier domain.Tier
}

// Rule is one kind of finding a gate reports.
type Rule struct {
	Name string
	// Disableable rules may be switched off in the config with a reason.
	// Rules that report a check failing to run never are: disabling them
	// would let unchecked code pass.
	Disableable bool
}

// Gate is one check. Run returns the findings it found; an error means the
// gate could not decide, which the caller turns into a blocking finding.
type Gate interface {
	Name() string
	// Rules lists every rule the gate can report.
	Rules() []Rule
	Run(ctx context.Context, in GateInput) ([]domain.Finding, error)
}

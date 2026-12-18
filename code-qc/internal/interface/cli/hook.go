package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"millennium-code-qc/internal/application/usecase"
	"millennium-code-qc/internal/domain"
)

// maxHookInput bounds the event read from stdin; real events are small.
const maxHookInput = 4 << 20

// hookInput is the part of a hook event the engine uses. The format is
// Claude Code's; millennium's pi extension translates pi's events into it.
// Unknown fields are ignored: the event format grows over time.
type hookInput struct {
	SessionID string         `json:"session_id"`
	Cwd       string         `json:"cwd"`
	Event     string         `json:"hook_event_name"`
	ToolName  string         `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
	AgentID   string         `json:"agent_id"`
	AgentType string         `json:"agent_type"`
}

// hook handles one hook event. It answers with JSON on stdout
// and exit status 0; anything it cannot decide exits 2, which blocks the
// tool call or keeps the agent working, so a failure never lets work pass.
// It answers within the event's budget (SR-22a): the programs it runs stop
// answerTime before it, and at the budget a watchdog answers if the hook
// has not, so the hook answers once, whatever the engine is doing.
func (a *App) hook(ctx context.Context) int {
	in, err := readHookInput(a.stdin)
	if err != nil {
		fmt.Fprintf(a.stderr, "millennium-code-qc: %v\n", err)
		return exitBlocked
	}
	run := newHookRun(in.Event, a.budgetOf(in.Event))
	ctx, cancel := context.WithTimeout(ctx, run.budget-a.reserve)
	defer cancel()
	watchdog := a.watch(run)
	defer watchdog.Stop()
	return run.answer.give(a.stdout, a.stderr, a.answerEvent(ctx, run, in))
}

// answerEvent handles the event and makes its answer, in memory. A hook
// whose context reached its deadline gives the answer of one out of
// budget, whatever its work ended with: a timeout is never an answer.
func (a *App) answerEvent(ctx context.Context, run *hookRun, in hookInput) *hookOutput {
	out := &hookOutput{}
	w := a.writingTo(out)
	err := w.handleEvent(ctx, run, in)
	switch {
	case budgetSpent(ctx):
		out.stdout.Reset()
		out.stderr.Reset()
		out.code = w.overBudget(run, err)
	case err != nil && !errors.Is(err, ErrNoRepository):
		fmt.Fprintf(w.stderr, "millennium-code-qc: %v\n", err)
		out.code = exitBlocked
	}
	return out
}

// handleEvent does what the event asks.
func (a *App) handleEvent(ctx context.Context, run *hookRun, in hookInput) error {
	switch in.Event {
	case "Stop", "SubagentStop":
		return a.stopEvent(ctx, run, in)
	}
	return a.withHookDeps(ctx, in.Cwd, func(deps Deps) error {
		switch in.Event {
		case "PreToolUse":
			return a.preToolUse(ctx, deps, in)
		case "SessionStart", "SubagentStart":
			return a.brief(ctx, deps, in.Event)
		}
		return nil
	})
}

// maxVanishedLevels bounds the walk up from a hook event's cwd that no
// longer exists. A removed worktree is one level; a session deep inside one
// a few more.
const maxVanishedLevels = 32

// withHookDeps is withDepsIn for the event's cwd.
func (a *App) withHookDeps(ctx context.Context, cwd string, use func(Deps) error) error {
	deps, err := a.hookDeps(ctx, cwd)
	if deps.Close != nil {
		defer deps.Close()
	}
	if err != nil {
		return err
	}
	return use(deps)
}

// hookDeps builds the dependencies for the event's cwd. A cwd that no longer
// exists, such as a worktree removed while the session was in it, is
// evaluated in its nearest existing parent; otherwise every tool call, cd
// included, would block. Each step is the lexical parent of an absolute,
// clean path, so the walk reaches only directories the event names, and it
// moves up only past a directory that does not exist: the first one that
// does exist decides, and any other failure blocks.
func (a *App) hookDeps(ctx context.Context, cwd string) (Deps, error) {
	deps, err := a.deps(ctx, cwd)
	if !errors.Is(err, ErrNoDirectory) {
		return deps, err
	}
	release(deps)
	if !filepath.IsAbs(cwd) || filepath.Clean(cwd) != cwd {
		return Deps{}, fmt.Errorf("the hook's cwd %s does not exist, and the engine looks for an existing parent only of an absolute path in clean form "+
			"(no . or .. parts, no trailing separator), so the hook blocks: change to a directory that exists, such as the repository root", cwd)
	}
	dir := cwd
	for range maxVanishedLevels {
		dir = filepath.Dir(dir)
		deps, err := a.deps(ctx, dir)
		if !errors.Is(err, ErrNoDirectory) {
			return deps, err
		}
		release(deps)
	}
	return Deps{}, fmt.Errorf("the hook's cwd %s does not exist, nor do its %d nearest parents: change to a directory that exists", cwd, maxVanishedLevels)
}

// release frees what deps hold, if anything.
func release(deps Deps) {
	if deps.Close != nil {
		deps.Close()
	}
}

func readHookInput(r io.Reader) (hookInput, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxHookInput+1))
	if err != nil {
		return hookInput{}, fmt.Errorf("read the hook event: %w", err)
	}
	if len(data) > maxHookInput {
		return hookInput{}, errors.New("the hook event is too large")
	}
	var in hookInput
	if err := json.Unmarshal(data, &in); err != nil {
		return hookInput{}, fmt.Errorf("read the hook event: %w", err)
	}
	if in.Cwd == "" || in.Event == "" {
		return hookInput{}, errors.New("the hook event has no cwd or hook_event_name")
	}
	return in, nil
}

// preToolUse decides a tool call: the guard of the repository deps are
// for decides it, and when the working directory lies in another
// repository nested in that one, that repository's guard too, so a call
// either denies is denied (SR-24).
func (a *App) preToolUse(ctx context.Context, deps Deps, in hookInput) error {
	decision, err := guardCall(ctx, deps, in)
	if err == nil && !decision.Deny && deps.Nested != nil {
		decision, err = guardNested(ctx, deps, in)
	}
	if err != nil {
		return err
	}
	if !decision.Deny {
		return nil
	}
	return a.deny(decision.Reason)
}

// guardCall is the decision of the guard of the repository deps are for:
// it locates the paths the call names as far as the guard needs, keeps
// every agent out of the local configs, and hands the call to the guard.
func guardCall(ctx context.Context, deps Deps, in hookInput) (domain.GuardDecision, error) {
	call := domain.ToolCall{Tool: in.ToolName, Role: domain.RoleOf(in.AgentType), Command: stringField(in.ToolInput, "command")}
	named, err := toolPaths(in, hostPaths)
	if err != nil {
		return domain.GuardDecision{}, err
	}
	if call, err = locate(ctx, deps, call, named); err != nil {
		return domain.GuardDecision{}, err
	}
	if writesLocalConfig(deps, call) {
		return domain.GuardDecision{Deny: true, Reason: "millennium-code-qc: local configs are protected: agents never change the rules they are checked against; the user changes them with `millennium-code-qc config apply --local`"}, nil
	}
	return deps.Guard.Execute(ctx, call), nil
}

// guardNested is the decision of the guard of the repository the working
// directory lies in, nested in the one deps are for. One that cannot be
// opened blocks, but for no repository at all.
func guardNested(ctx context.Context, deps Deps, in hookInput) (domain.GuardDecision, error) {
	nested, err := deps.Nested(ctx)
	defer release(nested)
	if errors.Is(err, ErrNoRepository) {
		return domain.GuardDecision{}, nil
	}
	if err != nil {
		return domain.GuardDecision{}, fmt.Errorf("the working directory's own repository, inside %s: %w", domain.QuoteUntrusted(deps.Root, maxRootShown), err)
	}
	return guardCall(ctx, nested, in)
}

func (a *App) deny(reason string) error {
	return a.writeHookJSON(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": reason,
	}})
}

func stringField(fields map[string]any, name string) string {
	value, _ := fields[name].(string)
	return value
}

// stopEvent decides a Stop. It is counted before anything else, so a Stop
// that never answers still counts (SR-22f); then the gates run, and
// dependencies that cannot be built are a problem like a gate run that
// cannot decide: the agent is sent back, and let go with the user told once
// usecase.MaxStopAttempts Stops in a row did not pass. A Stop whose budget
// ran out meanwhile is left to the hook, which answers it as out of budget
// (see overBudget): deciding it here would reset the count of one whose
// gates passed late.
func (a *App) stopEvent(ctx context.Context, run *hookRun, in hookInput) error {
	if a.attempts == nil {
		return errors.New("this engine was built without a place to count Stop attempts (an engine bug), so the Stop is blocked")
	}
	attempt, err := a.attempts.Start(in.SessionID + "/" + in.AgentID)
	if err != nil {
		return err
	}
	run.countedAs(attempt)
	runs := a.stopRuns(ctx, in.Cwd)
	run.ran(runs)
	if budgetSpent(ctx) {
		return nil
	}
	verdict, err := a.attempts.Finish(attempt, runs)
	if err != nil {
		return err
	}
	return a.answerStop(verdict)
}

// stopRuns are the runs of the gates a Stop makes in the repository of the
// event's cwd: none outside any repository, where nothing is checked.
func (a *App) stopRuns(ctx context.Context, cwd string) []usecase.StopRun {
	var runs []usecase.StopRun
	err := a.withHookDeps(ctx, cwd, func(deps Deps) error {
		runs = repositoryRuns(ctx, deps)
		return nil
	})
	switch {
	case errors.Is(err, ErrNoRepository):
		return nil
	case err != nil:
		return []usecase.StopRun{{Problem: err}}
	}
	return runs
}

// repositoryRuns runs the gates of the repository deps are for and, when
// the working directory lies in another repository nested in it that is
// opted in, that one's too, each named then (SR-24).
func repositoryRuns(ctx context.Context, deps Deps) []usecase.StopRun {
	report, err := deps.Stop.Execute(ctx)
	run := usecase.StopRun{Report: report, Problem: err}
	if deps.Nested == nil {
		return []usecase.StopRun{run}
	}
	nested, ok := nestedRun(ctx, deps)
	if !ok {
		return []usecase.StopRun{run}
	}
	run.Repository = repositoryName(deps.Root)
	return []usecase.StopRun{run, nested}
}

// nestedRun is the run of the gates of the repository the working
// directory lies in, nested in the one deps are for, and whether it is one
// to report: not when that repository is not opted in.
func nestedRun(ctx context.Context, deps Deps) (usecase.StopRun, bool) {
	nested, err := deps.Nested(ctx)
	defer release(nested)
	switch {
	case errors.Is(err, ErrNoRepository):
		return usecase.StopRun{}, false
	case err != nil:
		return usecase.StopRun{Repository: "the working directory's own repository, inside " + repositoryName(deps.Root), Problem: err}, true
	}
	report, err := nested.Stop.Execute(ctx)
	run := usecase.StopRun{Repository: repositoryName(nested.Root), Report: report, Problem: err}
	return run, err != nil || report.Enabled
}

// maxRootShown bounds a repository's root in a message.
const maxRootShown = 200

// repositoryName names the repository at root in a Stop's answer.
func repositoryName(root string) string {
	return "the repository at " + domain.QuoteUntrusted(root, maxRootShown)
}

// answerStop tells the harness the verdict: nothing for a pass.
func (a *App) answerStop(verdict usecase.StopVerdict) error {
	switch {
	case verdict.Block:
		return a.writeHookJSON(map[string]any{"decision": "block", "reason": stopMessage(verdict, "fix them before stopping")})
	case verdict.Escalate:
		return a.writeHookJSON(map[string]any{"systemMessage": stopMessage(verdict,
			fmt.Sprintf("still failing after %d attempts; the work is NOT done, decide how to proceed", usecase.MaxStopAttempts))})
	}
	return nil
}

// stopMessage is each run's report, or the problem that kept it from
// running, headed by the repository's name when there are more than one.
func stopMessage(v usecase.StopVerdict, ending string) string {
	var body bytes.Buffer
	for _, run := range v.Runs {
		if run.Repository != "" {
			fmt.Fprintf(&body, "millennium-code-qc: in %s:\n", run.Repository)
		}
		if run.Problem != nil {
			fmt.Fprintf(&body, "millennium-code-qc: BLOCKED: %v\n", run.Problem)
		} else {
			writeText(&body, run.Report, "changed files")
		}
	}
	return fmt.Sprintf("%smillennium-code-qc gates (attempt %d): %s.", body.String(), v.Attempt, ending)
}

// sessionContext tells every session in an opted-in repository how the work
// is checked, so agents do not discover the gates by tripping over them. The
// plugin's launcher is not on PATH, so the context names the command to run.
func sessionContext(engine string) string {
	if engine == "" {
		engine = "millennium-code-qc"
	}
	return fmt.Sprintf("millennium is active in this repository. The engine command is %[1]s (wherever the docs write `millennium-code-qc`, use that command). "+
		"Gates check every change: hooks run the fast tier when an agent stops and block it while anything fails; before calling work done, run `%[1]s gate --tier full` "+
		"(tests and coverage included) and fix every finding. Agents never change .millennium/, the project's harness settings (.claude/settings*.json, .pi/settings.json, .pi/extensions/), or (as the software-engineer agent) the acceptance tests; "+
		"rule changes are proposals the user applies with `millennium-code-qc config apply`. Use `%[1]s config explain <file>` when a finding is surprising.", engine)
}

// maxBriefingRunes keeps the briefing under Claude Code's 10,000-character
// cap on hook context, beyond which it shows the agent only a preview.
const maxBriefingRunes = 9500

// briefing is the session context with the guides of the conventions the
// repository uses, whole guides only, as many as fit; the rest are named
// with the command that prints them.
func briefing(engine string, cfg domain.Config) string {
	if engine == "" {
		engine = "millennium-code-qc"
	}
	var b strings.Builder
	b.WriteString(sessionContext(engine))
	if cfg.PythonTypeCheck == domain.PythonTypeCheckMypy {
		// A passing Stop hook says nothing, so without this a session could
		// take it for a type check (AC-11).
		fmt.Fprintf(&b, " The hooks run the fast tier, which does not run mypy, since mypy runs the project's code (its plugins); `%s gate --tier full` runs it, so run that before calling Python changes type-checked.", engine)
	}
	guides := cfg.Guides()
	if len(guides) == 0 {
		return b.String()
	}
	b.WriteString("\n\nConventions, by component:")
	for _, c := range cfg.Components {
		if len(c.Conventions) > 0 {
			fmt.Fprintf(&b, " %s: %s;", c.Name(), strings.Join(conventionNames(c.Conventions), ", "))
		}
	}
	b.WriteString(" follow each convention's guide when working on its components.")
	var omitted []string
	for _, pack := range guides {
		block := fmt.Sprintf("\n\n<convention-guide name=%q>\n%s\n</convention-guide>", pack.Name, strings.TrimSpace(pack.Guide))
		if utf8.RuneCountInString(b.String())+utf8.RuneCountInString(block) > maxBriefingRunes-200 {
			omitted = append(omitted, string(pack.Name))
			continue
		}
		b.WriteString(block)
	}
	if len(omitted) > 0 {
		fmt.Fprintf(&b, "\n\nThe guides of %s did not fit here: read each with `%s convention show <name>` before working on its components.", strings.Join(omitted, ", "), engine)
	}
	return b.String()
}

// brief tells a new session or subagent in an opted-in repository how its
// work is checked, with the guides of the repository's conventions.
func (a *App) brief(ctx context.Context, deps Deps, event string) error {
	cfg, enabled, err := deps.Config.Execute(ctx)
	if err != nil || !enabled {
		// A broken config is reported by the gates on the first stop.
		return nil
	}
	return a.writeHookJSON(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": event, "additionalContext": briefing(deps.EngineCommand, cfg),
	}})
}

func (a *App) writeHookJSON(v any) error {
	enc := json.NewEncoder(a.stdout)
	return enc.Encode(v)
}

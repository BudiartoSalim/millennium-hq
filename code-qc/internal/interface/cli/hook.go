package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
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
	// The measurement fields of the observe events (PostToolUse and
	// MessageEnd), each decoded on its own and leniently: a malformed
	// value drops the field, never answers an error, so an observe event
	// answers 0 whatever it holds. They are raw because a typed field
	// would fail the whole parse on one malformed value.
	Harness      json.RawMessage `json:"harness"`
	DurationMs   json.RawMessage `json:"duration_ms"`
	ToolUseID    json.RawMessage `json:"tool_use_id"`
	ToolResponse json.RawMessage `json:"tool_response"`
	Model        json.RawMessage `json:"model"`
	Usage        json.RawMessage `json:"usage"`
}

// hook handles one hook event. It answers with JSON on stdout
// and exit status 0; anything it cannot decide exits 2, which blocks the
// tool call or keeps the agent working, so a failure never lets work pass.
// It answers within the event's budget (SR-22a): the programs it runs stop
// answerTime before it, and at the budget a watchdog answers if the hook
// has not, so the hook answers once, whatever the engine is doing.
func (a *App) hook(ctx context.Context) int {
	in, raw, err := readHookInput(a.stdin)
	if err != nil {
		// The observe path answers 0 with no output whatever the event
		// holds (SR-2), and that promise covers events too large or
		// malformed for the strict parse: when the raw bytes name an
		// observe event, the answer is 0 with no output, and the record
		// drops. Every other event keeps the strict answer, which blocks.
		if lenientObserveEvent(raw) {
			return exitPass
		}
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

// handleEvent does what the event asks, of every repository the session
// checks (see Session).
func (a *App) handleEvent(ctx context.Context, run *hookRun, in hookInput) error {
	switch in.Event {
	case "Stop", "SubagentStop":
		return a.stopEvent(ctx, run, in)
	case "PostToolUse", "MessageEnd":
		return a.observeEvent(in)
	case "PreToolUse", "SessionStart", "SubagentStart":
	default:
		return nil
	}
	session, err := a.session(ctx, in.Cwd)
	if err == nil {
		err = session.Problem
	}
	if err != nil {
		return err
	}
	check := a.checkSession(session, in)
	if in.Event == "PreToolUse" {
		return a.preToolUse(ctx, check)
	}
	return a.brief(ctx, check, in.Event)
}

// readHookInput reads the event from r, bounded, and parses it strictly:
// the core fields must be there and well formed, as they are for every
// event that decides something. The raw bytes come back whatever happens,
// so a refused event can still be checked leniently (see
// lenientObserveEvent).
func readHookInput(r io.Reader) (hookInput, []byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxHookInput+1))
	if err != nil {
		return hookInput{}, data, fmt.Errorf("read the hook event: %w", err)
	}
	if len(data) > maxHookInput {
		return hookInput{}, data, errors.New("the hook event is too large")
	}
	var in hookInput
	if err := json.Unmarshal(data, &in); err != nil {
		return hookInput{}, data, fmt.Errorf("read the hook event: %w", err)
	}
	if in.Cwd == "" || in.Event == "" {
		return hookInput{}, data, errors.New("the hook event has no cwd or hook_event_name")
	}
	return in, data, nil
}

// hookEventNameKey is the key the lenient scan of a refused event looks
// for: the event's own name.
const hookEventNameKey = `"hook_event_name"`

// lenientObserveEvent reports whether raw bytes the strict parse refused
// name an observe event: the event's own hook_event_name field — exactly
// one occurrence of the key, at the depth the event holds its own keys,
// reading as PostToolUse or MessageEnd. Observe events answer 0 with no
// output whatever they hold (SR-2), and a tool whose response outgrows
// the read cap must not noise the session on every completion, so an
// observe event too large or malformed to parse still answers 0, with no
// record. Every other event keeps the strict answer, which blocks. The
// bytes are untrusted and may be neither JSON nor an event, so the scan
// walks them the way JSON would — strings and their escapes skipped
// whole — and reads the key only where the event's own field stands: no
// occurrence, more than one, one at another depth, one inside a string
// value, or a malformed read each take the strict answer.
func lenientObserveEvent(data []byte) bool {
	depth, keys := 0, 0
	observe := false
	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '"':
			end, ok := jsonStringEnd(data, i)
			if !ok {
				return keys == 1 && observe
			}
			if depth == 1 && string(data[i:end+1]) == hookEventNameKey && jsonColon(data[end+1:]) != nil {
				keys++
				observe = observe || observeEventName(data[end+1:])
			}
			i = end
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		}
	}
	return keys == 1 && observe
}

// jsonStringEnd returns the index of the closing quote of the JSON string
// data[start] opens, where a backslash escapes the character after it, so
// a `\"` inside the string does not close it. It reports false when the
// bytes run out first: the document broke off inside the string, as the
// read cap's truncation does.
func jsonStringEnd(data []byte, start int) (int, bool) {
	for i := start + 1; i < len(data); i++ {
		switch data[i] {
		case '\\':
			i++
		case '"':
			return i, true
		}
	}
	return 0, false
}

// jsonColon returns rest after the colon that follows a JSON object's
// key, or nil when rest does not open with one after its whitespace: a
// string is a key only where a colon follows, never where a value stands.
func jsonColon(rest []byte) []byte {
	rest = bytes.TrimLeft(rest, " \t\r\n")
	if len(rest) == 0 || rest[0] != ':' {
		return nil
	}
	return rest[1:]
}

// observeEventName reports whether rest, the bytes right after the
// hook_event_name key, hold the key's value as one of the observe events'
// names: whitespace, a colon, whitespace, then the name quoted. Only the
// scan in lenientObserveEvent feeds it, with a candidate found where the
// event's own key stands, so a key planted inside a string value or at
// another depth never reaches it: only the event's own field reads as one.
func observeEventName(rest []byte) bool {
	rest = jsonColon(rest)
	if rest == nil {
		return false
	}
	rest = bytes.TrimLeft(rest, " \t\r\n")
	if len(rest) == 0 || rest[0] != '"' {
		return false
	}
	rest = rest[1:]
	end := bytes.IndexByte(rest, '"')
	if end < 0 {
		return false
	}
	name := string(rest[:end])
	return name == "PostToolUse" || name == "MessageEnd"
}

// preToolUse decides a tool call: the guard of every repository the
// session checks decides it, so a call any of them denies is denied
// (SR-24d).
func (a *App) preToolUse(ctx context.Context, check *usecase.CheckSession) error {
	decision, err := check.Guard(ctx)
	if err != nil || !decision.Deny {
		return err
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

func (a *App) deny(reason string) error {
	return a.writeHookJSON(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": reason,
	}})
}

func stringField(fields map[string]any, name string) string {
	value, _ := fields[name].(string)
	return value
}

// stopEvent decides a Stop: the gates of every repository the session
// checks run, and dependencies that cannot be built are a problem like a
// gate run that cannot decide: the agent is sent back, and let go with the
// user told once usecase.MaxStopAttempts Stops in a row did not pass. A
// SubagentStop is decided as a Stop is (SR-24c). A panic anywhere on the
// way, from finding the session to answering, is an engine bug, answered
// as a counted, blocked attempt (SR-22f5).
func (a *App) stopEvent(ctx context.Context, run *hookRun, in hookInput) (err error) {
	if a.attempts == nil {
		return errors.New("this engine was built without a place to count Stop attempts (an engine bug), so the Stop is blocked")
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			err = a.answerEngineBug(run, in, recovered)
		}
	}()
	return a.checkStop(ctx, run, in)
}

// checkStop runs and decides the Stop. It is counted once it has run
// countAfter, from the hook's start, so a Stop the harness kills or that
// runs out of budget still counts, or when it blocks; one that passes
// sooner writes nothing, and one with no repository to check never touches
// the counter (SR-22f). A Stop whose budget ran out meanwhile is left to
// the hook, which answers it as out of budget (see overBudget): deciding
// it here would reset the count of one whose gates passed late.
func (a *App) checkStop(ctx context.Context, run *hookRun, in hookInput) error {
	session, err := a.session(ctx, in.Cwd)
	if err == nil {
		err = session.Problem
	}
	var check *usecase.CheckSession
	if err == nil {
		if check = a.checkSession(session, in); check.Empty() {
			return nil
		}
	}
	count := a.attempts.Begin(stopKey(in))
	run.counting(count)
	timer := a.after(a.countAfter-time.Since(run.start), count.Count)
	defer timer.Stop()
	runs := []usecase.StopRun{{Problem: err}}
	if err == nil {
		runs = check.Stop(ctx)
	}
	run.ran(runs)
	a.recordStopRuns(in, runs)
	if budgetSpent(ctx) {
		return nil
	}
	return a.answerStop(count.Decide(runs))
}

// stopKey is whose Stops a Stop event counts with: the session's agent.
func stopKey(in hookInput) string { return in.SessionID + "/" + in.AgentID }

// answerEngineBug answers a Stop whose own path panicked with recovered,
// as a run that could not decide (SR-22f5): counted, blocked, and let go
// after usecase.MaxStopAttempts like any other, with the runs it finished.
// A Stop whose counting had not begun begins it now: a panic is a problem
// run, even before the engine knew whether there was anything to check.
// json.Encoder writes nothing until it has encoded the whole answer, so a
// panic while answering left none to take back. One more panic here is
// the error, which blocks the Stop uncounted.
func (a *App) answerEngineBug(run *hookRun, in hookInput, recovered any) (err error) {
	bug := fmt.Errorf("the engine failed while it checked this Stop (an engine bug; please report it): %v", recovered)
	defer func() {
		if again := recover(); again != nil {
			err = fmt.Errorf("%w; and again while it answered: %v", bug, again)
		}
	}()
	count, runs := run.stop()
	if count == nil {
		count = a.attempts.Begin(stopKey(in))
		run.counting(count)
	}
	return a.answerStop(count.Decide(slices.Concat(runs, []usecase.StopRun{{Problem: bug}})))
}

// answerStop tells the harness the verdict: nothing for a pass.
func (a *App) answerStop(verdict usecase.StopVerdict) error {
	switch {
	case verdict.Uncounted != nil:
		return a.writeHookJSON(map[string]any{"decision": "block", "reason": uncountedMessage(verdict)})
	case verdict.Block:
		return a.writeHookJSON(map[string]any{"decision": "block", "reason": stopMessage(verdict, "fix them before stopping")})
	case verdict.Escalate:
		return a.writeHookJSON(map[string]any{"systemMessage": stopMessage(verdict,
			fmt.Sprintf("still failing after %d attempts; the work is NOT done, decide how to proceed", usecase.MaxStopAttempts))})
	}
	return nil
}

// uncountedMessage is the answer of a Stop blocked without being counted,
// which cannot escalate: its runs, why it could not be counted, and what
// to do about that.
func uncountedMessage(v usecase.StopVerdict) string {
	return fmt.Sprintf("%smillennium-code-qc: this Stop could not be counted, so it is blocked and cannot be let go after %d attempts: %v. %s",
		runsText(v.Runs), usecase.MaxStopAttempts, v.Uncounted, uncountedAdvice(v.Uncounted))
}

// uncountedAdvice is what to do about cause, why a Stop was not counted:
// a Stop whose budget ran out before it was counted needs nothing but
// another Stop (MR-9); a count still being written at the budget is a
// write to the state folder that has run for minutes, so the file system
// there is stuck, and stopping again would only loop (CR-2, round 5);
// anything else is the counter's store, the state folder. Both of those
// only the user can fix.
func uncountedAdvice(cause error) string {
	switch {
	case errors.Is(cause, usecase.ErrNotCounted):
		return "The Stop ran out of its budget before it could be counted; stopping again retries it."
	case errors.Is(cause, usecase.ErrCountInFlight):
		return "The Stop counter's write in the engine's state folder, " + stateFolderShown() + ", did not finish within the Stop's budget, so the file system there may be hung; " +
			"check that folder and the disk it is on; " + domain.UserOnlyFix + "."
	}
	return "The Stop counter lives in the engine's state folder (MILLENNIUM_STATE_DIR, else the plugin's data directory), which must be writable by the user who runs the hooks and hold no counter file that is not a regular file; " +
		domain.UserOnlyFix + "."
}

// maxStateFolderShown bounds the state folder in a message.
const maxStateFolderShown = 200

// stateFolderShown names the engine's state folder as the hook's
// environment sets it, quoted and bounded: MILLENNIUM_STATE_DIR, else the
// folder within the plugin's data directory, else where the engine looks
// when neither is set.
func stateFolderShown() string {
	if dir := os.Getenv("MILLENNIUM_STATE_DIR"); dir != "" {
		return domain.QuoteUntrusted(dir, maxStateFolderShown) + " (MILLENNIUM_STATE_DIR)"
	}
	if dir := os.Getenv("CLAUDE_PLUGIN_DATA"); dir != "" {
		return "within the plugin's data directory " + domain.QuoteUntrusted(dir, maxStateFolderShown) + " (CLAUDE_PLUGIN_DATA)"
	}
	return "which neither MILLENNIUM_STATE_DIR nor the plugin's data directory (CLAUDE_PLUGIN_DATA) sets, so millennium's folder in your user cache directory"
}

// stopMessage is each run's report, or the problem that kept it from
// running, and the attempt.
func stopMessage(v usecase.StopVerdict, ending string) string {
	return fmt.Sprintf("%smillennium-code-qc gates (attempt %d): %s.", runsText(v.Runs), v.Attempt, ending)
}

// runsText is each run's report, or the problem that kept it from
// running, headed by the repository's name where it has one, and followed
// by its note.
func runsText(runs []usecase.StopRun) string {
	var body bytes.Buffer
	for _, run := range runs {
		if run.Repository != "" {
			fmt.Fprintf(&body, "millennium-code-qc: in %s:\n", run.Repository)
		}
		if run.Problem != nil {
			fmt.Fprintf(&body, "millennium-code-qc: BLOCKED: %v\n", run.Problem)
		} else {
			writeText(&body, run.Report, "changed files")
		}
		if run.Note != "" {
			fmt.Fprintln(&body, run.Note)
		}
	}
	return body.String()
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
func (a *App) brief(ctx context.Context, check *usecase.CheckSession, event string) error {
	cfg, enabled, err := check.Briefing(ctx)
	if err != nil || !enabled {
		return err
	}
	return a.writeHookJSON(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": event, "additionalContext": briefing(a.engineCommand, cfg),
	}})
}

func (a *App) writeHookJSON(v any) error {
	enc := json.NewEncoder(a.stdout)
	return enc.Encode(v)
}

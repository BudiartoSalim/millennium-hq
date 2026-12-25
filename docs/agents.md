# Agents and skills

The plugin ships nine agents and fifteen skills. The agents differ by what
they may do (tools, worktree, what they may read); the skills hold the
instructions. Skills are portable (the Agent Skills format); the agent files
are Claude Code's adapter.

## Leading a change

Run the tech lead in your main session:

```
/millennium:tech-lead add a cart total endpoint that applies the active discount
```

The lead first works out with you what to build and how: it researches the
problem, proposes options with their trade-offs, and waits for your decision.
Then it writes a spec with you, splits the work into packages for parallel
engineers, has the result reviewed and tested by fresh-context agents, records
a decision for every finding, and finishes only when the full gate passes.
You see each step and can overrule any decision. Sessions that do not use the
lead work as usual; the gates apply either way.

To run the same playbook in the background, ask for the `millennium:tech-lead`
agent. It stops and reports where the interactive lead would ask you.

The workflow, in order:

1. **Start.** The gates are on, the tree is clean and the default branch is
   fetched; the lead asks you before branching from a local branch that is
   behind. Agent worktrees must be git-ignored and, under
   Claude Code, subagent worktrees branch from `HEAD`
   (`worktree.baseRef: "head"`; pi always does). For a gap, the lead drafts
   a proposal for you to apply, then commits what it wrote.
2. **Design** (the `solution-design` skill), scaled to the problem. For a
   small, clear change: read the code and ask what is unclear. For an
   open-ended one, such as "a message broker with delayed delivery, like SQS":
   - study how the reference system really behaves, from its documentation;
   - survey how others build it: patterns, prior art, known pitfalls;
   - test uncertain claims with throwaway spikes outside the repository;
   - propose two or three options with trade-offs and a recommendation.

   The lead may give separate research questions to engineers. You decide;
   your decisions and the evidence go in `<slug>.decisions.md` beside the
   spec, which reviewers are never given.
3. **Spec**, by default `docs/specs/<slug>.md`: acceptance criteria (AC-n),
   non-goals, constraints and the chosen approach, and:
   - **Runtime**: what the code really runs under (operating systems, shells,
     tool versions, harnesses).
   - **Risk tier**: the lead proposes one and you confirm it. A change is
     `low` only when only trusted users reach it, it handles no secrets but
     its own credentials, no money and no other people's data, it cannot
     lose data you cannot recreate, and it names no scale beyond one client.
     Otherwise it is `standard`. The tier sets how deep the tests go and
     whether QA explores (step 7); the threat model and security review are
     the same in both.
   - **Size**: the lines the change should take. Over 500, the lead proposes
     several changes. You may set no limit.
   - **Re-checks**: your project's own checks that a kind of change triggers
     ("changed model-facing text in `prompts/` -> run probe X").

   When the change touches a trust boundary, the threat-modeler adds security
   requirements (SR-n), which you confirm. The confirmed spec is the scope:
   anything else becomes a follow-up unless you accept it, knowing the size
   it adds.
4. **Packages.** The lead splits the work so that every file has one owner,
   shared interfaces first, and shows you the plan. Packages that share an
   outside service, device or port run one after another.
5. **Engineers** work in parallel, at most three unless you agree to more,
   each in its own worktree. Meanwhile qa-tester writes the acceptance tests
   from the spec. For a package that adds a security mechanism or a new
   component, the engineer first sends a short note on its approach, which
   the lead answers before any code is written. An agent that stops early is
   resumed, not replaced.
6. **Integration.** For each package the lead checks its paths
   (`millennium-code-qc scope`), the full gate, its re-checks, the whole diff,
   and that every criterion in the report names a test that exists and
   proves it. Work that fails goes back to its engineer with the findings;
   work that passes is committed and merged. Then the full gate, the
   acceptance tests and the software's main path run on the integrated
   branch. Nothing is reviewed until they pass.
7. **Review**, in parallel, from the spec and the diff only:
   - correctness and maintainability, always;
   - qa-tester, always: it runs the acceptance tests, and in the `standard`
     tier also explores for bugs;
   - security, when the change crosses a trust boundary or adds input, auth,
     crypto, file or network handling;
   - performance, when there is a performance budget or a named hot path, or
     the change touches data access, a loop over outside data, or concurrency.
8. **Triage.** Every finding is fixed (with a regression test), deferred
   (with a follow-up) or rejected (with evidence), and logged in the
   decisions file.
   - One engineer per area takes all its fixes. A fix of a medium or higher
     finding, or a redesign, gets a fresh reviewer; the lead checks the rest.
   - A `pre-existing` finding (see [Reviewer reports](#reviewer-reports)) is
     deferred unless the change makes it reachable or worse. Critical and
     high ones come to you.
9. **Finish.** If millennium itself caused friction, the lead records it once
   with the `feedback` skill. The final gate
   (`millennium-code-qc gate --base <base> --tier full --require-config`) and
   the acceptance tests must pass. The summary gives you the changes, each
   criterion with its test, the decision log, anything waived, proposals
   waiting for you, follow-ups, a checklist of what could not be run, and
   commands for worktrees and branches the lead could not remove.

Besides the questions above, the lead stops and brings you options with their
costs when:

- the change passes its expected size;
- the same component draws medium or higher findings in two rounds running;
- three fix rounds are done and findings are still open.

The lead keeps a notes file outside the repository, so that it can pick up
the work after its context is compacted, and sends wide searches to a
subagent. When the session's own model serves one request at a time, it runs
one agent at a time.

## Agents

| Agent | Skills | Tools | Isolation |
|---|---|---|---|
| `tech-lead` | tech-lead | all | none |
| `software-engineer` | engineering-standards; solution-design for research briefs | read, edit, shell, web | own worktree |
| `correctness-reviewer` | review-protocol, correctness-review | read, shell, edit (proof tests only) | own worktree |
| `qa-tester` | qa-testing | all but Agent and NotebookEdit | own worktree |
| `threat-modeler` | threat-model | read, shell, web | none, read-only |
| `security-reviewer` | review-protocol, security-review | read, shell | none, read-only |
| `security-researcher` | review-protocol, security-research | read, shell, web | none, read-only |
| `maintainability-reviewer` | review-protocol, maintainability-review | read, shell | none, read-only |
| `performance-reviewer` | review-protocol, performance-review | read, shell (measurements in its worktree only) | own worktree |

The three security agents replace `security-engineer`, which held all four
of their skills: a run, an agent definition or a pi call naming
`security-engineer` must name one of them instead.

- **Worktrees branch from your `HEAD`.** `config apply` sets
  `worktree.baseRef: "head"` in the project's settings, so engineers start
  from the lead's committed work, not the default branch. The lead commits
  before dispatching for that reason.
- **Engineers do not commit.** The stop hook checks their working tree; the
  lead checks the branch's scope and gates, then commits and merges.
- **The engineer cannot change acceptance tests**, and **qa-tester cannot read
  code inside components** (it may read documents there by path). The hooks
  enforce both; see [Hooks](hooks.md).
- **"Read-only" reviewers have a shell**, to run `git diff` and the engine.
  Their instructions forbid changes, and their findings go to the lead, who
  never merges, cherry-picks or copies anything from a reviewer's branch or
  worktree; it is a convention backed by review, not a sandbox rule. The
  lead checks after the panel that its checkout and `HEAD` are unchanged.
  The performance-reviewer has no edit or write tool: it writes benchmarks
  through the shell, in its own worktree only.

## Skills

| Skill | Invoked by | What it is |
|---|---|---|
| `tech-lead` | you (`/millennium:tech-lead <task>`), the tech-lead agent | The tech-lead playbook above. |
| `solution-design` | you (`/millennium:solution-design <problem>`), the lead, an engineer with a research brief | Research and design before building: the reference behaviour, approaches others use, spikes, options with trade-offs, a recommendation. An option with a security decision defaults to the security-check principles (below) and says so in its trade-offs. Without web access it works from the repository and your answers, and says that nothing was checked online. Needs no opt-in. |
| `init-project` | you (`/millennium:init-project [committed\|local]`) | Sets up a new project: languages, conventions, a draft config, an optional layout skeleton. |
| `adopt-project` | you (`/millennium:adopt-project [committed\|local]`) | Onboards existing code: `millennium-code-qc discover`, convention matching, a dry-run audit, the draft config. |
| `vet-dependency` | you (`/millennium:vet-dependency npm express@4.21.2`), the lead | Vets a dependency and drafts its approval records into `millennium.proposal.json`. |
| `feedback` | you (`/millennium:feedback [what happened]`), the lead at the end of a change | Records friction with millennium itself in your project; see [Feedback](#feedback). |
| `engineering-standards` | engineer | How an engineer works: look for existing code in the places the convention's guide lists, draft the smallest version, attack it with tests, cut what it does not need, run the gates, and report each criterion with its test. Also the security-check principles (below), and checking behaviour on the listed runtimes. |
| `review-protocol` | every reviewer | What a finding is, severities, each finding's origin, and the JSON report format. |
| `correctness-review` | correctness-reviewer | Each criterion word by word, edge cases, error paths, whether the tests prove the behaviour; serious bugs are reproduced with a failing test or a command. |
| `security-review` | security-reviewer | Source-to-sink review of a diff, authorization, secrets, crypto, limits. |
| `threat-model` | threat-modeler | The runtime inventory first, then assets, boundaries, STRIDE and abuse cases, turned into testable security requirements. At each boundary it asks about parser differentials, option injection (a value a program could read as an option) and one bad input blocking every call. Threats that were there before the change are listed as follow-ups. Without web access, what it could not check is marked `unverified`. |
| `security-research` | security-researcher | Variant analysis, source-to-sink across the codebase, surface audits; local proof only. Without web access, advisories it knows from memory are marked `unverified` and unchecked dependencies are listed. |
| `maintainability-review` | maintainability-reviewer | Reuse, unneeded code, comments and docs, convention fit, naming, readability. The report has a line for each function, type, constant and check the change adds, with the search made for an existing one and the closest match. |
| `performance-review` | performance-reviewer | Complexity at stated sizes, queries, memory, blocking I/O, limits. |
| `qa-testing` | qa-tester | Acceptance, smoke and exploratory modes, black-box; the lead runs its own smoke check, so smoke mode is for direct use. |

The **security-check principles** apply to any code that decides whether
something is allowed (a guard, a validator, a sanitiser, a permission check):
an allowlist rather than a denylist; whatever cannot be classified is denied;
no trust in a re-implementation of another program's parser, and where one
is unavoidable, only a subset shown to be read the same way, tested against
the real program; and a rewrite or narrowing of a protection comes with a
differential test showing everything the old version denied is still
denied. `engineering-standards` holds them for engineers, and
`solution-design` uses them as the default for design options.

The **runtime inventory** lives in the spec's Runtime section. The design
lists it at every scale, the threat model completes it, the lead passes it
to each work package, and engineers verify behaviour against it.

The skills hold no convention-specific rules: the engineer and the
maintainability reviewer follow the guide of each convention the repository
uses, which every agent's briefing carries (see
[Convention guides](hooks.md#convention-guides)). A project's own
convention reaches them the same way as a built-in one.

Skills marked for agents are hidden from your `/` menu; you can still read
them in `plugin/skills/`.

## Feedback

`/millennium:feedback` records friction with millennium itself: a rule that
blocked right work, an instruction an agent misread, a repeated loop, a missed
defect. It is not for bugs in your project.

Entries go in `docs/millennium-feedback.md` in your project: what happened,
what it cost, the skill, agent, check or hook involved, the millennium
version, and a suggestion. When the same friction comes back, its entry is
updated. The skill leaves out source code, secrets and personal data, and
sends nothing anywhere: you decide what to share.

Only your session and the tech lead write the file; other agents name
friction in their reports.

## Reviewer reports

Every reviewer ends with one JSON object, so findings can be triaged and
logged the same way:

```json
{
  "reviewer": "correctness-reviewer",
  "mode": "correctness-review",
  "base": "<commit>",
  "head": "<commit>",
  "verdict": "changes-requested",
  "findings": [
    {
      "id": "CR-1",
      "severity": "high",
      "origin": "introduced",
      "category": "edge-case",
      "file": "services/cart/internal/domain/total.go",
      "line": 42,
      "title": "Total of an empty cart is NaN",
      "evidence": "average divides by len(items) without a zero check",
      "failure_scenario": "GET /cart/total on a new cart returns NaN; AC-3 requires 0",
      "suggested_fix": "return 0 for an empty cart before dividing",
      "proof": "internal/domain/total_empty_test.go fails: got NaN, want 0"
    }
  ],
  "not_reviewed": ["db/017.sql: needs a database to judge"]
}
```

Severities: `critical` (data loss, breach, main path broken), `high` (a
criterion or security requirement not met, a bug users will hit), `medium`
(a less common path, or a defect that will cause bugs soon), `low`. A
verdict is `approved` only without critical, high or medium findings that
are `introduced` or `worsened`; pre-existing ones are reported but do not
block it.

Every finding carries an `origin`: `introduced` (the change adds the
problem), `worsened` (it was there before, and the change makes it reachable,
more likely or worse) or `pre-existing` (it was there before, and the change
leaves it as it was). A reviewer that cannot tell says `introduced`. The
lead files pre-existing findings as follow-ups by default (see Triage
above), so a review that follows a threat into neighbouring code does not
grow the change.

## The engine from an agent's shell

The plugin has no `bin/` directory (claude.ai and Cowork refuse plugins that
have one), so `millennium-code-qc` is not on agents' `PATH`. The session-start
context names the launcher's full path, and the skills use
`"${CLAUDE_PLUGIN_ROOT}/scripts/millennium-code-qc"`, which Claude Code fills in.
In pi, the `millennium` section of the system prompt names the command, and
the agents run through the `millennium_agent` tool; see [pi](pi.md).

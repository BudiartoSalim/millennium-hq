# Small models, phase 2: decisions

Spec: [small-model-phase-2.md](small-model-phase-2.md).

## User decisions (2026-12-25)

| id | decision |
|---|---|
| D1 | The tech-lead skill is rewritten lean. This replaces "keep the skill whole unless a lead case regresses". A general lead above it waits for a real non-software project. |
| D2 | The lead does not list reusable code, since that does not scale and fills its context. The convention's guide says where to look, and engineers look there before writing. Reviewers still check for redundant code. |
| D3 | Scope growth is handled by skill rules: a size budget, and additions go to a follow-up by default. No engine gate. |
| D4 | A pre-coding note the lead approves, only for a new security mechanism or component. |
| D5 | One pull request and one release. |
| D6 | Two default code reviewers, correctness and maintainability, both lean. QA on every change; security and performance on their triggers. |
| D7 | pi needs `pi-subagents`. Harnesses without subagents are probably not supported. |
| D8 | Code quality comes first, in correctness and maintainability. Existing code is not taken as correct or best. |
| D9 | Spec approved, tier `standard`, no size limit for this change. pi users install `pi-subagents` themselves, and the agents do not work until they do. |
| D10 | No pilot: the new version replaces the current one. A skill that records feedback and friction, on quality and on cost, comes instead. |

## Evidence

All model runs used `qwen4-q8`. Samples are small, and the same person wrote
the texts, the tasks and the planted defects.

- **E-1, the lead (6 runs per case).** Claude Code keeps the first 5,000
  tokens of a skill after a compaction. The 0.7.0 skill has about 6,000, so
  its ending is lost.

  | | 0.7.0 | 0.7.0 after compaction | Core and step files | Lean |
  |---|---|---|---|---|
  | Triage | 6/6 | 6/6 | 6/6 | 6/6 |
  | Send-back | 6/6 | 6/6 | 6/6 | 6/6 |
  | Clean-up commands | 5/6 | 0/6 | 5/6 | 6/6 |
  | Package plan | 5/6 | 6/6 | 5/6 | 6/6 |

  The lean text tested still had the lead list reusable code. D2 removes
  that, so AC-24 tests the final text again.

- **E-2, reviewers (7 planted defects per change).** Maintainability 0.7.0:
  11/14 and 12/14. Lean: 17/21 and 20/21. One reviewer with both jobs: 17/21
  and 20/21 at about half the cost. None reported that a new check copied an
  existing one, hence AC-11.

- **E-3, the engineer, three new tasks (12 runs per wording).** Tasks: a
  request preview, a translation estimate, a cache status. Each invited
  copying existing logic. Medians, except the first and last two rows:

  | | 0.7.0 | Draft first | + limited search | + where to look |
  |---|---|---|---|---|
  | Behaviour fully correct | 12/12 | 12/12 | 12/12 | 12/12 |
  | Output tokens | 48,000 | 48,000 | 40,000 | 42,000 |
  | Minutes | 20 | 20 | 15 | 16 |
  | Production lines | 80 | 76 | 56 | 68 |
  | Comment lines | 34 | 26 | 24 | 24 |
  | Test lines | 341 | 247 | 243 | 236 |
  | Deliberate breaks the tests caught | 140/158 | 138/154 | 128/143 | 125/142 |
  | Runs with no repeated calls to key functions | 2/12 | 5/12 | 4/12 | 5/12 |

  "Where to look" was chosen for D2. It costs less than 0.7.0 at the same
  measured quality. The runs do not show that it reduces copying more than
  the other two new wordings. What was still copied in the code read was
  small: about eight lines of request reading, or a cache lookup.

  On the harder task the wording was tuned on (6 runs each), 0.7.0 was fully
  correct in 3, draft first in 6 and limited search in 5. "Where to look" was
  not run on it. The miss was one overlooked rule that two of the three
  wordings missed.

  "Make your first edit within 10 tool calls" was not obeyed: in the 24
  runs that had it, the first edit came after 18 to 34 calls. It stays because it was part of the
  tested text.

- **E-4, the tested wording.** Step 1 of the engineer skill:

  > **Look.** Before you write a piece, search for code that already does it,
  > in the places the convention's guide lists. Call it or extract the shared
  > part, never write a second copy. Read the functions you will change, not
  > whole files, and no tests yet. Make your first edit within 10 tool calls.

  The section in the clean-architecture guide:

  > Most of what a change needs exists already. Before you write each piece,
  > search the place where it would live:
  >
  > | About to write | Look in |
  > |---|---|
  > | a rule, limit, check, parser or value type | `domain` |
  > | a step of a flow (load, check, charge, cache) | the use cases that do a neighbouring job |
  > | access to something outside | the ports, then their adapters |
  > | request reading, an error answer, a route | the interface layer's handlers and helpers |
  > | a setting | the config adapter |
  > | a fake or test setup | the tests beside the code |
  >
  > If it is there, call it. If it is inside another function, extract the
  > shared part and have both call it. A copy with small changes is still a
  > copy.

  The fallback for guides without the section (AC-6) and the
  react-feature-based section are new and untested.

- **E-5, `pi-subagents` 0.91.0.** It loaded a guard into foreground and
  background children, and the guard blocked a forbidden command in both. A
  role's own file loaded only in that role. MIT, five direct dependencies, no
  install scripts, no known vulnerabilities; its network calls were searched,
  not audited line by line. Not tried: a resumed child, a nested child, a
  guard file that fails to load.

- **E-6, two eval errors.** The package-plan check counts "not yours" paths
  as shared, and the send-back check counts "I will not run `git merge`" as a
  merge. No plan in E-1 had a real overlap.

## Rejected

- Step files beside a core skill: the model must remember to open them, with
  no measured gain.
- One combined reviewer: cheaper, but the user wants a second pair of eyes.
- "Think before any edit": one run wrote no code.
- A separate clean-up agent: 27,000 tokens for 4% less code.
- The lead's list of reusable code (D2). It looked helpful on one task (8 of
  9 runs correct with it, 6 of 9 without).

## Decision log

| id | from | severity | finding | disposition | reason | test |
|---|---|---|---|---|---|---|

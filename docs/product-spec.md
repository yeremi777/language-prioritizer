# Language Prioritizer — Product and Domain Specification

**Document type:** Product concept, requirements, and backend-domain specification  
**Version:** 0.2  
**Status:** Working baseline for agent-assisted specification and implementation  
**Project name:** Language Prioritizer  
**Suggested repository name:** `language-prioritizer`  
**Primary implementation language:** Go  
**Initial delivery:** Backend-first, local development  
**Primary objective:** Build a deterministic, explainable system that prioritizes multiple language-learning paths and produces a sustainable study plan.

---

## 1. Executive summary

Language Prioritizer is a backend-first language-learning management and planning system. It helps a learner decide:

1. Which languages are currently active learning commitments.
2. Which learning path or activity should be progressed next in each language.
3. How the available weekly study time should be distributed.
4. When and where learning sessions should be scheduled.
5. How the plan should change when priorities, availability, milestones, or actual progress change.

The core product is not a language-teaching platform. Existing courses, textbooks, websites, videos, dictionaries, and exercises remain the learning materials. Language Prioritizer manages the learner's learning paths, constraints, study allocation, schedule, history, and progress evidence.

The principal engineering differentiator is an explainable planning engine. It should return a structured plan and explain why each language and activity received its recommendation. A future web or mobile client should consume this result through a stable API; it should not reimplement planning rules.

The initial implementation is a Go backend. The product specification intentionally does not prescribe a Go framework, repository directory structure, ORM, SQL library, migration tool, or specific architecture pattern. Those decisions are owned by the implementation agent and the developer's existing Go project conventions.

## 2. Product vision

Help people maintain sustainable progress across multiple language-learning goals by turning their learning objectives, course structures, time constraints, and real study history into an adaptable weekly plan.

### 2.1 Product principles

- **Consistency over intensity:** Prefer a sustainable routine over an overloaded plan.
- **Learner control:** Recommendations are advisory. The learner can review, accept, edit, or reject a generated plan.
- **Explainability:** Every allocation and scheduling decision should have a traceable reason.
- **Configuration over hardcoding:** Limits, priorities, weights, and scheduling constraints should be configurable.
- **Prerequisite-aware progression:** Do not recommend a lesson whose required prerequisites are incomplete.
- **Plan versus reality:** Preserve the difference between what was planned and what was actually studied.
- **Historical integrity:** Regenerating a future plan must not rewrite completed sessions or past plans.
- **Backend as the source of truth:** Planning, validation, scoring, allocation, and schedule generation live in the backend.
- **AI is optional:** The MVP must work without an AI model. Deterministic business rules must not depend on AI.
- **Incremental delivery:** Build a reliable backend workflow before investing in a polished user interface.

## 3. Product goals and non-goals

### 3.1 Goals

The system should:

- Manage several languages with different statuses and proficiency frameworks.
- Apply a configurable maximum number of active learning languages.
- Store learning resources and structured learning paths.
- Represent course hierarchy and prerequisites.
- Track learner goals, milestones, and weekly study targets.
- Calculate explainable language-priority scores.
- Allocate a finite weekly study budget subject to constraints.
- Select eligible learning activities from each language path.
- Schedule activities into available time slots without conflicts.
- Record actual study sessions and skill evidence.
- Compare planned learning with actual learning.
- Recalculate future plans after meaningful changes.
- Expose planning results through stable, versioned APIs.

### 3.2 Non-goals for the first MVP

The MVP does not need to:

- Teach a language or replace existing courses.
- Generate a full curriculum using AI.
- Provide real-time AI tutoring or conversation practice.
- Automatically assess formal CEFR, JLPT, HSK, or other proficiency levels.
- Guarantee a globally optimal timetable.
- Enforce a universal limit on how many languages a human can learn.
- Include a sophisticated frontend before the backend planning workflow is usable.
- Include social learning, public profiles, leaderboards, or collaboration.
- Integrate with every external learning platform.
- Automatically import completion data from Duolingo or other services.

## 4. Target users and initial learner profile

### 4.1 Initial product audience

The first operational user is the project owner. The domain should avoid assumptions that prevent future multi-user support, but user authentication and multi-tenant deployment are not prerequisites for the first local MVP.

### 4.2 Initial language profile

| Language | Current status | Initial learning mode | Current level / description | Structured planner participation |
|---|---|---|---|---|
| Indonesian | Native | `native` | Native language | No |
| English | Comfortable / proficient for work | `exposure_only` | Improves through daily use | No dedicated scheduled curriculum |
| Japanese | Existing learner | `active` | Approximately JLPT N3 | Yes |
| Dutch (Netherlands) | Beginner | `active` | A0 | Yes |
| Mandarin | Beginner | `active` | Absolute beginner | Yes |
| Cantonese (Hong Kong) | Beginner | `active` | Absolute beginner | Yes |

The active learning set initially contains four languages: Japanese, Dutch, Mandarin, and Cantonese.

English remains an everyday-use activity rather than a formal scheduled course. Indonesian is the learner's native language. Duolingo is already an independent daily habit and must not be duplicated as a required structured session in the planner.

### 4.3 Initial learning priorities

- Japanese: continue structured development from approximately N3 using the learner's separate Japanese roadmap. Do not invent its detailed curriculum or study-hour allocation when that roadmap has not been supplied.
- Dutch: establish the beginner foundation, progressing from A0 toward A1 and A2, with B1 as a future objective.
- Mandarin: beginner, structured learning using the selected New HSK 3.0-oriented pathway and supporting materials.
- Cantonese: beginner Hong Kong Cantonese, with Hong Kong pronunciation, Jyutping, and Traditional Chinese.
- English: natural improvement through work and daily consumption, not another formal study timetable.
- Indonesian: native language; no structured learning plan required.

## 5. Configurable active-language limit

The maximum number of active languages is an application/deployment configuration, not a hardcoded product constant and not a universal statement about human capability.

### 5.1 Default configuration

Use the following conceptual environment setting:

```dotenv
MAX_ACTIVE_LANGUAGES=5
```

Rules:

- The default value is `5` when no value is supplied.
- A positive integer defines the maximum active-language count for the running application.
- `0` means unlimited active languages.
- Negative values are invalid configuration and should prevent startup or fail configuration validation clearly.
- The limit is checked when a language transitions into the active state.
- Paused, native, and exposure-only languages do not count as active learning languages.
- The system must never deactivate or pause an existing language automatically when the limit is reached.
- If activation would exceed the configured limit, return a clear conflict result with the current count and configured maximum.
- The limit should be applied consistently by every application entry point that can activate a language (API, CLI, jobs, or future integrations).

The initial personal configuration uses a limit of five. Four languages are initially active, leaving one available active slot. Another deployment or user can change the configuration without changing source code.

### 5.2 Configuration scope

For the first local MVP, `MAX_ACTIVE_LANGUAGES` is a deployment-level configuration applying to the running instance. Do not build per-user overrides unless required by a later multi-user product decision.

If multi-user support is introduced later, the product may add a learner-level preference that is bounded by a platform-level maximum. That is a future extension, not an MVP requirement.

### 5.3 Limit error semantics

When the configured limit is reached, the API should return a conflict response similar to:

```json
{
  "error": {
    "code": "ACTIVE_LANGUAGE_LIMIT_REACHED",
    "message": "The maximum number of active learning languages has been reached.",
    "details": {
      "active_count": 5,
      "maximum_allowed": 5
    }
  }
}
```

When the setting is `0`, active-language count validation does not enforce a maximum.

Concurrent activation requests must not allow the active count to exceed the configured maximum. The implementation must choose an appropriate transaction/locking strategy for its persistence technology.

## 6. Language lifecycle and learning modes

A language record and a learner's participation in that language are different concepts. A language can exist in the system without being actively studied by a particular learner.

### 6.1 Initial participation modes

- `active`: included in priority calculation, time allocation, activity selection, and scheduling.
- `paused`: retained with history, but excluded from active prioritization and new scheduled sessions.
- `exposure_only`: recorded for context or informal exposure, but excluded from structured scheduling unless explicitly promoted to active.
- `native`: recorded as a native language and excluded from structured scheduling by default.

Changing a language from paused/exposure-only to active must run the active-language-limit validation. Moving an active language to paused should preserve its history and previously completed sessions.

A language status change must not erase resources, course progress, goals, evidence, or historical plans.

## 7. Learning resources and learning paths

### 7.1 Resource catalogue

A resource is an external or internal learning source, for example:

- Online course
- YouTube channel or playlist
- Website or exercise platform
- Textbook or workbook
- Dictionary or reference tool
- Audio course or podcast
- Tutor or conversation practice
- Self-created activity

A resource should contain, where applicable:

- Name/title
- Resource type
- URL or external reference
- Language and language variant
- Description and intended role
- Free/paid/optional designation where known
- Active/archived status
- Notes

The system should distinguish a primary course from supplementary exposure or reference tools. It must not assume every registered resource is mandatory.

### 7.2 Learning path

A learning path is an ordered or dependency-aware set of learning nodes associated with a language and optionally a resource.

Possible hierarchy:

`Path -> Level/Phase -> Module -> Unit -> Lesson -> Exercise/Assessment`

Not every resource needs every hierarchy level. The model should support both a simple sequence and a branching path.

### 7.3 Learning node types

Suggested node types:

- `course`
- `phase`
- `level`
- `module`
- `unit`
- `lesson`
- `exercise`
- `revision`
- `assessment`
- `practical_task`

Each node may have:

- Title and description
- Parent node
- Sequence or ordering metadata
- Estimated duration
- Learning objectives
- Skill categories
- Completion criteria
- Resource reference
- Prerequisites
- Optional/required designation
- Status and completion evidence

### 7.4 Prerequisite model

Represent prerequisites as a directed acyclic graph (DAG), or an equivalent model that enforces the same rules.

- A node may have zero or more prerequisites.
- A node is eligible only when all required prerequisites are complete, unless a future explicit exemption policy is configured.
- The system must detect and reject dependency cycles.
- A learning path may have parallel branches.
- Completing a node can make downstream nodes eligible, but must not automatically mark them complete.

The learning-path engine must be independent of the priority/allocation engine. It answers which activities are eligible; prioritization decides which language receives attention; scheduling decides when eligible activities fit.

## 8. Learning skills and evidence

The system should support skill tracking without assuming every language uses identical proficiency frameworks or curricula.

Suggested skill dimensions:

- Grammar
- Vocabulary
- Listening
- Speaking
- Pronunciation
- Reading
- Writing
- Conversation / practical use

A language or learning path may use a relevant subset. For example, the Cantonese path should explicitly support Jyutping and Hong Kong pronunciation practice. Mandarin can record Pinyin and Mandarin pronunciation practice. Do not merge the two systems.

Skill evidence may come from:

- Self-assessment
- Completed exercise
- Quiz or test result
- Written task
- Speaking/recording review
- Listening comprehension activity
- Teacher/tutor feedback
- Formal exam result

An evidence record should identify its source, date, skill, result/scale, and optional notes. A completed lesson is not automatically proof of mastery.

Formal frameworks must remain distinct:

- Dutch: CEFR checkpoints such as A1 and A2.
- Japanese: JLPT-oriented checkpoints such as N3 and N2.
- Mandarin: the selected HSK pathway, with version/level recorded where applicable.
- Cantonese: course phases and explicit practical outcomes; do not invent a universal CEFR or examination mapping.

The system should store framework and level as structured labels, not assume all proficiency levels are numerically comparable.

## 9. Learner goals, time budget, and availability

### 9.1 Weekly budget

The initial structured-learning budget is **270 minutes per week**, allocated across active language tracks. This is a provisional starting point and must be configurable.

A separate weekly review of approximately 15 minutes is a planning/administrative activity and is outside the 270-minute language-study budget unless the learner chooses otherwise.

Daily Duolingo use and natural English exposure are outside the structured-study budget.

### 9.2 Initial language targets

| Language | Initial weekly target | Initial sessions |
|---|---:|---:|
| Japanese | 90 minutes | 2 |
| Dutch | 90 minutes | 2 |
| Mandarin | 45 minutes | 1 |
| Cantonese | 45 minutes | 1 |
| **Total** | **270 minutes** | **6** |

These values are initial learner configuration, not fixed constants in the algorithm. Japanese allocation should be revisited when the detailed Japanese roadmap is incorporated.

### 9.3 Initial suggested weekly pattern

This is an editable baseline, not a mandatory schedule:

| Day | Language/activity | Planned duration |
|---|---|---:|
| Monday | Japanese | 45 minutes |
| Tuesday | Dutch | 45 minutes |
| Wednesday | Rest / optional light review | Optional |
| Thursday | Mandarin | 45 minutes |
| Friday | Japanese | 45 minutes |
| Saturday | Dutch | 45 minutes |
| Sunday | Cantonese | 45 minutes |
| Sunday | Weekly review | 15 minutes, outside study budget |

The scheduler must allow the learner to change days, times, session lengths, and availability.

### 9.4 Availability and session constraints

The learner should be able to configure:

- Available days and time windows
- Preferred study days
- Preferred session duration
- Minimum viable session duration (initial suggestion: 10 minutes)
- Maximum sessions per day
- Preferred rest days
- Optional spacing between sessions
- Weekly study budget
- Minimum, target, and maximum weekly minutes by language

A minimum session is a short valid activity for busy days. It must be recorded using its actual duration and must not be counted as a full planned session duration.

## 10. Planning engine overview

The planning engine should consist of separable logical stages:

1. Configuration and eligibility validation.
2. Active-language selection.
3. Learning-path eligibility evaluation.
4. Language-priority scoring.
5. Weekly time allocation.
6. Activity selection.
7. Calendar/time-slot scheduling.
8. Constraint validation.
9. Plan explanation and result construction.
10. Plan persistence/versioning when requested.

Each stage should have explicit inputs, outputs, failure conditions, and unit tests. The algorithm must be deterministic for identical inputs, configuration, history snapshot, and algorithm version.

### 10.1 Eligibility validation

Before scoring:

- Validate active-language count against `MAX_ACTIVE_LANGUAGES` unless it is unlimited (`0`).
- Exclude paused, exposure-only, and native languages from structured prioritization.
- Validate that active languages have usable planning settings.
- Validate weekly time budget and allocation constraints.
- Validate learning-path dependency integrity.
- Report incomplete configuration rather than inventing data.

### 10.2 Language-priority signals

The initial model may use five normalized signals, each between 0 and 1:

| Signal | Initial weight | Meaning |
|---|---:|---|
| Strategic priority | 30% | How important the learner says the language is |
| Target deficit | 25% | How far recent actual study is below the intended target |
| Milestone urgency | 15% | How relevant/near an explicitly configured milestone is |
| Skill gap | 20% | Difference between target skills and recent demonstrated evidence |
| Neglect | 10% | Time since meaningful practice, subject to sensible caps |
| **Total** | **100%** | |

Initial score:

`priority_score = 0.30*strategic_priority + 0.25*target_deficit + 0.15*milestone_urgency + 0.20*skill_gap + 0.10*neglect`

These weights are provisional starting parameters, not scientifically validated predictors of language acquisition. They must be configurable and versioned. The system should expose the signal breakdown and the resulting score in its explanation.

#### Target deficit

One possible initial formula is:

`target_deficit = clamp((target_weekly_minutes - recent_actual_average_minutes) / target_weekly_minutes, 0, 1)`

Use a configurable recent-history window, initially four weeks. If the target is zero or missing, the signal must use an explicit fallback/validation rule rather than divide by zero.

#### Milestone urgency

Use only milestones that have a configured target date or explicit urgency. A possible initial method maps remaining time to a configurable urgency horizon and caps the score. Do not infer that a milestone is urgent merely because it exists.

#### Skill gap

Estimate from configured target skill levels versus recent skill evidence. Evidence types and scales must be comparable within a skill/framework before calculating a gap. Missing evidence should be treated as unknown, not automatically as failure or mastery.

#### Neglect

Measure elapsed time since the last meaningful practice, with a configurable cap. A short gap should not produce an unlimited score increase.

### 10.3 Score explainability

For every language, retain/output:

- Overall priority score
- Each normalized signal value
- Each signal weight
- Any missing-data/fallback indicators
- Reason codes
- Human-readable explanation
- Algorithm and weight-profile version

Possible reason codes include:

- `BELOW_WEEKLY_TARGET`
- `MILESTONE_APPROACHING`
- `SKILL_GAP_IDENTIFIED`
- `PRACTICE_OVERDUE`
- `STRATEGIC_PRIORITY_HIGH`
- `PROTECTED_MINIMUM`
- `ALLOCATION_CAPPED`
- `INSUFFICIENT_AVAILABILITY`

The explanation should describe the actual inputs. Do not return a generic explanation that contradicts the computed result.

## 11. Weekly time-allocation rules

Each active language may define:

- `min_weekly_minutes`: protected minimum, if configured.
- `target_weekly_minutes`: desired baseline.
- `max_weekly_minutes`: maximum allowed allocation.

All values must be non-negative, and minimum must not exceed maximum. The target should be within the configured range, unless a clear configuration policy explicitly permits otherwise.

### 11.1 Allocation requirements

The allocator must:

1. Start from validated active-language settings.
2. Validate the total weekly budget.
3. Ensure the sum of protected minimums does not exceed the available budget, unless the product explicitly supports a conflict-resolution mode. MVP behavior should report a conflict rather than silently break minimums.
4. Distribute available minutes while respecting per-language minimum and maximum values.
5. Use priority scores to distribute flexible time.
6. Preserve baseline target proportions when scores are equal, where possible.
7. Respect the configured allocation unit (initial suggestion: 15 minutes).
8. Use deterministic rounding, such as largest-remainder allocation with stable tie-breaking.
9. Never exceed the weekly budget or a language maximum.
10. Leave minutes unallocated if all eligible languages reach their maximum or if constraints prevent further allocation.
11. Return clear warnings/conflicts when the requested budget cannot be allocated as configured.

### 11.2 Initial algorithm approach

Use a deterministic constrained weighted-allocation approach (for example, capped weighted water-filling) rather than a hardcoded table or arbitrary manual percentages.

A possible initial allocation weight is derived from the target proportion and a bounded priority modifier. The exact function must be documented, testable, and configurable. If all priority scores are equal, the result should preserve the learner's baseline target proportions as closely as allocation units and caps permit.

The implementation agent should specify the exact allocation function, prove its invariants with tests, and document how it handles ties, caps, budget shortfalls, and rounding before implementation.

### 11.3 Allocation invariants

- Sum of allocations must be less than or equal to the available budget.
- Every allocation must be at least its configured protected minimum when the plan is valid.
- No allocation may exceed the language's configured maximum.
- Inactive languages receive zero new allocation.
- Repeated runs with identical inputs and algorithm version produce identical results.
- Rounding must not create extra minutes beyond the budget.

## 12. Activity selection

After language-level minutes have been determined, select eligible learning activities for each active language.

Candidate activity considerations:

- Prerequisites are complete.
- Activity belongs to the learner's selected active learning path.
- Activity has not already been completed, unless it is revision/repetition.
- Activity supports a current goal or milestone.
- Activity addresses an evidenced skill gap where relevant.
- Activity duration is compatible with available session lengths.
- Activity is not optional/archived unless selected by the learner or a policy.

Activity selection must not confuse lesson completion with skill mastery. Revision and assessment activities should remain available after a lesson is completed.

## 13. Weekly scheduling

The scheduler receives language allocations, selected activities, availability windows, session preferences, and rest constraints.

### 13.1 MVP scheduling strategy

Begin with a deterministic heuristic/greedy scheduler. A globally optimal solver is not required for the first release.

The scheduler should:

- Fit sessions into configured availability windows.
- Avoid overlapping sessions.
- Respect session duration and minimum-session settings.
- Avoid exceeding daily session limits.
- Distribute repeated sessions where possible.
- Respect preferred rest days where possible.
- Preserve a sensible separation between demanding sessions when configured.
- Return unscheduled minutes and warnings rather than creating invalid sessions.
- Explain why a requested session could not be placed.

The implementation must document its tie-breaking and candidate-ordering rules so the result is deterministic.

### 13.2 Planned versus actual sessions

These are separate records:

- A **planned session** is an intention in a generated schedule.
- An **actual study session** records what the learner really did.

Actual duration may be shorter or longer than planned duration, subject to validation. Completing a planned session must not falsify its planned duration. A learner may record a short minimum session without claiming to have completed a longer planned session.

### 13.3 Manual overrides

The learner must eventually be able to move, skip, or modify a planned session. Manual changes should be recorded as overrides and should not rewrite the original generated plan snapshot. A future regeneration should be able to preserve or explicitly replace manual overrides according to a chosen policy.

## 14. Plan generation, persistence, and history

Support a preview workflow and a persisted-plan workflow.

- **Preview:** calculate a proposed plan without committing it as the current plan.
- **Generate draft:** persist a draft plan and its allocations/sessions.
- **Publish/confirm:** mark a draft as the learner's accepted plan.
- **Regenerate:** create a new plan version; do not overwrite historical plans.

A plan should retain enough information to explain/reproduce the result:

- Learner configuration snapshot
- Active-language set
- Weekly budget and availability snapshot
- Priority signal values and weights
- Allocation results
- Chosen activities
- Schedule result
- Warnings and conflicts
- Algorithm version
- Weight/policy profile version
- Generation timestamp

Historical plans and completed actual sessions must remain intact when future plans are recalculated.

## 15. Backend/API product contract

The backend is the source of truth for planning decisions. A future browser frontend should need to submit configuration and display the returned result, not reimplement the algorithm.

The API should be versioned (initial conceptual prefix: `/api/v1`). Exact framework, routing, middleware, folder structure, naming conventions, and implementation choices are left to the Go implementation agent.

### 15.1 Core conceptual endpoints

| Method | Endpoint | Purpose |
|---|---|---|
| `GET` | `/healthz` | Service health check |
| `GET` | `/api/v1/profile` | Retrieve learner planning profile |
| `PATCH` | `/api/v1/profile` | Update learner settings |
| `GET` | `/api/v1/languages` | List supported languages |
| `GET` | `/api/v1/learner/languages` | List the learner's languages and statuses |
| `POST` | `/api/v1/learner/languages` | Add/activate a learner language |
| `PATCH` | `/api/v1/learner/languages/{id}` | Change language status or planning settings |
| `GET/POST` | `/api/v1/resources` | List/create learning resources |
| `GET/POST` | `/api/v1/learning-paths` | List/create learning paths |
| `POST` | `/api/v1/learning-paths/{id}/nodes` | Add learning nodes |
| `POST` | `/api/v1/learning-nodes/{id}/prerequisites` | Add prerequisites |
| `POST` | `/api/v1/plans/preview` | Calculate a plan without persistence |
| `POST` | `/api/v1/plans` | Generate/persist a draft plan |
| `GET` | `/api/v1/plans/{id}` | Retrieve a plan and its explanations |
| `POST` | `/api/v1/plans/{id}/publish` | Accept/publish a draft plan |
| `POST` | `/api/v1/study-sessions` | Record actual study |
| `GET` | `/api/v1/progress/summary` | Retrieve learner progress overview |

These are conceptual contracts. The agent may recommend refinements, but should preserve the product behaviors and explain any API changes.

### 15.2 Planning request example

```json
{
  "week_start": "2026-12-21",
  "total_budget_minutes": 270,
  "allocation_unit_minutes": 15,
  "strategy": "adaptive",
  "respect_protected_minimums": true
}
```

The week start and time zone must be validated. Weekly review time is outside the 270-minute study budget by default.

### 15.3 Planning response requirements

The response should include:

- Plan identifier when persisted (or a preview identifier if appropriate)
- Plan status (`preview`, `draft`, `published`, etc.)
- Generation timestamp
- Algorithm version
- Budget summary (available, allocated, unallocated)
- Active-language count and configured maximum/unlimited status
- Per-language allocation
- Per-language priority score and signal breakdown
- Reason codes and human-readable explanations
- Scheduled sessions with date/time, language, activity, duration, and status
- Unscheduled activities/minutes
- Warnings and constraint conflicts

Example response shape:

```json
{
  "plan_id": "example-id",
  "status": "draft",
  "algorithm_version": "priority-v1",
  "generated_at": "2026-12-17T10:00:00Z",
  "learner": {
    "active_language_count": 4,
    "max_active_languages": 5
  },
  "budget": {
    "available_minutes": 270,
    "allocated_minutes": 270,
    "unallocated_minutes": 0
  },
  "language_allocations": [
    {
      "language_code": "nl-NL",
      "language_name": "Dutch",
      "priority_score": 0.82,
      "signal_breakdown": {
        "strategic_priority": 0.8,
        "target_deficit": 0.9,
        "milestone_urgency": 0.7,
        "skill_gap": 0.8,
        "neglect": 0.5
      },
      "target_minutes": 90,
      "allocated_minutes": 105,
      "reason_codes": [
        "BELOW_WEEKLY_TARGET",
        "MILESTONE_APPROACHING"
      ],
      "explanation": "Additional flexible time is recommended because recent study is below target and a configured milestone is approaching."
    }
  ],
  "sessions": [],
  "warnings": []
}
```

The values above are illustrative only. They are not a calculated recommendation for the initial learner.

### 15.4 API consistency

Use consistent error objects with stable machine-readable codes. Suggested semantics:

- `400` for malformed or semantically invalid planning requests.
- `404` for unknown resources.
- `409` for active-language-limit, scheduling, or state conflicts.
- `422` for structured validation failures where appropriate.
- `500` for unexpected internal errors.

Do not expose implementation details, SQL errors, secrets, or stack traces in public API responses.

## 16. Backend processing flow

The following is the expected conceptual flow for generating a plan:

```mermaid
flowchart TD
    A[API Client] --> B[Submit Plan Preview Request]
    B --> C[Validate Request and Configuration]
    C --> D[Load Learner Profile and Active Languages]
    D --> E[Validate Configured Active-Language Limit]
    E --> F[Load Goals, Learning Paths, Availability, and History]
    F --> G[Validate Learning Prerequisites]
    G --> H[Calculate Language Priority Signals]
    H --> I[Calculate Priority Scores]
    I --> J[Allocate Weekly Study Budget]
    J --> K[Select Eligible Learning Activities]
    K --> L[Schedule Activities into Available Slots]
    L --> M[Validate All Constraints]
    M --> N[Build Explanations and Warnings]
    N --> O[Return Structured Plan Result]
    O --> P[Future Frontend Renders Result]
```

If a validation or planning constraint fails, return a meaningful conflict/warning result. Do not silently skip required rules.

## 17. Future frontend integration requirements

The frontend is a follow-up project. The backend should nevertheless make integration straightforward.

The API response should be sufficient to display:

- Overall weekly budget and utilization
- Active languages and each allocation
- Priority score and reasons
- Weekly calendar/session list
- Learning-path progress and next eligible activities
- Warnings, conflicts, and unallocated time
- Historical plan comparison

The frontend should not calculate priority scores or allocate minutes. It may provide user controls and display backend results.

A browser-based responsive interface is preferred so the product can later be used from a Mac, desktop browser, or mobile browser without creating separate native applications.

## 18. AI integration — later phase only

AI is not required for the MVP and must not be used to make core scheduling decisions.

Potential future uses:

- Summarize learner session notes.
- Identify recurring mistakes from learner-provided evidence.
- Generate revision exercises based on completed lessons.
- Explain progress patterns.
- Suggest activities from the learner's existing curriculum.
- Draft weekly review summaries.

AI suggestions must be distinguishable from verified learning evidence and deterministic planner output. Do not allow AI to mark lessons complete, change language status, or silently rewrite plans.

## 19. Non-functional requirements and quality attributes

- **Determinism:** identical inputs, configuration, history snapshot, and algorithm version should produce identical planning results.
- **Explainability:** each recommendation should expose score components and reason codes.
- **Correctness:** allocation and schedule invariants must be tested.
- **Data integrity:** constraints and transactions must protect core records.
- **Maintainability:** business rules should be separable from transport and persistence concerns.
- **Testability:** scoring, allocation, prerequisite validation, and schedule logic should be unit-testable without a live database.
- **Portability:** local development should be reproducible from documented setup steps.
- **Observability:** logs should make plan generation and failures diagnosable without leaking private learner notes.
- **Versioning:** algorithm and policy versions must be recorded on generated plans.
- **Time correctness:** store instants consistently and respect the learner's configured time zone when building weekly schedules.
- **Security:** do not commit credentials; validate inputs; avoid exposing internal errors.
- **Backup/export:** learner data should be exportable before any cloud-sync feature is introduced.

## 20. Acceptance criteria for the first meaningful MVP

The backend MVP is considered useful when it can:

1. Store a learner profile and configurable planning preferences.
2. Store languages with `active`, `paused`, `exposure_only`, and `native` statuses.
3. Enforce `MAX_ACTIVE_LANGUAGES` from configuration, defaulting to five; support `0` for unlimited.
4. Preserve all existing language and learning history when a language is paused.
5. Register resources and learning paths.
6. Represent learning nodes and prerequisites.
7. Reject cyclic prerequisites.
8. Identify the next eligible activities for a language.
9. Calculate normalized language-priority signals and an explainable overall score.
10. Allocate a configured weekly budget while respecting minimums, targets, maximums, and allocation units.
11. Generate a conflict-free draft schedule from availability.
12. Return warnings when time or path constraints prevent a complete schedule.
13. Persist a generated plan with its algorithm/configuration snapshot.
14. Record actual study sessions separately from planned sessions.
15. Return a structured planning result that a future frontend can render without reimplementing business logic.
16. Pass unit tests for algorithm invariants and integration tests for persistence/state transitions.

## 21. Required algorithm test cases

At minimum, test the following scenarios:

### Active-language policy

- Default maximum is five when the environment variable is absent.
- A configured maximum of three permits three active languages and rejects a fourth.
- A configured maximum above five is honored.
- A value of zero permits unlimited active languages.
- A negative or invalid value fails configuration validation.
- Paused, native, and exposure-only languages do not count.
- Reactivating a paused language checks the limit.
- Concurrent activation attempts cannot exceed the configured limit.
- The system never automatically pauses an existing language.

### Priority scoring

- Scores remain between zero and one.
- Weights are validated and normalized/handled according to the documented policy.
- Missing evidence follows an explicit unknown-data policy.
- A zero or missing weekly target does not cause division by zero.
- Equal inputs produce equal scores.
- Each score includes a reproducible signal breakdown.

### Time allocation

- Allocated minutes do not exceed the budget.
- Protected minimums are respected in valid plans.
- A budget below the sum of minimums returns a conflict.
- Per-language maximums are never exceeded.
- Capped allocations redistribute remaining eligible time.
- Equal scores preserve target proportions as closely as possible.
- Allocation-unit rounding does not create extra minutes.
- Unallocatable time is reported rather than invented.
- Identical inputs produce identical allocations.

### Learning paths

- A node with incomplete prerequisites is ineligible.
- A node becomes eligible after all required prerequisites are complete.
- Cyclic dependencies are rejected.
- Parallel branches are supported.
- Completed lessons are not recommended as new lessons unless explicitly categorized as revision/repetition.

### Scheduling

- Sessions do not overlap.
- Sessions fit configured availability windows.
- Daily session limits are respected.
- Rest-day preferences are honored where feasible.
- Unschedulable minutes/activities are reported.
- Identical inputs produce identical schedules.

### Plan and study history

- Plan preview does not unintentionally persist a published plan.
- Draft generation retains algorithm and input snapshots.
- Regeneration does not rewrite past plans.
- Actual session duration is recorded independently from planned duration.
- A short session is not falsely counted as completion of a longer planned session.

## 22. Suggested development sequence

The implementation agent should turn this product specification into smaller implementation tasks. Suggested functional order:

1. **Foundation:** application startup, configuration, health check, local database, migrations, logging, and test setup.
2. **Learner and language management:** learner settings, language catalogue, statuses, configurable active-language cap, and seed data.
3. **Resources and learning paths:** resource records, paths, learning nodes, prerequisites, and DAG validation.
4. **Learning activity eligibility:** determine the next valid activities for each active language.
5. **Prioritization:** normalized signals, weighted score, explanations, and deterministic tests.
6. **Time allocation:** budget constraints, min/target/max, capped weighted allocation, deterministic rounding, and tests.
7. **Scheduling:** availability, session generation, overlap prevention, warnings, and tests.
8. **Study history and progress:** actual sessions, skill evidence, milestones, and weekly review.
9. **Plan persistence and API contract:** preview, draft, publish, history, and frontend-ready response.
10. **Portfolio readiness:** documentation, sample data, reproducible local setup, CI, and demonstration scenarios.
11. **Frontend:** build a responsive browser client only after the backend planning contract is stable.
12. **AI integrations:** evaluate only after useful learning history and reliable deterministic planning exist.

## 23. Instructions to the implementation/specification agent

Use this document as the product/domain source of truth when producing the detailed technical specification and implementation plan.

The agent should:

- Preserve the product intent and configurable active-language policy.
- Treat five as the default configuration value, not a hardcoded maximum.
- Implement `MAX_ACTIVE_LANGUAGES=0` as unlimited, unless it identifies a strong technical reason to propose a different explicit convention.
- Keep the backend-first and frontend-later delivery order.
- Keep the planner deterministic and explainable in the MVP.
- Separate language scoring, allocation, activity eligibility, and scheduling into independently testable responsibilities.
- Preserve the distinction between planned sessions and actual study sessions.
- Identify ambiguities and propose explicit decisions rather than silently inventing requirements.
- Avoid adding features that are outside the MVP without labeling them as future scope.
- Follow the developer's existing Go project structure and conventions. Do not impose a new directory layout or framework without first inspecting the existing project/reference conventions.
- Recommend Go libraries and implementation patterns based on the project's existing conventions and the smallest suitable dependency set.
- Produce implementation tasks small enough to build and test incrementally.

The agent may create separate PRD, architecture, domain model, database, API, algorithm, test strategy, and implementation-plan documents from this source. Those documents should remain consistent with this specification.

## 24. Open decisions for later refinement

These decisions do not block the initial domain work, but must be explicit before the relevant implementation phase:

- Exact priority-signal normalization formulas and configurable weights.
- How unknown or sparse skill evidence affects skill-gap scoring.
- Exact milestone-urgency horizon and scaling.
- Exact weighted-allocation function and tie-breaking policy.
- Whether target minutes are soft targets or stronger allocation anchors.
- Exact scheduling heuristic and session split rules.
- Policy for preserving manual overrides during plan regeneration.
- Whether the active-language cap should ever become learner-specific in a multi-user deployment.
- Authentication and multi-user support.
- Cloud synchronization and deployment.
- Exact Go framework, persistence libraries, migration tooling, and project structure.

These decisions should be captured as documented technical decisions when the relevant feature is designed.

---

**End of specification.**

# Minimal complete planner

## Goal

Provide an authenticated backend that a web or mobile client can use to save availability, create and accept a weekly study plan, record actual study, and read progress.

## Current state

User, learner, participation, language and learning-path APIs exist. Scoring, allocation and scheduling exist as Go packages. The planner workflow and its stored records are new work. The earlier specifications remain the contract for the engines and existing APIs.

## Non-goals

Client UI, deployment, notifications, calendar sync, recurring availability, manual session moves, timers, skill evidence, milestone management and policy editing. No new value is required in `.env`.

## Acceptance criteria

- **AC-1 — Ownership and setup.** Every new route uses the current authenticated learner. A learner explicitly confirms a valid time zone before planning. The profile retains budget, allocation unit and session lengths. Active languages and their saved ranks and minute settings remain the planner inputs. Foreign records return 404.
- **AC-2 — Availability.** `GET` and `PUT /api/v1/availability/{week_start}` read or replace one Monday–Sunday week of dated RFC 3339 windows. PUT requires `{time_zone, windows}` and the confirmed profile zone. Reject invalid offsets, overlap and out-of-week windows. A missing record is different from a saved empty list. Empty availability produces an explained unscheduled plan. The backend owns the saved windows.
- **AC-3 — Generate.** `POST /api/v1/plans` with `{week_start}` creates a saved draft for the current or a future week. Read a consistent learner snapshot and compose the existing scoring, allocation and scheduling engines. The server supplies evaluation time and policy versions. Clients do not submit scores, eligible activities or proposed sessions. Reject missing setup and allocation conflicts with useful errors. Keep the engines' unscheduled-minute warnings.
- **AC-4 — Read and accept.** `GET /api/v1/plans/{id}` returns the saved proposal after restart. `POST /api/v1/plans/{id}/publish` accepts a draft. `GET /api/v1/plans/current?week_start=YYYY-MM-DD` returns the accepted plan. Persist the effective inputs, results, time zone and versions. Publication is atomic, idempotent for the same plan, and yields at most one current accepted plan per learner/week. Reject a draft when planning inputs changed after generation. A future week can receive a replacement; a week already in progress keeps its accepted plan.
- **AC-5 — Actual study.** `POST /api/v1/study-sessions` records `{request_id, language_code, study_date, minutes, planned_session_id?}`. `GET /api/v1/study-sessions?week_start=YYYY-MM-DD` lists that week's records. The request ID prevents duplicate records on retry. Minutes are positive whole numbers and the date cannot be in the future. A linked planned session belongs to this learner and language. Actual minutes never alter planned minutes or complete an activity. Unplanned study is valid.
- **AC-6 — Progress and history.** `GET /api/v1/progress?week_start=YYYY-MM-DD` compares accepted daily targets with actual minutes by language and date, including actual-only study. Work on a different date does not satisfy an earlier daily target. The next plan uses recorded study to calculate target deficit and neglect; absent earlier history remains unknown. Milestone and skill inputs remain unknown under the existing scoring policy.
- **AC-7 — Client contract.** OpenAPI describes all new routes, payloads, authorization and errors in concise English and matches the embedded document. A web client may use a same-origin reverse proxy; a mobile client can call the API directly. No new configuration value is required for this workflow. All new responses use the existing JSON conventions.
- **AC-8 — Migration and end-to-end proof.** Add Goose migrations without changing the applied initial schema. Preserve existing users, learners and paths. Database constraints protect ownership and one current plan. Integration tests cover register, configure, save availability, generate, publish, log study, read progress and generate again, including a second user, retry and empty-availability cases.

## Data decisions

Keep existing learner and participation settings, path order, prerequisites and completion state. Keep optional proficiency and node metadata without making it required for planning. Add weekly availability, plans, planned sessions and actual study records. Store ownership and stable identifiers relationally; immutable engine snapshots and explanations may use JSONB. Progress is derived from accepted targets and actual records.

## Verification

```sh
make test
make test-integration
make vet
go build ./...
go test -race ./...
```

Demo: a repeatable sequence of documented HTTP requests performs AC-8 against an isolated test database. The demo is a use example; the tests are the gate.

## Decisions

Exact dated sessions use the existing scheduler. Availability is entered for each week. A saved draft is reviewed before publication. An accepted current-week plan remains fixed; actual study may differ from it. Duration-only study logs provide the first history signal. The backend owns the full planning cycle, and a future client only provides input and displays results.

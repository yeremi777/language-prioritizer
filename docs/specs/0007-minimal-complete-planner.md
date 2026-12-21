# Minimal complete planner

## Goal

Provide a backend that lets a web or mobile client configure study, save availability, generate and accept a weekly plan, record actual study, and retrieve progress without implementing planning rules or storing authoritative planning data itself.

## Authority and existing state

Settled on 2026-12-21 under the owner's explicit delegation to choose the recommended requirements. This document specifies future work. Implementation is not authorized by this documentation task.

User/session, profile, participation, catalogue, learning path, activity completion and eligibility APIs exist. Scoring, allocation and scheduling exist as pure Go packages. Availability, plans, actual study and progress have no persistence or HTTP workflow. The API binds to loopback and has no CORS handling. The ordinary Go suite passed during review using cached results; database integration and live client readiness were not established by that check.

## Relationship to existing specifications

This specification defines the next stage of the ongoing project. Existing specifications and ADRs remain applicable except for these explicit adjustments:

- Replace 0000 M6's stateless `POST /plans/preview` with creation of a saved draft. Reading the draft is the preview; expose one generation flow.
- Narrow M7 to drafts, publication and replacement before a published plan's week begins. Defer changes to accepted plans during their week.
- Narrow M8 to duration-only study records, progress, target deficit and neglect. Defer milestone and skill-evidence storage.
- Keep the engine behavior from 0003–0006. Missing milestone and skill sources remain unknown under the existing policy, not zero.
- This specification defines the current work scope where the untracked product spec or planning tracker describes broader future work.

## Alternatives and decision

| Approach | Consumer outcome | Cost and limit | Decision |
|---|---|---|---|
| Backend owns dated sessions and history | Client shows when and what to study, then progress | Requires availability, plan lifecycle and actual records | Chosen; reuses the existing engines and completes the workflow |
| Redesign around daily minutes without clock times | Learner chooses when to study each day | Less time entry, but changes the scheduling contract | Not selected |
| Weekly allocation only | Learner receives minutes per language | Smallest implementation; learner must choose days and times | Too limited for the complete planning workflow |

Keep the existing Go service and PostgreSQL. One backend operation owns generation; clients do not call scoring, allocation and scheduling separately. No queue or additional service is needed.

## Non-goals

Frontend/mobile implementation; hosting deployment; notifications; calendar sync; recurring availability; automatic rescheduling; moving or skipping individual planned sessions; timed study entry or timers; curriculum generation; milestone/skill-evidence management; policy editors; offline sync; authentication redesign and account recovery. Existing APIs remain supported. The readiness target is authenticated API integration in a configured deployment, not an unrestricted public-service launch.

## Acceptance criteria

### Configuration and availability

- **AC-1 — Ownership.** New routes use existing authentication and resolve ownership from the live session. Foreign resources return 404. Clients cannot set learner IDs. Existing user, profile, participation and path flows remain functional.
- **AC-2 — Setup.** Retain time zone, budget, allocation unit and session lengths. Add server-owned `time_zone_confirmed`, false for new and migrated learners. An explicit valid profile update containing `time_zone`, including UTC, confirms it. Generation requires confirmation and at least one active language; missing setup returns 422 with actionable field errors. Weekly targets remain optional under existing allocator rules. Explain equal-weight fallback when all baselines are zero. Return defaults through the profile API.
- **AC-3 — Availability.** `GET` and `PUT /api/v1/availability/{week_start}` read and atomically replace one week's dated windows. PUT accepts `{time_zone, windows:[{start,end}]}`. Require a Monday date, the current confirmed profile zone, RFC 3339 offsets matching that zone, positive intervals, no overlap, and windows contained within seven local dates. Allow touching intervals to merge. Store the zone. Limit to 100 windows and current week through 12 weeks ahead. Missing availability returns 404; a saved empty list returns 200 and means no available time. Historical records remain readable.
- **AC-4 — Availability concurrency.** GET returns a strong ETag. Replacing an existing record requires `If-Match`; creating one requires `If-None-Match: *`. Return 428 for a missing precondition and 412 for a failed one. Enforce one record per learner/week. Changes affect new drafts only.
- **AC-5 — Zone changes.** Never reinterpret stored availability, plans or dated actual records after a profile zone change. A saved availability zone mismatch blocks generation until that week is saved again. Changing zone invalidates unpublished drafts. Published plans retain their zone; travel does not rewrite historical dates.

### Generation and publication

- **AC-6 — Generate.** `POST /api/v1/plans` accepts `{week_start, request_id}` and returns 201 with a saved draft. Use one consistent database snapshot of profile, active participations, selected paths, eligible activities, availability, current published plan and relevant history. Compose the existing engines. The server supplies evaluation time and policy/algorithm/time-zone-data versions. Clients cannot supply scores, eligibility or generated results. Allow current week through 12 weeks ahead; clip past availability according to 0006.
- **AC-7 — Partial results.** Missing availability is a 422 setup error. Explicit empty availability produces a draft with unscheduled-minute warnings. Allocation conflicts return 422 with allocator details and create no draft. Missing paths or eligible activities preserve allocations and explain unscheduled minutes. Zero-session and partial drafts can be accepted. Preserve allocated plus unallocated equals budget, and scheduled plus unscheduled equals allocated.
- **AC-8 — Immutable proposal.** Persist exact effective inputs, evaluation instant, zone and actual rules release, algorithm/policy versions, allocations, stable planned-session IDs, daily targets and explanations. Proposal content is immutable; lifecycle metadata may change. Retrieving a plan after restart returns the saved result without regeneration. Control and record the time-zone data release used by the running build. Retaining old results is required; executing historical binaries is not.
- **AC-9 — Read.** `GET /api/v1/plans/{id}` returns the complete proposal and status. `GET /api/v1/plans?week_start=YYYY-MM-DD` lists that week's plans newest first with cursor pagination, default 20 and maximum 100. `GET /api/v1/plans/current?week_start=YYYY-MM-DD` returns the published plan or 404; omission means the current profile-local week. Every plan includes its own zone. Historical plans remain readable after path and profile edits.
- **AC-10 — Publish.** `POST /api/v1/plans/{id}/publish` accepts the exact saved draft. Atomically recheck generation-relevant source data and the published-plan baseline. A changed profile, participation, eligible work, availability, relevant history or current plan returns 409 `PLAN_STALE`; compare semantic inputs, not irrelevant notes. If any proposed session has already started, require regeneration with the same error. Serialize publication per learner/week and enforce one current plan in the database. Repeating publication of the same already-published plan returns it successfully. Publication must serialize correctly with relevant configuration/history changes; snapshot isolation alone is not enough.
- **AC-11 — Replacement boundary.** A future week's plan can be replaced by a new reviewed draft until that week starts in the existing plan's zone. Atomically mark the prior plan superseded. Once the week starts, generating or publishing a replacement returns 409 `PLAN_LOCKED`. Initial publication during the current week is allowed. Past-week publication is forbidden. Old drafts remain readable, but stale requests cannot overwrite an accepted plan. Learners may record work done at other times without altering the plan.
- **AC-12 — Scheduling defaults.** Use saved minimum/preferred session lengths. Use no daily session cap, zero gap and empty rest/preferred-day sets. Add no advanced preference tables. Activity selection follows 0006; planning never estimates activity duration or marks activities complete.

### Actual study and progress

- **AC-13 — Record study.** `POST /api/v1/study-sessions` accepts `{request_id, language_code, study_date, minutes, planned_session_id?}`. Require an existing learner participation, including paused, exposure-only or native; unplanned study is valid. Minutes are an integer from 1 to 1440. Reject future dates in the applicable zone. Store the entered date and zone. A planned-session reference must belong to this learner, match the language, and come from a published or superseded plan. Linked entries use that plan's zone; unlinked entries use the current confirmed profile zone. Multiple actual records can refer to one planned session. Actual duration never changes planned duration or completes an activity.
- **AC-14 — Read and correct.** `GET /api/v1/study-sessions?from=YYYY-MM-DD&to=YYYY-MM-DD` lists inclusive dated records in date/ID order with cursor pagination, default 50 and maximum 100; limit the date range to 366 days. `GET`, `PATCH` and `DELETE /api/v1/study-sessions/{id}` retrieve, correct or remove a record. PATCH may change date/minutes; language/link remain fixed. GET and mutation results expose ETags. PATCH/DELETE require `If-Match`, with 428/412 as above. Corrections affect progress and subsequent drafts, never stored plan inputs. Deleted entries no longer contribute. Atomically reject a sum above 1440 actual minutes per learner/recorded date across languages; this is a log-validation limit, not an elapsed-time measurement.
- **AC-15 — Retry safety.** `request_id` is a client-generated UUID unique per learner and creation operation. Same ID and normalized input returns the original resource identity without duplication; changed input returns 409 `REQUEST_ID_REUSED`. Save request identity and resource creation atomically. Retain the original request for comparison. After correction, replay returns the current resource; after deletion, return 410 and do not recreate it. Keep retry records for the lifetime of the corresponding resource or deletion tombstone. This is an application contract, not a claim that POST itself is idempotent.
- **AC-16 — Progress.** `GET /api/v1/progress?week_start=YYYY-MM-DD` returns per-language/date target, actual, remaining, bonus and target-met state, plus weekly totals. Include actual-only languages. With no published plan, return actual totals and explicit absent targets. A future date is pending; an elapsed date with no logs has zero actual. Study on a different date does not satisfy an earlier target. Existing activity completion remains a separate action. Use stored dates for aggregation, without re-bucketing after zone changes.
- **AC-17 — History coverage.** Add server-owned nullable `study_tracking_started_on`, initialized to the current local date on first publication or first actual entry, whichever occurs first. Backdated logs do not move it earlier. From that date, absent entries mean zero logged study; earlier absence means unknown history. Explain this convention in the API guide. Target deficit uses only fully covered, completed Monday–Sunday weeks with published positive daily targets. A plan first published midweek does not establish a complete historical week. Do not fabricate historical weekly targets from today's participation settings. Neglect uses the latest recorded positive study date. Corrections affect later scoring. Milestone and skill sources remain unknown under the existing policy.

### Integration and data integrity

- **AC-18 — Browser/mobile access.** Retain bearer and `x-session-hash` authentication. Add an explicit CORS origin allowlist, empty by default. Allowed origins receive preflight and actual-response headers, including error responses. Support documented methods and `Authorization`, `x-session-hash`, `Content-Type`, `If-Match`, `If-None-Match`; expose `ETag` and `Location`. Preflight requires no authentication. Emit `Vary: Origin`, do not reflect arbitrary origins, and do not enable cookie credentials. Requests without Origin continue through authentication. CORS is not authorization.
- **AC-19 — Reachability and API contract.** Make the bind address configurable, retaining loopback by default. Document a TLS reverse proxy for remote clients and local-device testing. OpenAPI must describe all fields, dates, zones, pagination, authentication, retry behavior and errors, and match the embedded contract. Provide a repeatable HTTP demo using only documented APIs. Clients need neither direct database access nor Go-package access.
- **AC-20 — Migration integrity.** Use additive Goose migrations; do not rewrite the applied initial migration. Preserve existing data. Enforce ownership, unique current publication, retry identities and actual references with database constraints/transactions. Test fresh install, upgrade from the current schema, repeated migration application, pending-migration startup, rollback on migration failure, and preservation of existing users/paths.
- **AC-21 — End-to-end proof.** Against a dedicated PostgreSQL database, test register/login → confirm profile → add languages/targets → create/select activities → save availability → create/read draft → publish/read plan → log/correct actual study → read progress → generate next week's plan from history. Repeat key calls from a second session and after restart. Cover foreign ownership, stale/competing publications, duplicate requests, empty availability, no eligible activity, allocation conflicts, zone offset transitions and CORS. Use a controlled server clock in tests; production clients cannot set it.

## Schema decisions

| Data | Decision |
|---|---|
| Existing IDs, foreign keys, timestamps and authentication columns | Keep for ownership and integrity |
| Learner time zone, budget, allocation unit and session lengths | Keep and use |
| Participation rank, mode, bounds, target and selected path | Keep and use |
| Node hierarchy, order, prerequisites, completion and eligibility flags | Keep and use |
| Proficiency fields, descriptions, notes, sources and skill tags | Keep optional; no new planning dependency or removal migration |
| Zone confirmation and study tracking start | Add the two learner fields defined above |
| Weekly availability | Add saved zone, version and windows per learner/week |
| Plans and planned sessions | Add immutable snapshots/results and relational ownership, lifecycle and stable session identities |
| Actual study and retry records | Add dated minutes, optional session reference, correction version and durable retry identity |
| Milestones, skill evidence, recurring rules | Defer these tables to later work |

Use relational records for ownership, lifecycle, identities and references. JSONB may hold immutable engine inputs/results and explanations. Compute progress from accepted targets and actual records; do not create a second authoritative total. Exact physical storage choices beyond the stated integrity requirements remain implementation details.

## Boundary examples

| Case | Outcome |
|---|---|
| Japanese gets 90 minutes with no eligible activity | 90 allocated, 90 unscheduled, with an explanation |
| Monday target 30; actual entries 20 and 15 | Actual 35, remaining 0, bonus 5; activity completion unchanged |
| Monday target 30; learner logs 30 on Tuesday | Monday unmet; Tuesday records actual study |
| Mobile retries after a lost creation response | One record with the original identity |
| Two clients publish competing drafts | One current plan; the other request conflicts |
| Availability changes after draft review | Reject stale publication; retain accepted history |
| No study history before tracking starts | Earlier weeks unknown, not zero-study evidence |
| Learner wants to move Wednesday after the week starts | Retain accepted plan; log actual work where performed; movement is deferred |

## Verification

These are future implementation gates, not checks claimed complete by this requirements document:

```sh
make test
make test-integration
make vet
go build ./...
go test -race ./...
```

Tests must prove AC-1–AC-21 through observable behavior. Database tests use an isolated database. Include a real-browser smoke check for allowed-origin authenticated access and denied-origin access, plus a non-browser HTTP check without Origin. Record results when implementing.

Demo: provide a documented HTTP request sequence with fixture data for AC-21, expected allocations/sessions/progress, both authentication headers, retry replay and rerun instructions. The demo illustrates use; the test runner supplies the verification gate.

## Assumptions adopted under delegated authority

- Exact dated sessions are the planned output; the backend owns saved state.
- Learners supply availability for each week; recurring templates can wait.
- Reviewing a saved draft precedes acceptance.
- Accepted plans are fixed once their week starts; actual work can differ freely.
- Duration-only logging is sufficient; history measures logged study.
- Existing optional metadata stays to avoid unrelated breaking cleanup.
- Existing default engine policies are sufficient; unavailable evidence stays unknown.
- Authenticated integration is the target; client implementation and public deployment are separate work.

These are settled choices under the owner's delegation. Changing them later requires a requirements revision.

## References

- [PostgreSQL transaction isolation](https://www.postgresql.org/docs/current/transaction-iso.html): repeatable read supports a consistent generation snapshot. Publication still requires atomic checks and uniqueness; snapshot isolation alone does not provide them.
- [RFC 9110, If-Match](https://www.rfc-editor.org/rfc/rfc9110.html#name-if-match): strong conditional requests support prevention of lost updates in availability and study correction.
- [MDN CORS](https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/CORS): cross-origin browser requests can require preflight; allow the actual authentication and conditional headers used by this API.

These references support implementation mechanics. The fixed-week rule, logging convention and current work scope are project decisions, not claims made by those sources.

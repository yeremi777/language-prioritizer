# Planner client flow

The API is served on `http://127.0.0.1:8080` by default after `make migrate-up`, `make seed`, and `make api`. The OpenAPI document is available at `/docs/openapi.yaml`. Use the bearer token and `x-session-hash` from `POST /api/v1/auth/register` or `POST /api/v1/auth/login` for every learner request.

1. Set `time_zone` with `PATCH /api/v1/profile`. This confirms the zone. Set the weekly budget and session lengths there if their defaults do not fit.
2. Add at least one active language with `POST /api/v1/learner/languages`. Create a learning path and activity, then select the path for that language when scheduled sessions are wanted.
3. Choose a Monday `week_start` in the learner's local zone. Save dated windows with `PUT /api/v1/availability/{week_start}`. For example, an Asia/Jakarta window is `{"time_zone":"Asia/Jakarta","windows":[{"start":"2026-12-28T19:00:00+07:00","end":"2026-12-28T20:00:00+07:00"}]}`. An empty `windows` array is valid.
4. Send `{"week_start":"2026-12-28"}` to `POST /api/v1/plans`. Display the returned scores, allocation, schedule and warnings. Save its `id` and use `GET /api/v1/plans/{id}` to reopen it.
5. Accept the draft with `POST /api/v1/plans/{id}/publish`. If the response is `PLAN_STALE`, create a new draft. Read the accepted plan with `GET /api/v1/plans/current?week_start=2026-12-28`.
6. After studying, record work with `POST /api/v1/study-sessions`, for example `{"request_id":"b9e46e14-844b-4ab1-90ef-38ca126af994","language_code":"ja-JP","study_date":"2026-12-28","minutes":20}` on or after that date. Reuse the request ID only when retrying the same record. Add `planned_session_id` when work corresponds to a published session.
7. Read `GET /api/v1/study-sessions?week_start=2026-12-28` and `GET /api/v1/progress?week_start=2026-12-28`. Save availability for a later week and generate again to include recorded study in scoring.

The isolated database integration tests exercise this sequence and check ownership, retries, stale drafts, empty availability and concurrent publication. Run them with `make test-integration`.

# Learner inputs

## Goal

A signed-in user can name their account, edit their learner profile and manage their language participation within the active-language cap, from a seeded language catalogue.

## Non-goals

Availability windows, preferred and rest days, maximum sessions per day and session spacing belong to M5 scheduling. Seeding a learner's participations, deleting a participation, catalogue editing through the API, email or password change, and per-learner active-language limits are excluded. The auth guard, session behavior and public routes of [0001-accounts](0001-accounts.md) keep their behavior.

## Acceptance criteria

### Account names and timestamps

- AC-1: `users`, `learners` and `learner_languages` have `created_at` and `updated_at` columns, and every update through the API sets `updated_at` to the time of the update. `users` has `first_name TEXT NOT NULL` and nullable `last_name TEXT`. These columns belong to the init migration.
- AC-2: Register requires `first_name` and accepts an optional `last_name`. Both are trimmed, must be 1 to 100 characters, and violations return 422 `VALIDATION_FAILED`. Register, login and `GET /api/v1/me` return the user as `{id, email, first_name, last_name}`, with `last_name` null when absent.
- AC-3: `PATCH /api/v1/me` updates any subset of `first_name` and `last_name`, returns the `/me` body, and `last_name: null` clears the last name. `first_name: null`, an empty body or an unknown field returns 422 or 400 under the shared JSON rules.

### Profile

- AC-4: `GET /api/v1/profile` returns the authenticated learner's `time_zone`, `weekly_budget_minutes`, `allocation_unit_minutes`, `preferred_session_minutes` and `minimum_session_minutes`.
- AC-5: `PATCH /api/v1/profile` updates any subset of those fields and returns the profile. `time_zone` must be an IANA zone name other than `Local`, the budget must be from zero to 10080 minutes, the unit and both session lengths must be from 1 to 1440 minutes, and the resulting minimum session must not exceed the resulting preferred session. A violation returns 422 `VALIDATION_FAILED` with `details.fields` naming each invalid field, and changes nothing.

### Language participation

- AC-6: `GET /api/v1/learner/languages` returns the authenticated learner's participations, active ones by ascending rank, then the others by language code. Each item has `language {code, name, variant}`, `mode`, `priority_rank`, `min_weekly_minutes`, `target_weekly_minutes`, `max_weekly_minutes`, `proficiency_framework`, `proficiency_version` and `proficiency_level`.
- AC-7: `POST /api/v1/learner/languages` with `language_code`, `mode` and optional settings returns 201 with the item. An active language takes the requested `priority_rank` and moves ranks at and below it down by one, or is appended when no rank is given. A rank outside 1 through the new active count, a rank on a non-active mode, an unknown language code, or weekly minutes that break min ≤ target ≤ max or exceed 10080 return 422. Adding a language the learner already has returns 409 `LANGUAGE_ALREADY_ADDED`.
- AC-8: `PATCH /api/v1/learner/languages/{code}` changes any subset of mode, rank, weekly minutes and proficiency labels, and returns the item. Explicit null clears `target_weekly_minutes`, `max_weekly_minutes` and the proficiency labels. Leaving active closes the rank gap; activating inserts at the requested rank or appends; reordering an active language moves the intervening ranks. An unknown participation returns 404 `NOT_FOUND`.
- AC-9: After every participation write the learner's active ranks are exactly 1 through the active count, and inactive participations have no rank.
- AC-10: Activation that would exceed a positive `MAX_ACTIVE_LANGUAGES` returns 409 `ACTIVE_LANGUAGE_LIMIT_REACHED` with `details.active_count` and `details.maximum_allowed` and changes nothing. An already-active update does not count as a new activation, `0` permits unlimited activation, and concurrent activations from separate connections never exceed the cap.
- AC-11: Participation routes act only on the authenticated learner. Another learner's participation is never listed or changed.

### Catalogue seed

- AC-12: `cmd/seed` inserts `id-ID` Indonesian (Indonesia), `en` English, `ja-JP` Japanese, `nl-NL` Dutch (Netherlands), `zh-CN` Mandarin (Simplified Chinese) and `yue-HK` Cantonese (Hong Kong, Traditional Chinese). Running it again changes nothing and never overwrites an edited catalogue row. It needs only the `DB_*` settings. `--name=<seed>[,<seed>]` runs only the named seeds, no flag runs every seed, and an unknown name fails before any database connection.

### Contract

- AC-13: OpenAPI documents every new and changed route, request and response with the error responses above, and the route/contract test passes.

## Verification

```sh
make test
make test-integration
make vet
go build ./...
go test -race ./...
```

Demo: after resetting the development database, run `make migrate-up`, `make seed` and `make api`. Register with a first name, set the time zone through `PATCH /api/v1/profile`, add Japanese, Dutch, Mandarin and Cantonese as active plus Indonesian as native and English as exposure-only, pause Dutch, and list the languages to see ranks 1 to 3.

## Decisions so far

- The seed fills only the language catalogue. The owner adds their own participations through the API, so the seed has no account coupling.
- Users have a required first name and an optional last name. Single-name people, common in Indonesia, can register.
- `created_at` and `updated_at` live on every mutable table for consistency. The application sets `updated_at` in each update statement.
- Participations are addressed by language code because a participation is keyed by learner and language.
- Availability and scheduling preferences wait for M5, the first consumer of those values.
- Participation writes lock the learner row and defer the rank uniqueness constraint while renumbering, as [0000-init](0000-init.md) and [ADR 0001](../adr/0001-use-postgresql.md) state.

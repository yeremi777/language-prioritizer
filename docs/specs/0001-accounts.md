# Accounts and learner ownership

## Goal

Email/password accounts own one learner each, and learner-specific routes resolve that learner from a verified live session.

## Non-goals

Account recovery, email verification, password change, rate limits, refresh tokens, Google or social sign-in, admin-created accounts, roles, personal access tokens, Redis, device limits, frontend login pages and cloud deployment. Profile and participation APIs follow in M1 of [0000-init](0000-init.md). The health, documentation and language catalogue routes stay public and keep their current behavior.

## Acceptance criteria

- AC-1: The init migration creates `users`, `user_sessions` and `learners.user_id UUID NOT NULL UNIQUE REFERENCES users(id)`. A learner without a user and a second learner for one user are rejected.
- AC-2: `POST /api/v1/auth/register` with `{email, password}` returns 201 with `{access_token, session_hash, expires_at, user: {id, email}}`. One transaction creates the user, an empty learner with time zone `UTC` and the session. The email is trimmed and lowercased before storage and comparison.
- AC-3: Registering an already-registered email in any letter case returns 409 `EMAIL_TAKEN` and creates no user, learner or session.
- AC-4: An invalid email address, or a password outside 8 to 128 characters, returns 422 `VALIDATION_FAILED`. Malformed JSON, unknown fields and trailing JSON return 400 `MALFORMED_JSON`. A body over 1 MiB returns 413 `PAYLOAD_TOO_LARGE`.
- AC-5: `POST /api/v1/auth/login` with valid credentials returns 200 with the AC-2 response shape and a new independent session. A wrong password and an unknown email both return 401 `INVALID_CREDENTIALS` with the same message.
- AC-6: Passwords are stored only as PBKDF2-HMAC-SHA256 hashes with 600,000 iterations and a random 16-byte salt per password. Session identifiers are stored only as SHA-256 digests.
- AC-7: The access token is an HS256 JWT whose `sub` is the user ID and whose `exp` equals the session expiry, 30 days after sign-in. It is signed with `JWT_SECRET`. Startup fails when `JWT_SECRET` is absent or empty, without echoing the value. Any non-empty plain string is accepted.
- AC-8: Protected routes require `Authorization: Bearer <jwt>` and `x-session-hash`. A missing header, bad signature, an `alg` other than HS256, an expired token, an unknown, revoked or expired session, or a session owned by a different user than `sub` returns 401 `UNAUTHENTICATED`.
- AC-9: `GET /api/v1/me` returns `{user: {id, email}, learner_id}` for the authenticated session.
- AC-10: `POST /api/v1/auth/logout` returns 204 and revokes only the presenting session. Another session of the same user stays valid.
- AC-11: A request with an unsupported method on an existing route returns 405 with an `Allow` header listing the supported methods.
- AC-12: OpenAPI documents the auth routes, `/api/v1/me`, the bearer and `x-session-hash` security schemes and the error responses, and the embedded contract equals the source.

## Verification

```sh
make test
make test-integration
make vet
go build ./...
go test -race ./...
```

Demo: after resetting the development database and running `make migrate-up` and `make api`, register, call `/api/v1/me` with both headers, log out, and call `/api/v1/me` again to get 401, through Swagger UI or Postman.

## Decisions so far

- Keep `users`, `user_sessions`, and `learners` as distinct records. A user is an account identity; a learner holds study settings and history. Enforce one learner per user with a unique foreign key. Existing learner-owned records keep their `learner_id` foreign key.
- Follow the session boundary used in Lena and Rojak: protected requests present `Authorization: Bearer <jwt>` and `x-session-hash: <session identifier>`. The latter is an independent random session identifier, despite its header name. Verify the JWT signature and expiry, then require a matching live session owned by the JWT subject. Resolve the learner from that user on the server. A client-supplied learner ID never selects another person's data.
- Create independent sessions for different browser sign-ins. Logging out one session ends that session only. Keep Swagger and Postman usable with the two authentication headers.
- Retain Go `net/http`, pgx, plain SQL, Goose and the existing `cmd/api` and `internal` conventions. Password hashing and JWT signing use the standard library, so no dependency is added.
- Accounts are created by public email/password self-registration. Admin-created accounts were rejected because each new person would need shell access. Google ID tokens were rejected because a localhost deployment would need an OAuth client, network access and JWKS verification.
- Registration also signs the user in, so a new account needs one request before using protected routes.
- Sessions last 30 days without refresh tokens. The owner chose the simplest flow for a personal project; signing in again after expiry is acceptable.
- A new learner starts with no languages and the schema defaults, with time zone `UTC` until the profile API lets the learner change it. The owner's four-language profile is seeded only for the owner's learner in M1.
- The users and sessions tables belong to the init migration. The development database is reset before applying it, so no learner data is migrated.
- Unknown-email logins verify against a fixed dummy hash, so response time does not reveal registered emails.

# Language Prioritizer

A Go backend for language study planning. The backend provides email/password accounts, learner settings, language participation with an active-language limit, learning paths with prerequisites and eligible activities, a language catalogue seed, a database health check, and an OpenAPI contract.

## Local setup

Go 1.26.5, PostgreSQL and Goose v3.21.1 are required. Copy `.env.example` to `.env`. Set the database connection values for an existing local PostgreSQL server. Set `JWT_SECRET` to any non-empty string. Create the `language_prioritizer` database. Integration tests create and remove their own temporary database. The database role needs `CREATEDB` permission for those tests. The Makefile loads `.env`; direct binary runs use exported environment variables.

```sh
cp .env.example .env
createdb -h 127.0.0.1 -U postgres language_prioritizer
make migrate-up
make migrate-status
make seed
make api
```

The API listens on `127.0.0.1:8080` by default. The migration command must run before API startup and after new migrations are added. `MAX_ACTIVE_LANGUAGES` defaults to five when absent. Zero means unlimited.

Open `http://127.0.0.1:8080/docs` for Swagger UI. The contract at `/docs/openapi.yaml` can be imported into Postman. The health check is `GET /healthz`.

`POST /api/v1/auth/register` and `POST /api/v1/auth/login` return an `access_token` and a `session_hash`. Protected routes such as `GET /api/v1/me` and `POST /api/v1/auth/logout` require `Authorization: Bearer <access_token>` and `x-session-hash: <session_hash>`. In Swagger UI, enter both through Authorize.

`make seed` runs every seed, and `make seed name=languages` runs one. Several names are comma separated. The `languages` seed inserts the language catalogue and never overwrites edited rows. `GET /api/v1/languages` lists it in code order. A signed-in learner reads and edits settings through `/api/v1/profile` and manages languages through `/api/v1/learner/languages`. Learning paths and their nodes are authored under `/api/v1/learning-paths` and `/api/v1/learning-nodes`, and `GET /api/v1/learner/languages/{code}/eligible-activities` lists the activities that can be studied next from the selected path.

```sh
make test
make test-integration
make vet
go build ./...
go test -race ./...
```

Integration tests use a temporary database with a generated name and remove it after the test. Send SIGINT or SIGTERM to stop the server.

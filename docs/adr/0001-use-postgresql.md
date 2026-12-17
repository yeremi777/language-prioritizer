# Use PostgreSQL with explicit migrations

The owner selected an existing local PostgreSQL server, pgx with plain SQL, and Goose to match Nihongo Foundation and MLBB Collector. SQLite was considered for its single-file setup, but consistency with the existing API development workflow and PostgreSQL transactions for concurrent language activation take precedence. Schema changes run through `make migrate-up`, and API startup reports pending migrations before accepting requests.

## Consequences

Every repository operation needs integration coverage against a dedicated PostgreSQL test database. Activation transactions lock the learner row before counting active languages or changing participation, so all entry points share the same enforcement boundary. Deployment configuration supplies one active-language limit for the instance, defaulting to five and treating zero as unlimited.

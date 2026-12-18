# Users own learner profiles

The owner chose a separate user for each person, so that people using different browsers keep separate data. A `users` record identifies the person who signs in, and a one-to-one `learners` record owns study settings and history. Learner-specific requests resolve ownership from a verified live session. A single shared local learner was considered but cannot keep two people's study data separate.

## Consequences

Authentication and user creation must be settled before learner-specific APIs are exposed. Existing learner foreign keys remain the domain ownership keys. Session records permit independent browser sign-ins and individual logout.

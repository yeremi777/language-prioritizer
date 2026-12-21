# Backend architecture

The Go HTTP API authenticates a user and resolves their learner profile. PostgreSQL holds the learner's settings, language participation, learning paths, weekly availability, plans and study records. The API serves its OpenAPI document from the embedded `docs/openapi.yaml` file.

Planning reads a consistent learner snapshot, then runs scoring, allocation and scheduling in order. A draft stores the inputs and result. Publication checks that the inputs still match and locks the learner while replacing an accepted future plan. A database index permits one published plan per learner and week. Accepted plans provide daily targets; actual study is stored separately and feeds later scoring.

Clients use the authenticated HTTP contract. A web deployment can route the API through its same-origin reverse proxy. The current server binds to loopback, so a mobile deployment also needs an externally reachable proxy or gateway in front of it.

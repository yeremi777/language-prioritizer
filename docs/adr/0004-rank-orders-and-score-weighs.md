# Saved rank orders languages and the priority score only weighs them

Scoring returns languages in the learner's saved rank order, even when an approaching Dutch assessment gives Dutch a higher score than a first-ranked Japanese. Sorting by score was considered, but only learner edits may change rank, and the allocator can use the higher score for flexible minutes without overriding the learner's stated intent.

## Consequences

Callers must not re-sort scoring results by `Score`. The allocator reads rank for order and score for weighting.

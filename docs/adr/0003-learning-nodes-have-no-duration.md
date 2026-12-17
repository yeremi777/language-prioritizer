# Learning nodes have no duration

A learner decides when a unit is done and studies it for as long as it takes, so learning nodes are a checklist: an activity has no estimated duration and no splittable flag. Planning gives time to a language and points at its next eligible activity, which stays open across sessions until it is completed. An optional estimate was rejected because a scheduler would have to handle activities both with and without one, for a value the learner does not expect to fill in.

## Consequences

The scheduler cannot pack several short activities into one session on purpose, or forecast a finish date from the content of a path.

The scheduling rules that rely on activity durations, in [the product spec](../product-spec.md) and [0000-init](../specs/0000-init.md), do not apply.

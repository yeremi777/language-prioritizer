# Language priority scoring

**Status** Draft for review. The formulas, weight handling and examples below are proposed decisions.

## Goal

Given a snapshot of one learner's active participations and a versioned policy, return a reproducible priority score and explanation per active language. This is the scoring stage of [the product spec](../product-spec.md#102-language-priority-signals). Its output feeds weekly allocation.

## Available inputs

[0002](0002-learner-inputs.md) supplies mode, contiguous active ranks and weekly targets. [0003](0003-learning-paths.md) supplies path selection, eligible nodes and completion timestamps. Completion timestamps do not measure actual study duration. A language with an empty eligible list still receives a score.

| Signal | Default weight | Proposed value from the snapshot |
|---|---:|---|
| Strategic priority | 30 | For active rank r among n languages, use (n − r) / (n − 1). Use 1 for a single active language. |
| Target deficit | 25 | For a positive weekly target and four complete weeks of actual study history, clamp 1 − (mean weekly actual minutes / target) to [0, 1]. Count a covered week with no study as zero. A missing or zero target, or incomplete coverage, gives an unknown value. |
| Milestone urgency | 15 | For each open dated milestone, clamp 1 − days until due / horizon to [0, 1]. Take the largest value. Use zero for a known empty milestone set and unknown when the source is unavailable. |
| Skill gap | 20 | For skills with comparable target and evidence on the same normalized [0, 1] scale, average max(0, target − evidence). Flag missing comparisons. With no comparable pair the value is unknown. |
| Neglect | 10 | Clamp days since last actual practice / cap to [0, 1]. A missing practice date gives an unknown value. |

The first implementation takes a snapshot as an internal Go input. Until actual history, milestones and skill evidence have data sources, represent those fields as unavailable. Future adapters supply normalized skill inputs and dates. Use the snapshot's explicit learner-local date for day differences. Proposed defaults are 28 days for each of the milestone horizon and neglect cap.

## Acceptance criteria

- AC-1. Score active participations only. Empty active input returns an empty result. Reject duplicate or noncontiguous active ranks.
- AC-2. Accept finite nonnegative weights. Require a positive strategic weight so a valid active language always has at least one weighted signal. Reject nonpositive horizons and caps.
- AC-3. Divide each known signal's weight by the total weight of known signals. Unknown signals contribute zero effective weight and retain a null value. Sum value times effective weight before display rounding.
- AC-4. Return language code, score, algorithm and policy versions, and one entry per signal with value, configured weight, effective weight, contribution and a reason. Distinguish unavailable history, missing target, zero target and no comparable skill evidence. Include a short explanation derived from the entries.
- AC-5. Sort by descending unrounded score, then ascending active rank, then language code. Reordering the input or repeating a run with the same snapshot produces the same output.
- AC-6. No database writes, new HTTP routes, budget allocations or scheduled sessions are required for this stage.

## Review fixtures

| Input using default weights | Expected result |
|---|---|
| Two active languages ranked 1 and 2. All evidence sources unavailable. | Scores 1 and 0. Strategic priority has effective weight 1 for each. |
| One active language. Target 100 minutes. Four covered weeks record 0, 50, 50 and 100 minutes. Other evidence unavailable. | Deficit 0.5. Score (30 + 25 × 0.5) / 55 = 17/22. |
| Same case, with target zero or absent. | Deficit is null. Score is 1. The reason distinguishes the two cases. |
| One active language, four fully covered weeks with no study, positive target, known empty milestone set, other signals unavailable. | Deficit 1, urgency 0. Score 55/70. |
| Two active languages and a paused participation. Reverse input order and remove all eligible activities. | Active scores and output order stay the same. The paused language has no entry. |

## Validation handoff

Review the rank scale, redistribution of unknown weights and treatment of partial history against the fixtures before implementation. In particular, rank alone can yield the maximum score when evidence is sparse. Confirm whether that matches the intended input to allocation. During implementation, add table-driven tests for the fixtures, invalid policies, date boundaries and tie ordering. Run `make test` and `make vet`.

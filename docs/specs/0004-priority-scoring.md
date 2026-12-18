# Language priority scoring

## Goal

Give the weekly allocator an explainable score for each active language while preserving the learner’s chosen order and freedom to study. The same learner snapshot, planning date and versioned policy produce the same result. See PRD §§9–13, [learner inputs](0002-learner-inputs.md) and [learning paths](0003-learning-paths.md).

## Non-goals

This work item specifies the backend scoring function. Allocation, schedule generation, actual-session storage, and changes to APIs or the database belong to their respective work items. The scorer consumes historical inputs when available. It can run today using rank alone.

## Decisions so far

- **Rank expresses intent.** Return languages in the learner’s saved rank order. An approaching Dutch assessment may give Dutch a higher computed score than Japanese. The allocator can use that evidence for flexible minutes. Japanese stays first if the learner ranked it first.
- **Frequency belongs to scheduling.** The PRD limits active languages, planned weekly minutes and daily scheduled sessions. It sets no maximum study attempts by rank. Choose editable preferred study days and available windows for scheduling. Fixed rank quotas would restrict learners who practice briefly each day. A protected weekly minimum reserves time in the plan. A daily target measures actual practice on a scheduled date.
- **Example.** Within a 270-minute budget, a learner could plan Japanese on five days × 30 minutes, Dutch on five × 16 and Mandarin on four × 10. The totals are 150, 80 and 40 minutes. These are illustrative schedules, subject to available windows, session constraints and allocation units (one minute in this example). A sixth day of Japanese still counts in full. Rank alone imposes neither these frequencies nor these durations.
- **Learning paths determine eligible work.** Score the language. Activity selection then draws eligible activities from its selected path in accordance with 0003. A high score cannot unlock a prerequisite. If no eligible activity exists, retain the allocation and report unscheduled minutes. A learner can still log unplanned study from their own material.

## Acceptance criteria

1. Consume the active participations of one learner, a learner-local planning date, a history snapshot and a policy. Return one result per active participation in ascending rank. An empty set produces an empty list. Reject duplicate or noncontiguous active ranks. Only learner edits can change saved ranks.
2. Compute the five signals below. Normalize configured weights by their sum. Require finite nonnegative weights, positive rank weight, and positive lookback, horizon and cap. Clamp each observed value to [0, 1]. Keep each missing observation null in the explanation and use 0.5 in the calculation. Sum the weighted contributions before display rounding.

| Signal | Default weight | Rule |
|---|---:|---|
| Strategic priority | 30% | With rank r among n active languages, use (n − r) / (n − 1). Use 1 when n = 1. |
| Target deficit | 25% | Average the shortfalls of usable completed weeks as specified below. |
| Milestone urgency | 15% | For each open milestone take the larger of its available urgency inputs: explicit urgency supplied by the snapshot as a finite number in [0, 1] (reject values outside this input contract) and clamped date urgency (1 − learner-local days until due / horizon). Due or overdue gives 1. Take the maximum across qualifying open milestones. A known set with no qualifying open milestone gives 0. Unavailable milestone data gives unknown. Default horizon is 28 days. |
| Skill gap | 20% | Use the latest comparable observation per targeted skill in the snapshot (compatible evidence type, same framework, version and normalized scale). Average max(0, target − observation) across comparable pairs. Report missing pairs. No comparable pairs gives unknown. The snapshot supplies one resolved observation per skill. |
| Neglect | 10% | Use elapsed learner-local calendar days since the latest positive-duration actual study for the language, divided by the cap and clamped. Default cap is 28 days. Use unknown for unavailable history or no known practice date. |

3. The snapshot supplies actual minutes bucketed by language and learner-local date. For timed sessions crossing midnight, split elapsed time at local midnight before summing. For a duration-only entry use its recorded study date. For a positive daily target, sum actual minutes for that language on that learner-local date. The target is met at or above the threshold. Record every minute, including bonus and unplanned study. Multiple sessions can meet one target. Bonus minutes never satisfy another date or language. A date without a target has no required minutes. Meeting a target never marks an activity complete.
4. Use the last four completed learner-local planning weeks by default, aligned to the supplied planning week start. Use the effective published targets for each historical date, including accepted schedule moves and overrides effective by the end of that date. Exclude superseded versions and unpublished drafts. A later regeneration preserves closed dates. Skip weeks with incomplete actual-history coverage. A covered day or week with zero study contributes zero actual minutes. Use each eligible week once:
   - With positive scheduled daily targets, weekly shortfall is the sum of unmet minutes across target dates divided by their total target minutes. On each date unmet minutes are max(0, target − actual). Unscheduled dates contribute no obligation. A known schedule with no targets contributes no observation.
   - Where daily targets were never recorded, use the positive historical weekly target and compute max(0, target − actual weekly minutes) / target. Label the weekly fallback. A missing or zero weekly target supplies no observation for this fallback.
   - Take the arithmetic mean across usable weeks. Report their count and basis. Zero usable weeks gives unknown. A completed week’s surplus never cancels another week’s shortfall.
5. Include language code, saved rank, the unrounded score, algorithm and policy versions, and the observed value, effective weight, contribution and stable machine-readable reason code for each signal. Supply a separate human-readable explanation. Explain the inputs that affect the result, including missing sources, missing or zero targets and the history window used. Reordering input rows produces identical results. A missing selected path or an empty eligible list leaves the score intact.

## Acceptance examples

| Snapshot | Expected result |
|---|---|
| Japanese first, Dutch second. Only rank is available. | Scores 0.65 and 0.35. Adding Mandarin third gives 0.65, 0.50 and 0.35 in saved order. |
| Japanese first with all other signals zero. Dutch second with all other signals one. | Return Japanese (0.30), then Dutch (0.70). Preserve both ranks. |
| Daily target 30. Actual sessions of 20 and 10 on the same date. | After 20 minutes, 10 remain. At 30 the target is met. A single 70-minute session meets the same target with 40 bonus minutes. |
| Two target dates of 90 minutes each. Actual study is 180 then 20. | Record 200 minutes. One of two targets is met. The weekly shortfall is 70/180. |
| Weekly targets only. Two covered weeks target 90 each. Actuals are 180 and 0. | Record all 180 minutes. Weekly shortfalls are 0 and 1. Target deficit is 0.50. |
| One active language, weekly target 100 and 20 actual minutes in the only covered week. Other evidence unavailable. | Target deficit 0.80. Overall score 0.725. A second covered week with zero minutes raises deficit to 0.90 and score to 0.75. |
| A language has a weekly target of zero, no daily targets on record and unavailable evidence sources. | Explain the unknown deficit and apply the neutral midpoint. An active language with rank value 1 scores 0.65. |
| A timed session runs from 23:45 to 00:15. Each date has a 15-minute target. | Attribute 15 minutes to each date. Both targets are met. |
| Before Monday closes, the learner moves Monday’s 30-minute session to Tuesday and logs 30 minutes Tuesday. | Tuesday is the only target date for that session. Weekly shortfall is zero. |
| One open undated milestone has explicit urgency 0.8. The only other milestone is closed and overdue. | Urgency is 0.8. Closing the remaining open milestone yields 0. |

## Verification

For the implementation work item, cover the examples above with table-driven tests, including invalid policy, rank validation, missing sources, local week boundaries, and unchanged scores for blocked paths. Run:

~~~sh
make test
make vet
go test -race ./...
~~~
